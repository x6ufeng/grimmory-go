package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/x6ufeng/grimmory-go/internal/comic"
	"github.com/x6ufeng/grimmory-go/internal/epubread"
	"github.com/x6ufeng/grimmory-go/internal/pdfread"
	"github.com/x6ufeng/grimmory-go/internal/scan"
)

type taskCatalogSpec struct {
	TaskType      string
	Name          string
	Description   string
	Parallel      bool
	Async         bool
	CronSupported bool
}

var taskCatalog = []taskCatalogSpec{
	{
		TaskType:      "SYNC_LIBRARY_FILES",
		Name:          "Sync Library Files",
		Description:   "Scan all libraries for new, modified, or missing ebook files.",
		Parallel:      false,
		Async:         false,
		CronSupported: true,
	},
	{
		TaskType:      "REFRESH_LIBRARY_METADATA",
		Name:          "Refresh Library Metadata",
		Description:   "Fetch and refresh metadata for books across libraries.",
		Parallel:      false,
		Async:         true,
		CronSupported: true,
	},
	{
		TaskType:      "BOOKDROP_PERIODIC_SCANNING",
		Name:          "BookDrop Periodic Scanning",
		Description:   "Scan the BookDrop folder for newly dropped files.",
		Parallel:      false,
		Async:         false,
		CronSupported: true,
	},
	{
		TaskType:      "CLEANUP_DELETED_BOOKS",
		Name:          "Cleanup Deleted Books",
		Description:   "Permanently remove soft-deleted books and orphaned cover files.",
		Parallel:      false,
		Async:         false,
		CronSupported: true,
	},
	{
		TaskType:      "CLEANUP_TEMP_METADATA",
		Name:          "Cleanup Temp Metadata",
		Description:   "Remove completed or expired temporary metadata fetch jobs.",
		Parallel:      false,
		Async:         false,
		CronSupported: true,
	},
	{
		TaskType:      "CLEAR_PDF_CACHE",
		Name:          "Clear PDF Cache",
		Description:   "Clear in-memory reader and KEPUB conversion caches.",
		Parallel:      false,
		Async:         false,
		CronSupported: false,
	},
}

type taskCronConfig struct {
	ID             *int64         `json:"id"`
	TaskType       string         `json:"taskType"`
	CronExpression *string        `json:"cronExpression"`
	Enabled        bool           `json:"enabled"`
	Options        map[string]any `json:"options"`
	CreatedAt      *string        `json:"createdAt"`
	UpdatedAt      *string        `json:"updatedAt"`
}

type taskInfoDTO struct {
	TaskType      string          `json:"taskType"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	Parallel      bool            `json:"parallel"`
	Async         bool            `json:"async"`
	CronSupported bool            `json:"cronSupported"`
	CronConfig    *taskCronConfig `json:"cronConfig"`
	Metadata      *string         `json:"metadata"`
}

type taskHistoryDTO struct {
	ID                 *string `json:"id"`
	Type               string  `json:"type"`
	Status             *string `json:"status"`
	ProgressPercentage *int    `json:"progressPercentage"`
	Message            *string `json:"message"`
	CreatedAt          *string `json:"createdAt"`
	UpdatedAt          *string `json:"updatedAt"`
	CompletedAt        *string `json:"completedAt"`
}

func normalizeTaskType(raw string) (string, taskCatalogSpec, bool) {
	t := strings.ToUpper(strings.TrimSpace(raw))
	switch t {
	case "LIBRARY_SCAN", "SCAN", "REFRESH_LIBRARY":
		t = "SYNC_LIBRARY_FILES"
	case "BOOKDROP_SCAN":
		t = "BOOKDROP_PERIODIC_SCANNING"
	case "REFRESH_METADATA_MANUAL":
		t = "REFRESH_LIBRARY_METADATA"
	}
	for _, spec := range taskCatalog {
		if spec.TaskType == t {
			return t, spec, true
		}
	}
	return t, taskCatalogSpec{}, false
}

func (s *Server) loadCronConfig(ctx context.Context, taskType string) *taskCronConfig {
	settings, err := s.loadAppSettings(ctx)
	if err != nil {
		return nil
	}
	raw, ok := settings["taskCron:"+taskType]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var cfg taskCronConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil
	}
	if cfg.TaskType == "" {
		cfg.TaskType = taskType
	}
	return &cfg
}

func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessTaskManager {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	out := make([]taskInfoDTO, 0, len(taskCatalog))
	for _, spec := range taskCatalog {
		out = append(out, taskInfoDTO{
			TaskType:      spec.TaskType,
			Name:          spec.Name,
			Description:   spec.Description,
			Parallel:      spec.Parallel,
			Async:         spec.Async,
			CronSupported: spec.CronSupported,
			CronConfig:    s.loadCronConfig(r.Context(), spec.TaskType),
		})
	}
	writeJSON(w, 200, out)
}

func (s *Server) lastTasks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessTaskManager {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	rows, err := s.Store.DB.QueryContext(r.Context(),
		`SELECT id, type, status, COALESCE(message,''), COALESCE(progress,0), created_at, updated_at, COALESCE(completed_at,'')
		 FROM tasks t
		 WHERE created_at = (SELECT MAX(created_at) FROM tasks t2 WHERE t2.type = t.type)
		 ORDER BY type`)
	if err != nil {
		storeErr(w, err)
		return
	}
	defer rows.Close()

	byType := map[string]taskHistoryDTO{}
	for rows.Next() {
		var id, typ, status, msg, created, updated, completed string
		var progress int
		if err := rows.Scan(&id, &typ, &status, &msg, &progress, &created, &updated, &completed); err != nil {
			continue
		}
		idCopy := id
		statusCopy := status
		progCopy := progress
		msgCopy := msg
		createdCopy := created
		updatedCopy := updated
		var completedPtr *string
		if completed != "" {
			cCopy := completed
			completedPtr = &cCopy
		}
		byType[typ] = taskHistoryDTO{
			ID:                 &idCopy,
			Type:               typ,
			Status:             &statusCopy,
			ProgressPercentage: &progCopy,
			Message:            &msgCopy,
			CreatedAt:          &createdCopy,
			UpdatedAt:          &updatedCopy,
			CompletedAt:        completedPtr,
		}
	}
	if err := rows.Err(); err != nil {
		storeErr(w, err)
		return
	}

	histories := make([]taskHistoryDTO, 0, len(byType))
	for _, spec := range taskCatalog {
		if h, ok := byType[spec.TaskType]; ok {
			histories = append(histories, h)
			delete(byType, spec.TaskType)
		}
	}
	for _, h := range byType {
		histories = append(histories, h)
	}
	writeJSON(w, 200, map[string]any{"taskHistories": histories})
}

func (s *Server) startTask(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessTaskManager {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	var body struct {
		TaskType        string         `json:"taskType"`
		Type            string         `json:"type"`
		TaskID          string         `json:"taskId"`
		LibraryID       int64          `json:"libraryId"`
		TriggeredByCron bool           `json:"triggeredByCron"`
		Options         map[string]any `json:"options"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	rawType := firstNonEmpty(body.TaskType, body.Type, body.TaskID)
	taskType, spec, known := normalizeTaskType(rawType)
	if !known {
		writeErr(w, 400, "Unknown taskType: "+rawType)
		return
	}
	id, err := s.launchTask(r.Context(), taskType, spec, u.ID, body.LibraryID, body.Options)
	if err != nil {
		if strings.Contains(err.Error(), "already running") {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		storeErr(w, err)
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "TASK_EXECUTED", "task", nil, taskType)
	writeJSON(w, 202, map[string]any{
		"id":        id,
		"type":      taskType,
		"status":    "ACCEPTED",
		"message":   "Task accepted",
		"createdAt": time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	s.startTask(w, r)
}

func (s *Server) launchTask(ctx context.Context, taskType string, spec taskCatalogSpec, initiatorUserID, libraryID int64, options map[string]any) (string, error) {
	s.taskMu.Lock()
	if s.taskCancels == nil {
		s.taskCancels = map[string]context.CancelFunc{}
	}
	if s.runningTaskTypes == nil {
		s.runningTaskTypes = map[string]string{}
	}
	if !spec.Parallel && s.runningTaskTypes[taskType] != "" {
		s.taskMu.Unlock()
		return "", fmt.Errorf("Task %s is already running", taskType)
	}
	id, err := s.Store.CreateTask(ctx, taskType)
	if err != nil {
		s.taskMu.Unlock()
		return "", err
	}
	tCtx, cancel := context.WithCancel(context.Background())
	s.taskCancels[id] = cancel
	if !spec.Parallel {
		s.runningTaskTypes[taskType] = id
	}
	s.taskMu.Unlock()

	go s.runTaskBackground(tCtx, id, taskType, initiatorUserID, libraryID, options)
	return id, nil
}

func (s *Server) runTaskBackground(ctx context.Context, taskID, taskType string, initiatorUserID, libraryID int64, options map[string]any) {
	defer func() {
		s.taskMu.Lock()
		delete(s.taskCancels, taskID)
		if s.runningTaskTypes[taskType] == taskID {
			delete(s.runningTaskTypes, taskType)
		}
		s.taskMu.Unlock()
	}()

	emit := func(progress int, status, msg string) {
		p := progress
		_ = s.Store.UpdateTask(background(), taskID, status, msg, &p)
		payload := map[string]any{
			"taskId":     taskID,
			"taskType":   taskType,
			"message":    msg,
			"progress":   progress,
			"taskStatus": status,
		}
		if initiatorUserID > 0 && s.Hub != nil {
			s.Hub.SendJSONToUser(initiatorUserID, "/user/queue/task-progress", payload)
		} else {
			s.broadcastToPermissions("/user/queue/task-progress", payload, "admin", "manageLibrary")
		}
	}

	emit(0, "IN_PROGRESS", "Starting "+taskType)

	var runErr error
	var finalMsg string

	switch taskType {
	case "SYNC_LIBRARY_FILES":
		var libs []int64
		if libraryID > 0 {
			libs = []int64{libraryID}
		} else {
			all, err := s.Store.ListLibraries(ctx)
			if err != nil {
				runErr = err
			} else {
				for _, l := range all {
					libs = append(libs, l.ID)
				}
			}
		}
		totalImported, totalSkipped := 0, 0
		for i, lid := range libs {
			if ctx.Err() != nil {
				runErr = ctx.Err()
				break
			}
			res, err := scan.LibraryWithProgress(ctx, s.Store, s.Layout, lid, func(processed, total int, title string, bookID int64, imported bool) {
				pct := 0
				if len(libs) > 0 && total > 0 {
					pct = ((i * 100) + (processed*100)/total) / len(libs)
				}
				emit(pct, "IN_PROGRESS", title)
				if imported && bookID > 0 {
					if nb, berr := s.Store.GetBook(background(), bookID, 0); berr == nil && nb != nil {
						s.broadcastBookAdd(nb)
					}
				}
			})
			if err != nil {
				runErr = err
				break
			}
			totalImported += res.Imported
			totalSkipped += res.Skipped
		}
		finalMsg = fmt.Sprintf("imported=%d skipped=%d", totalImported, totalSkipped)

	case "BOOKDROP_PERIODIC_SCANNING":
		n, err := scan.Bookdrop(ctx, s.Store, s.Layout)
		runErr = err
		finalMsg = fmt.Sprintf("indexed=%d", n)

	case "CLEANUP_DELETED_BOOKS":
		rows, err := s.Store.DB.QueryContext(ctx, `SELECT id FROM book WHERE deleted=1`)
		if err != nil {
			runErr = err
			break
		}
		var ids []int64
		for rows.Next() {
			var bid int64
			if rows.Scan(&bid) == nil {
				ids = append(ids, bid)
			}
		}
		_ = rows.Err()
		rows.Close()
		for i, bid := range ids {
			if ctx.Err() != nil {
				runErr = ctx.Err()
				break
			}
			_ = os.RemoveAll(s.Layout.ImagesDir(bid))
			_, _ = s.Store.DB.ExecContext(ctx, `DELETE FROM book WHERE id=?`, bid)
			if len(ids) > 0 {
				emit((i+1)*100/len(ids), "IN_PROGRESS", fmt.Sprintf("Cleaned up book %d", bid))
			}
		}
		finalMsg = fmt.Sprintf("cleaned=%d", len(ids))

	case "CLEANUP_TEMP_METADATA":
		res, err := s.Store.DB.ExecContext(ctx, `DELETE FROM metadata_fetch_jobs WHERE status != 'RUNNING' OR created_at < datetime('now', '-7 days')`)
		runErr = err
		if err == nil {
			n, _ := res.RowsAffected()
			finalMsg = fmt.Sprintf("removed=%d", n)
		}

	case "CLEAR_PDF_CACHE":
		pdfread.ClearCache()
		comic.ClearCache()
		epubread.ClearCache()
		kepubDir := filepath.Join(s.Layout.DataDir, "kepub")
		_ = os.RemoveAll(kepubDir)
		finalMsg = "Caches cleared"

	case "REFRESH_LIBRARY_METADATA":
		books, _, err := s.Store.ListBooks(ctx, 0, nil, "", 0, 0, "")
		if err != nil {
			runErr = err
			break
		}
		var providers []string
		if options != nil {
			if p, ok := options["provider"].(string); ok && strings.TrimSpace(p) != "" {
				providers = []string{p}
			}
		}
		updated := 0
		for i, b := range books {
			if ctx.Err() != nil {
				runErr = ctx.Err()
				break
			}
			if b.Metadata == nil {
				continue
			}
			if okUpd, _ := s.refreshOneBookMetadata(ctx, b.ID, providers, false, "", true); okUpd {
				updated++
			}
			if len(books) > 0 {
				emit((i+1)*100/len(books), "IN_PROGRESS", b.Title)
			}
		}
		finalMsg = fmt.Sprintf("updated=%d", updated)
	}

	if ctx.Err() != nil {
		emit(0, "CANCELLED", "Task cancelled")
		return
	}
	if runErr != nil {
		emit(100, "FAILED", runErr.Error())
		return
	}
	if finalMsg == "" {
		finalMsg = "Completed"
	}
	emit(100, "COMPLETED", finalMsg)
}

func (s *Server) cancelTask(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessTaskManager {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	taskID := chi.URLParam(r, "taskId")

	s.taskMu.Lock()
	cancel := s.taskCancels[taskID]
	s.taskMu.Unlock()
	if cancel != nil {
		cancel()
	}

	var taskType string
	_ = s.Store.DB.QueryRowContext(r.Context(), `SELECT type FROM tasks WHERE id=?`, taskID).Scan(&taskType)
	res, err := s.Store.DB.ExecContext(r.Context(), `UPDATE tasks SET status='CANCELLED', completed_at=datetime('now'), updated_at=datetime('now') WHERE id=?`, taskID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, 404, "Task not found")
		return
	}
	if s.Hub != nil {
		s.Hub.SendJSONToUser(u.ID, "/user/queue/task-progress", map[string]any{
			"taskId":     taskID,
			"taskType":   taskType,
			"message":    "Task cancelled",
			"progress":   0,
			"taskStatus": "CANCELLED",
		})
	}
	writeJSON(w, 200, map[string]any{
		"taskId":    taskID,
		"cancelled": true,
		"message":   "Task cancelled",
	})
}

func (s *Server) updateTaskCron(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessTaskManager {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	rawType := chi.URLParam(r, "taskType")
	taskType, spec, known := normalizeTaskType(rawType)
	if !known || !spec.CronSupported {
		writeErr(w, 400, "Cron not supported for taskType: "+rawType)
		return
	}
	var body struct {
		CronExpression *string `json:"cronExpression"`
		Enabled        *bool   `json:"enabled"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	existing := s.loadCronConfig(r.Context(), taskType)
	now := time.Now().UTC().Format(time.RFC3339)
	cfg := taskCronConfig{
		TaskType:  taskType,
		CreatedAt: &now,
		UpdatedAt: &now,
	}
	if existing != nil {
		cfg = *existing
		cfg.UpdatedAt = &now
	}
	if body.CronExpression != nil {
		trimmed := strings.TrimSpace(*body.CronExpression)
		if trimmed == "" {
			cfg.CronExpression = nil
		} else {
			cfg.CronExpression = &trimmed
		}
	}
	if body.Enabled != nil {
		cfg.Enabled = *body.Enabled
	}
	if cfg.Enabled {
		if cfg.CronExpression == nil || !validCronExpr(*cfg.CronExpression) {
			writeErr(w, 400, "Invalid cronExpression")
			return
		}
	} else if cfg.CronExpression != nil && !validCronExpr(*cfg.CronExpression) {
		writeErr(w, 400, "Invalid cronExpression")
		return
	}

	if err := s.Store.PutAppSetting(r.Context(), "taskCron:"+taskType, cfg); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, cfg)
}

func validCronExpr(expr string) bool {
	fields := strings.Fields(expr)
	return len(fields) == 5 || len(fields) == 6
}

// StartCronScheduler runs a minute-aligned background ticker executing enabled taskCron configs.
func (s *Server) StartCronScheduler(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				for _, spec := range taskCatalog {
					if !spec.CronSupported {
						continue
					}
					cfg := s.loadCronConfig(ctx, spec.TaskType)
					if cfg == nil || !cfg.Enabled || cfg.CronExpression == nil {
						continue
					}
					if cronMatches(*cfg.CronExpression, now) {
						_, _ = s.launchTask(ctx, spec.TaskType, spec, 0, 0, cfg.Options)
					}
				}
			}
		}
	}()
}

func cronMatches(expr string, t time.Time) bool {
	fields := strings.Fields(expr)
	if len(fields) == 6 {
		// Spring 6-field cron: sec min hour dom mon dow
		fields = fields[1:]
	}
	if len(fields) != 5 {
		return false
	}
	return matchCronField(fields[0], t.Minute(), 0, 59) &&
		matchCronField(fields[1], t.Hour(), 0, 23) &&
		matchCronField(fields[2], t.Day(), 1, 31) &&
		matchCronField(fields[3], int(t.Month()), 1, 12) &&
		matchCronField(fields[4], int(t.Weekday()), 0, 7)
}

func matchCronField(field string, val, minVal, maxVal int) bool {
	if field == "*" || field == "?" {
		return true
	}
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		step := 1
		if idx := strings.Index(part, "/"); idx >= 0 {
			s, err := strconv.Atoi(part[idx+1:])
			if err != nil || s <= 0 {
				continue
			}
			step = s
			part = part[:idx]
		}
		if part == "*" {
			if (val-minVal)%step == 0 {
				return true
			}
			continue
		}
		if dash := strings.Index(part, "-"); dash >= 0 {
			lo, err1 := strconv.Atoi(part[:dash])
			hi, err2 := strconv.Atoi(part[dash+1:])
			if err1 == nil && err2 == nil && val >= lo && val <= hi && (val-lo)%step == 0 {
				return true
			}
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			continue
		}
		if maxVal == 7 && n == 7 {
			n = 0
		}
		if val == n {
			return true
		}
	}
	return false
}
