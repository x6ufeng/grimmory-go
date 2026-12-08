package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/metaapply"
	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/rules"
	"github.com/x6ufeng/grimmory-go/internal/scan"
)

func (s *Server) listLibraries(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	libs, err := s.Store.UserLibraries(r.Context(), u.ID, u.Permissions.Admin)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, libs)
}

func (s *Server) getLibrary(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "libraryId")
	if err != nil {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	if !s.userCanAccessLibrary(r.Context(), u, id) {
		writeErr(w, 403, "Forbidden")
		return
	}
	lib, err := s.Store.GetLibrary(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, lib)
}

func (s *Server) createLibrary(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageLibrary {
		writeErr(w, 403, "Forbidden")
		return
	}
	var req model.CreateLibraryRequest
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, 400, "Library name and at least one path are required")
		return
	}
	lib, err := s.Store.CreateLibrary(r.Context(), req)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !u.Permissions.Admin {
		existing, _ := s.Store.UserLibraries(r.Context(), u.ID, false)
		var ids []int64
		for _, el := range existing {
			ids = append(ids, el.ID)
		}
		ids = appendIDs(ids, lib.ID)
		_ = s.Store.SetUserLibraries(r.Context(), u.ID, ids)
	}
	s.syncLibraryWatch(lib.ID)
	go s.scanLibrary(lib.ID, u.ID)
	writeJSON(w, 200, lib)
}

func (s *Server) updateLibrary(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireLibraryManage(w, r); !ok {
		return
	}
	id, err := pathInt64(r, "libraryId")
	if err != nil {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	var req model.CreateLibraryRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	lib, err := s.Store.UpdateLibrary(r.Context(), id, req)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.syncLibraryWatch(lib.ID)
	writeJSON(w, 200, lib)
}

func (s *Server) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireLibraryManage(w, r); !ok {
		return
	}
	id, err := pathInt64(r, "libraryId")
	if err != nil {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	if err := s.Store.DeleteLibrary(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	if s.Watcher != nil {
		s.Watcher.UnregisterLibrary(id)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setNamingPattern(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireLibraryManage(w, r); !ok {
		return
	}
	id, err := pathInt64(r, "libraryId")
	if err != nil {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	var body struct {
		Pattern           string `json:"pattern"`
		FileNamingPattern string `json:"fileNamingPattern"`
	}
	_ = readJSON(r, &body)
	pat := body.FileNamingPattern
	if pat == "" {
		pat = body.Pattern
	}
	lib, err := s.Store.SetFileNamingPattern(r.Context(), id, pat)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, lib)
}

func (s *Server) libraryHealth(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	libs, err := s.Store.UserLibraries(r.Context(), u.ID, u.Permissions.Admin)
	if err != nil {
		storeErr(w, err)
		return
	}
	out := map[int64]bool{}
	for _, lib := range libs {
		ok := false
		for _, p := range lib.Paths {
			if st, err := os.Stat(p.Path); err == nil && st.IsDir() {
				ok = true
				break
			}
		}
		out[lib.ID] = ok
	}
	writeJSON(w, 200, out)
}

func (s *Server) formatCounts(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "libraryId")
	if err != nil {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	if !s.userCanAccessLibrary(r.Context(), u, id) {
		writeErr(w, 403, "Forbidden")
		return
	}
	counts, err := s.Store.FormatCounts(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, counts)
}

func (s *Server) rescanLibrary(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireLibraryManage(w, r); !ok {
		return
	}
	id, err := pathInt64(r, "libraryId")
	if err != nil {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	u, _ := currentUser(r)
	go s.scanLibrary(id, u.ID)
	writeJSON(w, 202, map[string]any{"status": "accepted", "libraryId": id})
}

func (s *Server) scanAllLibraries(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireLibraryManage(w, r); !ok {
		return
	}
	libs, err := s.Store.ListLibraries(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	u, _ := currentUser(r)
	for _, lib := range libs {
		go s.scanLibrary(lib.ID, u.ID)
	}
	writeJSON(w, 200, len(libs))
}

func (s *Server) scanLibrary(libraryID, initiatorUserID int64) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	ctx := background()
	id, err := s.Store.CreateTask(ctx, "LIBRARY_SCAN")
	if err != nil {
		return
	}
	hub := s.ensureHub()
	sendProgress := func(payload map[string]any) {
		if initiatorUserID > 0 {
			hub.SendJSONToUser(initiatorUserID, "/user/queue/task-progress", payload)
			return
		}
		// Fallback when no initiator (background cron): admins / manageLibrary only.
		s.broadcastToPermissions("/user/queue/task-progress", payload, "admin", "manageLibrary")
	}
	sendProgress(map[string]any{
		"taskId": id, "taskType": "LIBRARY_SCAN", "message": "Starting library scan",
		"progress": 0, "taskStatus": "IN_PROGRESS",
	})
	res, err := scan.LibraryWithProgress(ctx, s.Store, s.Layout, libraryID, func(processed, total int, bookTitle string, bookID int64, imported bool) {
		pct := 0
		if total > 0 {
			pct = processed * 100 / total
		}
		sendProgress(map[string]any{
			"taskId": id, "taskType": "LIBRARY_SCAN",
			"message":  bookTitle,
			"progress": pct, "taskStatus": "IN_PROGRESS",
		})
		if imported && bookID > 0 {
			if uBooks, err := s.Store.GetBook(ctx, bookID, 0); err == nil && uBooks != nil {
				s.broadcastBookAdd(uBooks)
			}
		}
	})
	if err != nil {
		_ = s.Store.UpdateTask(ctx, id, "FAILED", err.Error(), nil)
		sendProgress(map[string]any{
			"taskId": id, "taskType": "LIBRARY_SCAN", "message": err.Error(),
			"progress": 100, "taskStatus": "FAILED",
		})
		return
	}
	msg := "imported=" + strconv.Itoa(res.Imported) + " skipped=" + strconv.Itoa(res.Skipped) + " errors=" + strconv.Itoa(res.Errors)
	prog := 100
	_ = s.Store.UpdateTask(ctx, id, "COMPLETED", msg, &prog)
	sendProgress(map[string]any{
		"taskId": id, "taskType": "LIBRARY_SCAN", "message": msg,
		"progress": 100, "taskStatus": "COMPLETED",
	})
}

func (s *Server) listLibraryBooks(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "libraryId")
	if err != nil {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	s.listBooksFiltered(w, r, &id)
}

func (s *Server) listBooks(w http.ResponseWriter, r *http.Request) {
	s.listBooksFiltered(w, r, queryInt64(r, "libraryId"))
}

func (s *Server) listBooksFiltered(w http.ResponseWriter, r *http.Request, libraryID *int64) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if libraryID != nil && !s.userCanAccessLibrary(r.Context(), u, *libraryID) {
		writeErr(w, 403, "Forbidden")
		return
	}
	q := firstNonEmpty(r.URL.Query().Get("q"), r.URL.Query().Get("query"), r.URL.Query().Get("search"))
	sort := r.URL.Query().Get("sort")
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", queryInt(r, "pageSize", 0))
	filter := s.magicFilter(r, u.ID)
	restrictions, _ := s.Store.ListContentRestrictions(r.Context(), u.ID)
	needAll := filter != "" || len(restrictions) > 0 || (!u.Permissions.Admin && libraryID == nil)
	if needAll {
		books, _, err := s.Store.ListBooks(r.Context(), u.ID, libraryID, q, 0, 0, sort)
		if err != nil {
			storeErr(w, err)
			return
		}
		if !u.Permissions.Admin && libraryID == nil {
			books = s.filterBooksByLibrary(r.Context(), u, books)
		}
		if filter != "" {
			books = rules.Filter(books, filter)
		}
		books, err = s.filterBooksForUser(r.Context(), u.ID, books)
		if err != nil {
			storeErr(w, err)
			return
		}
		total := len(books)
		if size > 0 {
			start := page * size
			if start > total {
				start = total
			}
			end := start + size
			if end > total {
				end = total
			}
			writeJSON(w, 200, model.NewPage(books[start:end], total, page, size))
			return
		}
		writeJSON(w, 200, books)
		return
	}
	books, total, err := s.Store.ListBooks(r.Context(), u.ID, libraryID, q, page, size, sort)
	if err != nil {
		storeErr(w, err)
		return
	}
	if size > 0 {
		writeJSON(w, 200, model.NewPage(books, total, page, size))
		return
	}
	writeJSON(w, 200, books)
}

func (s *Server) batchBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	raw := r.URL.Query().Get("ids")
	var ids []int64
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.ParseInt(p, 10, 64)
		if err == nil {
			ids = append(ids, n)
		}
	}
	var out []model.Book
	for _, id := range ids {
		b, err := s.Store.GetBook(r.Context(), id, u.ID)
		if err == nil && s.userCanAccessLibrary(r.Context(), u, b.LibraryID) {
			out = append(out, *b)
		}
	}
	out, err := s.filterBooksForUser(r.Context(), u.ID, out)
	if err != nil {
		storeErr(w, err)
		return
	}
	if out == nil {
		out = []model.Book{}
	}
	writeJSON(w, 200, out)
}

func (s *Server) getBook(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	b, ok := s.requireBookAccess(w, r, u, id)
	if !ok {
		return
	}
	writeJSON(w, 200, b)
}

func (s *Server) deleteBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanDeleteBook {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body struct {
		BookIDs []int64 `json:"bookIds"`
		IDs     []int64 `json:"ids"`
	}
	_ = readJSON(r, &body)
	ids := body.BookIDs
	if len(ids) == 0 {
		ids = body.IDs
	}
	if len(ids) == 0 {
		ids = parseIDList(r.URL.Query().Get("ids"))
	}
	ids = uniquePositiveIDs(ids)
	if len(ids) == 0 {
		writeJSON(w, 200, map[string]any{"deleted": []int64{}, "failedFileDeletions": []int64{}})
		return
	}
	ctx := r.Context()
	type fileTarget struct {
		bookID int64
		paths  []string
	}
	var targets []fileTarget
	for _, id := range ids {
		b, err := s.Store.GetBook(ctx, id, u.ID)
		if err != nil {
			storeErr(w, err)
			return
		}
		if !s.userCanAccessLibrary(ctx, u, b.LibraryID) {
			writeErr(w, http.StatusForbidden, "Forbidden")
			return
		}
		var paths []string
		if b.IsPhysical == nil || !*b.IsPhysical {
			files, _ := s.Store.ListBookFiles(ctx, id, nil)
			for _, f := range files {
				if f.FilePath != "" {
					paths = append(paths, f.FilePath)
				}
			}
		}
		targets = append(targets, fileTarget{bookID: id, paths: paths})
	}
	if err := s.Store.DeleteBooks(ctx, ids); err != nil {
		storeErr(w, err)
		return
	}
	failedFileDeletions := []int64{}
	for _, tgt := range targets {
		failed := false
		for _, p := range tgt.paths {
			s.suppressWatchPath(p)
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				failed = true
			}
		}
		if failed {
			failedFileDeletions = append(failedFileDeletions, tgt.bookID)
		}
	}
	if s.Hub != nil && len(ids) > 0 {
		s.broadcastBooksRemove(ids)
	}
	writeJSON(w, 200, map[string]any{"deleted": ids, "failedFileDeletions": failedFileDeletions})
}

func (s *Server) putProgress(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var req model.ReadProgressRequest
	if err := readJSON(r, &req); err != nil || req.BookID == 0 {
		writeErr(w, 400, "bookId is required")
		return
	}
	if err := s.Store.UpsertProgress(r.Context(), u.ID, req); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) putProgressForBook(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	var req model.ReadProgressRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	req.BookID = id
	if err := s.Store.UpsertProgress(r.Context(), u.ID, req); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getProgress(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	b, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"pdfProgress": b.PdfProgress, "epubProgress": b.EpubProgress,
		"cbxProgress": b.CbxProgress, "audiobookProgress": b.AudiobookProgress,
		"koreaderProgress": b.KoreaderProgress, "koboProgress": b.KoboProgress,
		"lastReadTime": b.LastReadTime, "dateFinished": b.DateFinished,
		"readStatus": b.ReadStatus, "personalRating": b.PersonalRating,
	})
}

type bookStatusUpdateResponse struct {
	BookID                 int64   `json:"bookId"`
	ReadStatus             *string `json:"readStatus"`
	ReadStatusModifiedTime *string `json:"readStatusModifiedTime"`
	DateFinished           *string `json:"dateFinished"`
}

type personalRatingUpdateResponse struct {
	BookID         int64 `json:"bookId"`
	PersonalRating *int  `json:"personalRating"`
}

func (s *Server) putReadStatus(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		BookIDs []int64 `json:"bookIds"`
		Status  string  `json:"status"`
	}
	if err := readJSON(r, &body); err != nil || len(body.BookIDs) == 0 || body.Status == "" {
		writeErr(w, 400, "bookIds and status are required")
		return
	}
	if len(body.BookIDs) > 1 && !u.Permissions.Admin && !u.Permissions.CanBulkResetBookReadStatus {
		writeErr(w, http.StatusForbidden, "permission denied: bulk reset book read status")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var dateFinished *string
	if strings.EqualFold(body.Status, "READ") {
		dateFinished = &now
	}
	if err := s.Store.SetReadStatus(r.Context(), u.ID, body.BookIDs, body.Status); err != nil {
		storeErr(w, err)
		return
	}
	status := body.Status
	out := make([]bookStatusUpdateResponse, 0, len(body.BookIDs))
	for _, id := range body.BookIDs {
		out = append(out, bookStatusUpdateResponse{BookID: id, ReadStatus: &status, ReadStatusModifiedTime: &now, DateFinished: dateFinished})
	}
	writeJSON(w, 200, out)
}

func (s *Server) putReadStatusOne(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	var body struct {
		Status string `json:"status"`
	}
	_ = readJSON(r, &body)
	if err := s.Store.SetReadStatus(r.Context(), u.ID, []int64{id}, body.Status); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readIDListBody accepts either a bare JSON array of book IDs (upstream
// contract for reset-progress / reset-personal-rating) or an object with a
// bookIds/ids field.
func readIDListBody(r *http.Request) ([]int64, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var ids []int64
		if err := json.Unmarshal(trimmed, &ids); err != nil {
			return nil, err
		}
		return ids, nil
	}
	var obj struct {
		BookIDs []int64 `json:"bookIds"`
		IDs     []int64 `json:"ids"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, err
	}
	if len(obj.BookIDs) > 0 {
		return obj.BookIDs, nil
	}
	return obj.IDs, nil
}

func (s *Server) resetProgress(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	ids, err := readIDListBody(r)
	if err != nil || len(ids) == 0 {
		writeErr(w, 400, "No book IDs provided")
		return
	}
	typ := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("type")))
	if typ == "" {
		typ = "BOOKLORE"
	}
	if len(ids) > 1 && !u.Permissions.Admin {
		switch typ {
		case "KOREADER":
			if !u.Permissions.CanBulkResetKoReaderReadProgress {
				writeErr(w, http.StatusForbidden, "permission denied: bulk reset koreader read progress")
				return
			}
		default: // BOOKLORE
			if !u.Permissions.CanBulkResetBookloreReadProgress {
				writeErr(w, http.StatusForbidden, "permission denied: bulk reset booklore read progress")
				return
			}
		}
	}
	results, err := s.Store.ResetProgressTyped(r.Context(), u.ID, ids, typ)
	if err != nil {
		storeErr(w, err)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	out := make([]bookStatusUpdateResponse, 0, len(ids))
	for _, id := range ids {
		var mt *string
		if results[id] {
			mt = &now
		}
		out = append(out, bookStatusUpdateResponse{BookID: id, ReadStatusModifiedTime: mt})
	}
	writeJSON(w, 200, out)
}

func (s *Server) putRating(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	var body struct {
		IDs    []int64 `json:"ids"`
		BookID int64   `json:"bookId"`
		Rating *int    `json:"rating"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	ids := body.IDs
	if len(ids) == 0 && body.BookID != 0 {
		ids = []int64{body.BookID}
	}
	if len(ids) == 0 || body.Rating == nil {
		writeErr(w, 400, "ids and rating are required")
		return
	}
	rating := *body.Rating
	for _, id := range ids {
		if err := s.Store.SetPersonalRating(r.Context(), u.ID, id, rating); err != nil {
			storeErr(w, err)
			return
		}
	}
	out := make([]personalRatingUpdateResponse, 0, len(ids))
	for _, id := range ids {
		r := rating
		out = append(out, personalRatingUpdateResponse{BookID: id, PersonalRating: &r})
	}
	writeJSON(w, 200, out)
}

func (s *Server) putRatingOne(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	var body struct {
		Rating int `json:"rating"`
	}
	_ = readJSON(r, &body)
	if err := s.Store.SetPersonalRating(r.Context(), u.ID, id, body.Rating); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) resetRating(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	ids, err := readIDListBody(r)
	if err != nil || len(ids) == 0 {
		writeErr(w, 400, "No book IDs provided")
		return
	}
	for _, id := range ids {
		if err := s.Store.SetPersonalRating(r.Context(), u.ID, id, 0); err != nil {
			storeErr(w, err)
			return
		}
	}
	out := make([]personalRatingUpdateResponse, 0, len(ids))
	for _, id := range ids {
		out = append(out, personalRatingUpdateResponse{BookID: id})
	}
	writeJSON(w, 200, out)
}

func (s *Server) continueReading(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 20, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	var out []model.Book
	for _, b := range books {
		if b.LastReadTime != nil {
			out = append(out, b)
		}
	}
	if out == nil {
		out = []model.Book{}
	}
	writeJSON(w, 200, out)
}

func (s *Server) recentlyAdded(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, queryInt(r, "size", 20), "addedOn,desc")
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, books)
}

func (s *Server) assignShelves(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		BookIDs           []int64 `json:"bookIds"`
		ShelvesToAssign   []int64 `json:"shelvesToAssign"`
		ShelvesToUnassign []int64 `json:"shelvesToUnassign"`
		ShelfIDs          []int64 `json:"shelfIds"`
		Replace           bool    `json:"replace"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	bookIDs := uniquePositiveIDs(body.BookIDs)
	assign := uniquePositiveIDs(body.ShelvesToAssign)
	unassign := uniquePositiveIDs(body.ShelvesToUnassign)
	legacy := len(assign) == 0 && len(unassign) == 0 && len(body.ShelfIDs) > 0
	if legacy {
		assign = uniquePositiveIDs(body.ShelfIDs)
	}
	ctx := r.Context()
	for _, sid := range append(append([]int64{}, assign...), unassign...) {
		if _, err := s.Store.GetShelf(ctx, sid, u.ID); err != nil {
			writeErr(w, http.StatusForbidden, "Cannot assign shelves that do not belong to the user.")
			return
		}
	}
	if len(bookIDs) > 0 {
		books, err := s.Store.GetBooksByIDs(ctx, u.ID, bookIDs)
		if err != nil {
			storeErr(w, err)
			return
		}
		if len(books) != len(bookIDs) {
			writeErr(w, http.StatusNotFound, "Book not found")
			return
		}
		for _, b := range books {
			if !s.Store.UserCanAccessLibrary(ctx, u.ID, b.LibraryID, u.Permissions.Admin) {
				writeErr(w, http.StatusForbidden, "Cannot assign shelves to a book the user cannot access.")
				return
			}
		}
	}
	if legacy && body.Replace {
		if err := s.Store.AssignShelvesForUser(ctx, u.ID, bookIDs, assign, true); err != nil {
			storeErr(w, err)
			return
		}
	} else {
		if err := s.Store.UnassignShelves(ctx, bookIDs, unassign); err != nil {
			storeErr(w, err)
			return
		}
		if err := s.Store.AssignShelvesForUser(ctx, u.ID, bookIDs, assign, false); err != nil {
			storeErr(w, err)
			return
		}
	}
	out, err := s.Store.GetBooksByIDs(ctx, u.ID, bookIDs)
	if err != nil {
		storeErr(w, err)
		return
	}
	if out == nil {
		out = []model.Book{}
	}
	writeJSON(w, 200, out)
}

func uniquePositiveIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	var out []int64
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (s *Server) downloadBook(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	isContent := strings.HasSuffix(r.URL.Path, "/content") || strings.Contains(r.URL.Path, "/epub/") || strings.Contains(r.URL.Path, "/pdf/")
	if !isContent && !u.Permissions.Admin && !u.Permissions.CanDownload {
		writeErr(w, 403, "Forbidden")
		return
	}
	var f *model.BookFile
	var fileID int64
	if raw := strings.TrimSpace(r.URL.Query().Get("fileId")); raw != "" {
		parsedID, perr := strconv.ParseInt(raw, 10, 64)
		if perr != nil || parsedID <= 0 {
			writeErr(w, 400, "invalid fileId")
			return
		}
		fileID = parsedID
	}
	f, err = s.resolveBookFile(r.Context(), id, r.URL.Query().Get("bookType"), fileID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if f.FilePath == "" {
		writeErr(w, 404, "File not found")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(f.FileName)+`"`)
	http.ServeFile(w, r, f.FilePath)
}

func (s *Server) serveCover(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	p := s.Layout.CoverPath(id)
	if _, err := os.Stat(p); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, p)
}

func (s *Server) serveBackupCover(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	p := s.Layout.BackupCoverPath(id)
	if _, err := os.Stat(p); err != nil {
		p = s.Layout.CoverPath(id)
	}
	if _, err := os.Stat(p); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, p)
}

func (s *Server) serveThumbnail(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	p := s.Layout.ThumbnailPath(id)
	if _, err := os.Stat(p); err != nil {
		p = s.Layout.CoverPath(id)
	}
	if _, err := os.Stat(p); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, p)
}

func (s *Server) uploadCover(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, 400, "expected multipart file")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "file is required")
		return
	}
	defer file.Close()
	hash, err := s.Layout.SaveCover(id, file)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	_ = s.Store.SetCoverHash(r.Context(), id, hash)
	s.broadcastCoverUpdate(id, hash)
	w.WriteHeader(http.StatusOK)
}

func (s *Server) coverFromURL(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireMetadataEdit(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	var body map[string]string
	_ = readJSON(r, &body)
	rawURL := body["url"]
	if rawURL == "" {
		writeErr(w, 400, "url is required")
		return
	}
	data, err := s.fetchSafeURL(r.Context(), rawURL, 8<<20)
	if err != nil {
		writeErr(w, 400, "failed to download cover: "+err.Error())
		return
	}
	hash, err := s.Layout.SaveCover(id, bytes.NewReader(data))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	_ = s.Store.SetCoverHash(r.Context(), id, hash)
	s.broadcastCoverUpdate(id, hash)
	w.WriteHeader(http.StatusOK)
}

func (s *Server) broadcastCoverUpdate(bookID int64, coverUpdatedOn string) {
	if s.Hub == nil {
		return
	}
	payload := []map[string]any{{"id": bookID, "coverUpdatedOn": coverUpdatedOn}}
	libID, err := s.Store.BookLibraryID(background(), bookID)
	if err != nil {
		s.Hub.BroadcastJSON("/user/queue/books-cover-update", payload)
		return
	}
	s.broadcastLibraryJSON("/user/queue/books-cover-update", libID, payload)
}

func (s *Server) updateMetadata(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	var raw map[string]any
	if err := readJSON(r, &raw); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	// Frontend sends MetadataUpdateWrapper {metadata, clearFlags}; also accept bare BookMetadata.
	metaRaw := raw
	clearRaw, _ := raw["clearFlags"].(map[string]any)
	if nested, ok := raw["metadata"].(map[string]any); ok && nested != nil {
		metaRaw = nested
	}
	bmeta, err := json.Marshal(metaRaw)
	if err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	var incoming model.BookMetadata
	if err := json.Unmarshal(bmeta, &incoming); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	q := r.URL.Query()
	opt := metaapply.Options{
		Clear:           metaapply.ParseClearFlags(clearRaw),
		ReplaceMode:     metaapply.ParseReplaceMode(q.Get("replaceMode")),
		MergeCategories: q.Get("mergeCategories") == "true",
		MergeMoods:      q.Get("mergeMoods") == "true",
		MergeTags:       q.Get("mergeTags") == "true",
	}
	u, _ := currentUser(r)
	curBook, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	current := model.BookMetadata{BookID: id}
	if curBook.Metadata != nil {
		current = *curBook.Metadata
		current.BookID = id
	}
	locks := metaapply.Locks{}
	if title, authors, categories, tags, cover, language, pageCount, seriesName, seriesNumber, subtitle, publisher, publishedDate, description, lerr := s.Store.MetadataLocks(r.Context(), id); lerr == nil {
		locks = metaapply.Locks{
			Title: title, Authors: authors, Categories: categories, Tags: tags, Cover: cover,
			Language: language, PageCount: pageCount, SeriesName: seriesName, SeriesNumber: seriesNumber,
			Subtitle: subtitle, Publisher: publisher, PublishedDate: publishedDate, Description: description,
		}
	}
	// Authors list: when JSON had authors key (including []), metaRaw contains it.
	if _, has := metaRaw["authors"]; !has {
		incoming.Authors = nil
	}
	if _, has := metaRaw["categories"]; !has {
		incoming.Categories = nil
	}
	if _, has := metaRaw["tags"]; !has {
		incoming.Tags = nil
	}
	if _, has := metaRaw["moods"]; !has {
		incoming.Moods = nil
	}
	applied := metaapply.Apply(current, incoming, locks, opt)
	applied.BookID = id
	if err := s.Store.ReplaceMetadata(r.Context(), id, applied, true); err != nil {
		storeErr(w, err)
		return
	}
	s.persistMetadataToDisk(r.Context(), id, applied)
	b, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if s.Hub != nil {
		s.broadcastBookUpdate(b)
	}
	if b.Metadata != nil {
		b.Metadata.BookID = id
		writeJSON(w, 200, b.Metadata)
		return
	}
	writeJSON(w, 200, applied)
}

func (s *Server) fetchMetadata(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title    string `json:"title"`
		Author   string `json:"author"`
		ISBN     string `json:"isbn"`
		Provider string `json:"provider"`
		BookID   int64  `json:"bookId"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if body.BookID != 0 && body.Title == "" {
		if u, ok := currentUser(r); ok {
			if b, err := s.Store.GetBook(r.Context(), body.BookID, u.ID); err == nil && b.Metadata != nil {
				body.Title = b.Metadata.Title
				if len(b.Metadata.Authors) > 0 {
					body.Author = b.Metadata.Authors[0]
				}
				if body.ISBN == "" {
					body.ISBN = firstNonEmpty(b.Metadata.Isbn13, b.Metadata.Isbn10)
				}
			}
		}
	}
	items, err := s.searchMetadata(r.Context(), body.Title, body.Author, body.ISBN, body.Provider)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	out := make([]model.BookMetadata, 0, len(items))
	for _, it := range items {
		out = append(out, infoToMetadata(it))
	}
	writeJSON(w, 200, out)
}

func (s *Server) refreshMetadata(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireMetadataEdit(w, r)
	if !ok {
		return
	}
	var body struct {
		BookIDs        []int64 `json:"bookIds"`
		LibraryID      int64   `json:"libraryId"`
		Provider       string  `json:"provider"`
		RefreshOptions struct {
			AllP1           string `json:"allP1"`
			AllP2           string `json:"allP2"`
			AllP3           string `json:"allP3"`
			AllP4           string `json:"allP4"`
			MergeCategories bool   `json:"mergeCategories"`
			ReplaceMode     string `json:"replaceMode"`
			RefreshCovers   *bool  `json:"refreshCovers"`
		} `json:"refreshOptions"`
	}
	_ = readJSON(r, &body)
	ctx := r.Context()

	bookIDs := uniquePositiveIDs(body.BookIDs)
	if len(bookIDs) == 0 && body.LibraryID > 0 {
		if !s.userCanAccessLibrary(ctx, u, body.LibraryID) {
			writeErr(w, http.StatusForbidden, "Forbidden")
			return
		}
		if books, _, err := s.Store.ListBooks(ctx, u.ID, &body.LibraryID, "", 0, 0, ""); err == nil {
			for _, b := range books {
				bookIDs = append(bookIDs, b.ID)
			}
		}
	}
	for _, id := range bookIDs {
		if _, ok := s.requireBookAccess(w, r, u, id); !ok {
			return
		}
	}

	providers := buildRefreshProviderList(body.Provider,
		body.RefreshOptions.AllP1, body.RefreshOptions.AllP2, body.RefreshOptions.AllP3, body.RefreshOptions.AllP4)
	if len(providers) == 0 {
		providers = s.enabledMetadataProviders(ctx)
	}
	refreshCovers := true
	if body.RefreshOptions.RefreshCovers != nil {
		refreshCovers = *body.RefreshOptions.RefreshCovers
	}
	replaceMode := metaapply.ReplaceMode(strings.ToUpper(strings.TrimSpace(body.RefreshOptions.ReplaceMode)))

	updated := 0
	total := len(bookIDs)
	taskID := fmt.Sprintf("metadata-refresh-%d", time.Now().UnixNano())
	if s.Hub != nil && u.ID != 0 {
		s.Hub.SendJSONToUser(u.ID, "/user/queue/book-metadata-batch-progress", map[string]any{
			"taskId": taskID, "completed": 0, "total": total, "message": "Starting", "status": "IN_PROGRESS", "review": false,
		})
	}
	for i, id := range bookIDs {
		okUpdated, title := s.refreshOneBookMetadata(ctx, id, providers, body.RefreshOptions.MergeCategories, replaceMode, refreshCovers)
		msg := "No match"
		if okUpdated {
			updated++
			msg = title
			if nb, err := s.Store.GetBook(ctx, id, 0); err == nil {
				s.broadcastBookUpdate(nb)
			}
		}
		if s.Hub != nil && u.ID != 0 {
			s.Hub.SendJSONToUser(u.ID, "/user/queue/book-metadata-batch-progress", map[string]any{
				"taskId": taskID, "completed": i + 1, "total": total, "message": msg, "status": "IN_PROGRESS", "review": false,
			})
		}
	}
	if s.Hub != nil && u.ID != 0 {
		s.Hub.SendJSONToUser(u.ID, "/user/queue/book-metadata-batch-progress", map[string]any{
			"taskId": taskID, "completed": total, "total": total, "message": "Done", "status": "COMPLETED", "review": false,
		})
	}
	writeJSON(w, 200, map[string]any{"updated": updated})
}

func buildRefreshProviderList(explicit string, priorities ...string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[strings.ToLower(p)] {
			return
		}
		seen[strings.ToLower(p)] = true
		out = append(out, p)
	}
	add(explicit)
	for _, p := range priorities {
		add(p)
	}
	return out
}

func (s *Server) refreshOneBookMetadata(ctx context.Context, bookID int64, providers []string, mergeCategories bool, replaceMode metaapply.ReplaceMode, refreshCovers bool) (bool, string) {
	b, err := s.Store.GetBook(ctx, bookID, 0)
	if err != nil || b == nil || b.Metadata == nil {
		return false, ""
	}
	author := ""
	if len(b.Metadata.Authors) > 0 {
		author = b.Metadata.Authors[0]
	}
	isbn := firstNonEmpty(b.Metadata.Isbn13, b.Metadata.Isbn10)
	if len(providers) == 0 {
		providers = s.enabledMetadataProviders(ctx)
	}

	var matchedInfo *metadata.Info
	for _, prov := range providers {
		items, serr := s.searchMetadata(ctx, b.Metadata.Title, author, isbn, prov)
		if serr == nil && len(items) > 0 {
			it := items[0]
			matchedInfo = &it
			break
		}
	}
	if matchedInfo == nil {
		return false, ""
	}

	tL, aL, cL, tgL, cvL, langL, pcL, snL, snumL, subL, pubL, pdL, descL, _ := s.Store.MetadataLocks(ctx, bookID)
	locks := metaapply.Locks{
		Title: tL, Authors: aL, Categories: cL, Tags: tgL, Cover: cvL,
		Language: langL, PageCount: pcL, SeriesName: snL, SeriesNumber: snumL,
		Subtitle: subL, Publisher: pubL, PublishedDate: pdL, Description: descL,
	}
	incoming := infoToMetadata(*matchedInfo)
	merged := metaapply.Apply(*b.Metadata, incoming, locks, metaapply.Options{
		ReplaceMode:     replaceMode,
		MergeCategories: mergeCategories,
	})
	if err := s.Store.ReplaceMetadata(ctx, bookID, merged, true); err != nil {
		return false, ""
	}
	s.persistMetadataToDisk(ctx, bookID, merged)

	if refreshCovers && !locks.Cover {
		coverData := matchedInfo.Cover
		if len(coverData) == 0 && strings.TrimSpace(matchedInfo.ThumbnailURL) != "" {
			if fetched, ferr := s.fetchSafeURL(ctx, matchedInfo.ThumbnailURL, 15<<20); ferr == nil && len(fetched) > 0 {
				coverData = fetched
			}
		}
		if len(coverData) > 0 {
			if h, herr := s.Layout.SaveCover(bookID, bytes.NewReader(coverData)); herr == nil {
				_ = s.Store.SetCoverHash(ctx, bookID, h)
				s.broadcastCoverUpdate(bookID, h)
			}
		}
	}
	return true, merged.Title
}

func infoToMetadata(it metadata.Info) model.BookMetadata {
	m := model.BookMetadata{
		Title: it.Title, Subtitle: it.Subtitle, Publisher: it.Publisher,
		Description: it.Description, Language: it.Language, Isbn13: it.ISBN13,
		Isbn10: it.ISBN10, Authors: it.Authors, Categories: it.Subjects,
		GoogleID: it.GoogleID, OpenlibraryID: it.OpenLibraryID, Provider: it.Provider,
		PageCount: it.PageCount, SeriesName: it.SeriesName, SeriesNumber: it.SeriesNumber,
		SeriesTotal: it.SeriesTotal, ExternalURL: it.ExternalURL, ThumbnailURL: it.ThumbnailURL,
		GoodreadsID: it.GoodreadsID, DoubanID: it.DoubanID, Asin: it.Asin,
		AgeRating: it.AgeRating, ContentRating: it.ContentRating,
		Rating: it.Rating, DoubanRating: it.DoubanRating, DoubanReviews: it.DoubanReviewCount,
	}
	if it.PublishedDate != "" {
		d := it.PublishedDate
		m.PublishedDate = &d
	}
	if strings.EqualFold(it.Provider, "GoodReads") || it.GoodreadsID != "" {
		if it.Rating != nil {
			m.GoodreadsRating = it.Rating
			m.Rating = it.Rating
		}
		if it.ReviewCount != nil {
			m.GoodreadsReviews = it.ReviewCount
		}
	}
	return m
}

func (s *Server) requireLibraryManage(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	u, ok := requireUser(w, r)
	if !ok {
		return u, false
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageLibrary {
		writeErr(w, 403, "Forbidden")
		return u, false
	}
	return u, true
}

func (s *Server) requireMetadataEdit(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	u, ok := requireUser(w, r)
	if !ok {
		return u, false
	}
	if !u.Permissions.Admin && !u.Permissions.CanEditMetadata {
		writeErr(w, 403, "Forbidden")
		return u, false
	}
	return u, true
}

func appendIDs(ids []int64, id int64) []int64 { return append(ids, id) }

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func background() context.Context { return context.Background() }

func (s *Server) broadcastLibraryJSON(destination string, libraryID int64, payload any) {
	if s.Hub == nil {
		return
	}
	users, err := s.Store.ListUsers(background())
	if err != nil {
		s.Hub.BroadcastJSON(destination, payload)
		return
	}
	for _, u := range users {
		if u == nil {
			continue
		}
		if s.Store.UserCanAccessLibrary(background(), u.ID, libraryID, u.Permissions.Admin) {
			s.Hub.SendJSONToUser(u.ID, destination, payload)
		}
	}
}

func (s *Server) broadcastBookUpdate(book *model.Book) {
	if s.Hub == nil || book == nil {
		return
	}
	s.broadcastLibraryJSON("/user/queue/book-update", book.LibraryID, book)
	s.broadcastLibraryJSON("/user/queue/book-metadata-update", book.LibraryID, book)
}

func (s *Server) broadcastBooksRemove(ids []int64) {
	if s.Hub == nil || len(ids) == 0 {
		return
	}
	libOf, err := s.Store.BookLibraryIDs(background(), ids)
	if err != nil || len(libOf) == 0 {
		s.Hub.BroadcastJSON("/user/queue/books-remove", ids)
		return
	}
	users, err := s.Store.ListUsers(background())
	if err != nil {
		s.Hub.BroadcastJSON("/user/queue/books-remove", ids)
		return
	}
	for _, u := range users {
		if u == nil {
			continue
		}
		visible := make([]int64, 0, len(ids))
		for _, id := range ids {
			libID := libOf[id]
			if s.Store.UserCanAccessLibrary(background(), u.ID, libID, u.Permissions.Admin) {
				visible = append(visible, id)
			}
		}
		if len(visible) > 0 {
			s.Hub.SendJSONToUser(u.ID, "/user/queue/books-remove", visible)
		}
	}
}

func (s *Server) broadcastBookAdd(book *model.Book) {
	if s.Hub == nil || book == nil {
		return
	}
	users, err := s.Store.ListUsers(background())
	if err != nil {
		s.Hub.BroadcastJSON("/user/queue/book-add", book)
		return
	}
	for _, u := range users {
		if u == nil {
			continue
		}
		if s.Store.UserCanAccessLibrary(background(), u.ID, book.LibraryID, u.Permissions.Admin) {
			s.Hub.SendJSONToUser(u.ID, "/user/queue/book-add", book)
			s.Hub.SendJSONToUser(u.ID, "/user/queue/log", map[string]any{
				"level":     "INFO",
				"severity":  "INFO",
				"message":   "Book added: " + book.Title,
				"timestamp": time.Now().UTC().Format(time.RFC3339),
			})
		}
	}
}

func (s *Server) broadcastToPermissions(destination string, payload any, keys ...string) {
	if s.Hub == nil {
		return
	}
	users, err := s.Store.ListUsersWithPermissions(background(), keys...)
	if err != nil || len(users) == 0 {
		return
	}
	for _, u := range users {
		if u != nil {
			s.Hub.SendJSONToUser(u.ID, destination, payload)
		}
	}
}
