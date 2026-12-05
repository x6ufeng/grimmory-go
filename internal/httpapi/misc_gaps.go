package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/x6ufeng/grimmory-go/internal/auth"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

// --- Audit logs (admin only) ---

func (s *Server) listAuditLogs(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	f := store.AuditFilter{
		Action:   r.URL.Query().Get("action"),
		Username: r.URL.Query().Get("username"),
		From:     r.URL.Query().Get("from"),
		To:       r.URL.Query().Get("to"),
		Page:     queryInt(r, "page", 0),
		Size:     clampSize(queryInt(r, "size", 25), 25, 200),
	}
	if id := queryInt64(r, "userId"); id != nil {
		f.UserID = id
	}
	items, total, err := s.Store.ListAuditLogs(r.Context(), f)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, appPage(items, total, f.Page, f.Size))
}

func (s *Server) auditUsernames(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	names, err := s.Store.AuditUsernames(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, names)
}

// --- OIDC group mappings (admin only) ---

func (s *Server) listOidcGroupMappings(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok || !u.Permissions.Admin {
		if ok {
			writeErr(w, http.StatusForbidden, "Forbidden")
		}
		return
	}
	items, err := s.Store.ListOidcGroupMappings(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) createOidcGroupMapping(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok || !u.Permissions.Admin {
		if ok {
			writeErr(w, http.StatusForbidden, "Forbidden")
		}
		return
	}
	var m store.OidcGroupMapping
	if err := readJSON(r, &m); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	out, err := s.Store.CreateOidcGroupMapping(r.Context(), m)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "OIDC_GROUP_MAPPING_CREATED", "oidc_group_mapping", &out.ID, m.OidcGroup)
	writeJSON(w, 200, out)
}

func (s *Server) updateOidcGroupMapping(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok || !u.Permissions.Admin {
		if ok {
			writeErr(w, http.StatusForbidden, "Forbidden")
		}
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	var m store.OidcGroupMapping
	if err := readJSON(r, &m); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	m.ID = id
	if err := s.Store.UpdateOidcGroupMapping(r.Context(), m); err != nil {
		storeErr(w, err)
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "OIDC_GROUP_MAPPING_UPDATED", "oidc_group_mapping", &id, m.OidcGroup)
	writeJSON(w, 200, m)
}

func (s *Server) deleteOidcGroupMapping(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok || !u.Permissions.Admin {
		if ok {
			writeErr(w, http.StatusForbidden, "Forbidden")
		}
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	if err := s.Store.DeleteOidcGroupMapping(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "OIDC_GROUP_MAPPING_DELETED", "oidc_group_mapping", &id, "")
	writeJSON(w, 200, map[string]any{"deleted": true})
}

// --- OPDS users v2 ---

func (s *Server) listOpdsUsersV2(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListOpdsUsersV2(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) createOpdsUserV2(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Username  string `json:"username"`
		Password  string `json:"password"`
		SortOrder string `json:"sortOrder"`
	}
	if err := readJSON(r, &body); err != nil || body.Username == "" || body.Password == "" {
		writeErr(w, 400, "username and password are required")
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		storeErr(w, err)
		return
	}
	out, err := s.Store.CreateOpdsUserV2(r.Context(), u.ID, body.Username, hash, body.SortOrder)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			writeErr(w, 409, "Username already in use")
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) updateOpdsUserV2(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	var body struct {
		SortOrder string `json:"sortOrder"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if err := s.Store.UpdateOpdsUserV2Sort(r.Context(), id, u.ID, body.SortOrder); err != nil {
		storeErr(w, err)
		return
	}
	item, _ := s.Store.GetOpdsUserV2(r.Context(), id, u.ID)
	writeJSON(w, 200, item)
}

func (s *Server) deleteOpdsUserV2(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	if err := s.Store.DeleteOpdsUserV2(r.Context(), id, u.ID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Reviews ---

func (s *Server) listBookReviews(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	items, err := s.Store.ListBookReviews(r.Context(), bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if len(items) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) deleteBookReview(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	if err := s.Store.DeleteBookReview(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteBookReviewsForBook(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	if err := s.Store.DeleteBookReviewsForBook(r.Context(), bookID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) refreshBookReviews(w http.ResponseWriter, r *http.Request) {
	// External review fetching is not wired; return current stored list.
	s.listBookReviews(w, r)
}

// --- Legacy book notes (v1) ---

func (s *Server) listBookNotes(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, _ := pathInt64(r, "bookId")
	items, err := s.Store.ListBookNotes(r.Context(), u.ID, bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) upsertBookNote(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		ID      int64  `json:"id"`
		BookID  int64  `json:"bookId"`
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if err := readJSON(r, &body); err != nil || body.BookID == 0 {
		writeErr(w, 400, "bookId is required")
		return
	}
	out, err := s.Store.UpsertBookNote(r.Context(), u.ID, body.BookID, body.ID, body.Title, body.Content)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) deleteBookNote(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "noteId")
	if err != nil {
		id, err = pathInt64(r, "id")
		if err != nil {
			writeErr(w, 400, "invalid noteId")
			return
		}
	}
	if err := s.Store.DeleteBookNote(r.Context(), u.ID, id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Bookmarks detail ---

func (s *Server) listBookmarksForBook(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	items, err := s.Store.ListBookmarks(r.Context(), u.ID, bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) getBookmark(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookmarkId")
	if err != nil {
		id, err = pathInt64(r, "id")
		if err != nil {
			writeErr(w, 400, "invalid bookmarkId")
			return
		}
	}
	items, err := s.Store.ListBookmarks(r.Context(), u.ID, 0)
	if err != nil {
		storeErr(w, err)
		return
	}
	for _, bm := range items {
		if bm.ID == id {
			writeJSON(w, 200, bm)
			return
		}
	}
	writeErr(w, 404, "Bookmark not found")
}

func (s *Server) updateBookmark(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookmarkId")
	if err != nil {
		id, err = pathInt64(r, "id")
		if err != nil {
			writeErr(w, 400, "invalid bookmarkId")
			return
		}
	}
	var body struct {
		Title *string `json:"title"`
		CFI   *string `json:"cfi"`
		Color *string `json:"color"`
		Notes *string `json:"notes"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if body.Notes != nil || body.Color != nil {
		if err := s.Store.UpdateBookmark(r.Context(), u.ID, id, body.Notes, body.Color); err != nil {
			storeErr(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- PDF annotations ---

func (s *Server) getPdfAnnotations(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	data, found, err := s.Store.GetPdfAnnotations(r.Context(), u.ID, bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !found {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, 200, map[string]any{"data": data})
}

func (s *Server) putPdfAnnotations(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	var body map[string]string
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if err := s.Store.SavePdfAnnotations(r.Context(), u.ID, bookID, body["data"]); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deletePdfAnnotations(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	if err := s.Store.DeletePdfAnnotations(r.Context(), u.ID, bookID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Hardcover sync settings (stored in user_settings) ---

func (s *Server) getHardcoverSyncSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	settings, err := s.Store.UserSettings(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	key, _ := settings["hardcoverApiKey"].(string)
	enabled, _ := settings["hardcoverSyncEnabled"].(bool)
	writeJSON(w, 200, map[string]any{"hardcoverApiKey": key, "hardcoverSyncEnabled": enabled})
}

func (s *Server) putHardcoverSyncSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		HardcoverAPIKey       string `json:"hardcoverApiKey"`
		HardcoverSyncEnabled  bool   `json:"hardcoverSyncEnabled"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	ctx := r.Context()
	if err := s.Store.UpsertUserSetting(ctx, u.ID, "hardcoverApiKey", strings.TrimSpace(body.HardcoverAPIKey)); err != nil {
		storeErr(w, err)
		return
	}
	if err := s.Store.UpsertUserSetting(ctx, u.ID, "hardcoverSyncEnabled", body.HardcoverSyncEnabled); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"hardcoverApiKey": strings.TrimSpace(body.HardcoverAPIKey), "hardcoverSyncEnabled": body.HardcoverSyncEnabled})
}

// --- Icons (stored under DATA_DIR/icons/svg) ---

var unsafeIconChars = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func iconDir(s *Server) string {
	return filepath.Join(s.Cfg.DataDir, "icons", "svg")
}

func sanitizeIconName(name string) string {
	name = unsafeIconChars.ReplaceAllString(name, "_")
	if !strings.HasSuffix(name, ".svg") {
		name += ".svg"
	}
	return name
}

func (s *Server) listIcons(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	page := queryInt(r, "page", 0)
	size := clampSize(queryInt(r, "size", 50), 50, 500)
	dir := iconDir(s)
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSON(w, 200, appPage([]string{}, 0, page, size))
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".svg") {
			names = append(names, strings.TrimSuffix(e.Name(), ".svg"))
		}
	}
	sort.Strings(names)
	total := len(names)
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	writeJSON(w, 200, appPage(names[start:end], total, page, size))
}

func (s *Server) getIconContent(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	name := sanitizeIconName(chi.URLParam(r, "svgName"))
	data, err := os.ReadFile(filepath.Join(iconDir(s), name))
	if err != nil {
		writeErr(w, 404, "Icon not found")
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

func (s *Server) getAllIconContents(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	entries, err := os.ReadDir(iconDir(s))
	out := map[string]string{}
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".svg") {
				continue
			}
			if data, err := os.ReadFile(filepath.Join(iconDir(s), e.Name())); err == nil {
				out[strings.TrimSuffix(e.Name(), ".svg")] = string(data)
			}
		}
	}
	writeJSON(w, 200, out)
}

func validSvg(data string) bool {
	t := strings.TrimSpace(data)
	return (strings.HasPrefix(t, "<svg") || strings.HasPrefix(t, "<?xml")) && strings.Contains(t, "</svg>")
}

func (s *Server) createIcon(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageIcons {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	var body struct {
		SvgName string `json:"svgName"`
		SvgData string `json:"svgData"`
	}
	if err := readJSON(r, &body); err != nil || body.SvgName == "" || !validSvg(body.SvgData) {
		writeErr(w, 400, "svgName and valid svgData are required")
		return
	}
	if err := s.saveIcon(body.SvgName, body.SvgData); err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"created": true})
}

func (s *Server) saveIcon(name, data string) error {
	fname := sanitizeIconName(name)
	dir := iconDir(s)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, fname)
	if _, err := os.Stat(path); err == nil {
		return os.ErrExist
	}
	return os.WriteFile(path, []byte(data), 0o644)
}

func (s *Server) createIconsBatch(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageIcons {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	var body struct {
		Icons []struct {
			SvgName string `json:"svgName"`
			SvgData string `json:"svgData"`
		} `json:"icons"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	type result struct {
		IconName     string `json:"iconName"`
		Success      bool   `json:"success"`
		ErrorMessage string `json:"errorMessage,omitempty"`
	}
	results := make([]result, 0, len(body.Icons))
	success, failure := 0, 0
	for _, ic := range body.Icons {
		r := result{IconName: ic.SvgName}
		if ic.SvgName == "" || !validSvg(ic.SvgData) {
			r.ErrorMessage = "invalid svg"
			failure++
		} else if err := s.saveIcon(ic.SvgName, ic.SvgData); err != nil {
			r.ErrorMessage = "already exists"
			failure++
		} else {
			r.Success = true
			success++
		}
		results = append(results, r)
	}
	writeJSON(w, 200, map[string]any{
		"totalRequested": len(body.Icons),
		"successCount":   success,
		"failureCount":   failure,
		"results":        results,
	})
}

func (s *Server) deleteIcon(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageIcons {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	name := sanitizeIconName(chi.URLParam(r, "svgName"))
	err := os.Remove(filepath.Join(iconDir(s), name))
	if err != nil {
		writeErr(w, 404, "Icon not found")
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": true})
}

// --- Metadata tasks ---

func (s *Server) getMetadataTask(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskId")
	t, err := s.Store.GetMetadataTask(r.Context(), taskID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, t)
}

func (s *Server) listActiveMetadataTasks(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListActiveMetadataTasks(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) deleteMetadataTask(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskId")
	if err := s.Store.DeleteMetadataTask(r.Context(), taskID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setMetadataProposalStatus(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskId")
	proposalID, err := pathInt64(r, "proposalId")
	if err != nil {
		writeErr(w, 400, "invalid proposalId")
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		writeErr(w, 400, "status is required")
		return
	}
	if err := s.Store.SetMetadataProposalStatus(r.Context(), taskID, proposalID, status); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"id": proposalID, "status": status})
}

// --- Web notebook (read-only unified view) ---

func (s *Server) notebookEntriesAll(w http.ResponseWriter, r *http.Request, limit int) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	type entry struct {
		appNotebookEntry
		BookTitle string `json:"bookTitle"`
	}
	var out []entry
	for _, b := range books {
		entries, err := s.appNotebookEntries(r.Context(), u.ID, b.ID)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if search != "" && !strings.Contains(strings.ToLower(e.Text+e.Note+e.ChapterTitle+b.Title), search) {
				continue
			}
			out = append(out, entry{appNotebookEntry: e, BookTitle: b.Title})
			if limit > 0 && len(out) >= limit {
				break
			}
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	writeJSON(w, 200, out)
}

func (s *Server) listNotebook(w http.ResponseWriter, r *http.Request) {
	page := queryInt(r, "page", 0)
	size := clampSize(queryInt(r, "size", 50), 50, 200)
	// fetch enough then paginate in memory
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	var all []appNotebookEntry
	for _, b := range books {
		entries, err := s.appNotebookEntries(r.Context(), u.ID, b.ID)
		if err == nil {
			all = append(all, entries...)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].CreatedAt > all[j].CreatedAt })
	total := len(all)
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	writeJSON(w, 200, appPage(all[start:end], total, page, size))
}

func (s *Server) exportNotebook(w http.ResponseWriter, r *http.Request) {
	s.notebookEntriesAll(w, r, 50000)
}

func (s *Server) notebookBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	type opt struct {
		BookID    int64  `json:"bookId"`
		BookTitle string `json:"bookTitle"`
	}
	out := []opt{}
	for _, b := range books {
		entries, err := s.appNotebookEntries(r.Context(), u.ID, b.ID)
		if err != nil || len(entries) == 0 {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(b.Title), search) {
			continue
		}
		out = append(out, opt{BookID: b.ID, BookTitle: b.Title})
		if len(out) >= 50 {
			break
		}
	}
	writeJSON(w, 200, out)
}

// --- Authors gaps ---

func (s *Server) deleteAuthors(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var ids []int64
	if err := readJSON(r, &ids); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	ctx := r.Context()
	for _, id := range ids {
		if err := s.Store.DeleteAuthor(ctx, id); err == nil {
			s.Store.LogAudit(ctx, &u.ID, u.Username, "AUTHOR_DELETED", "author", &id, "")
		}
	}
	writeJSON(w, 200, map[string]any{"deleted": ids})
}

func (s *Server) authorsForBook(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	b, err := s.Store.GetBook(r.Context(), bookID, 0)
	if err != nil {
		storeErr(w, err)
		return
	}
	names := []string{}
	if b != nil && b.Metadata != nil {
		names = b.Metadata.Authors
	}
	writeJSON(w, 200, names)
}

func (s *Server) authorByName(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	authors, err := s.Store.ListAuthors(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	for _, a := range authors {
		if strings.EqualFold(a.Name, name) {
			_, hasPhoto := s.authorPhotoExists(a.ID)
			writeJSON(w, 200, map[string]any{
				"id": a.ID, "name": a.Name, "description": a.Description, "asin": a.Asin, "bookCount": a.BookCount, "hasPhoto": hasPhoto,
			})
			return
		}
	}
	writeErr(w, 404, "Author not found")
}

// --- Email provider/recipient detail + set-default ---

func (s *Server) getEmailProvider(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	p, err := s.Store.GetEmailProvider(r.Context(), u.ID, id)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) setDefaultEmailProvider(w http.ResponseWriter, r *http.Request) {
	s.setDefaultEmail(w, r, "email_provider_v2")
}

func (s *Server) setDefaultEmailRecipient(w http.ResponseWriter, r *http.Request) {
	s.setDefaultEmail(w, r, "email_recipient_v2")
}

func (s *Server) setDefaultEmail(w http.ResponseWriter, r *http.Request, table string) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	if !strings.HasSuffix(table, "_v2") {
		writeErr(w, 400, "bad table")
		return
	}
	ctx := r.Context()
	if _, err := s.Store.DB.ExecContext(ctx, `UPDATE `+table+` SET is_default=0 WHERE user_id=?`, u.ID); err != nil {
		storeErr(w, err)
		return
	}
	if _, err := s.Store.DB.ExecContext(ctx, `UPDATE `+table+` SET is_default=1 WHERE id=? AND user_id=?`, id, u.ID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getEmailRecipient(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	rc, err := s.Store.GetEmailRecipient(r.Context(), u.ID, id)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, rc)
}

// --- Tasks gaps ---

func (s *Server) startTask(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body map[string]any
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	taskType, _ := body["taskType"].(string)
	if taskType == "" {
		taskType, _ = body["taskId"].(string)
	}
	id, err := s.Store.CreateTask(r.Context(), taskType)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "TASK_EXECUTED", "task", nil, taskType)
	writeJSON(w, 202, map[string]any{"id": id, "taskType": taskType, "status": "RUNNING", "message": "Task accepted"})
}

func (s *Server) cancelTask(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskId")
	res, err := s.Store.DB.ExecContext(r.Context(), `UPDATE tasks SET status='CANCELLED', completed_at=datetime('now') WHERE id=?`, taskID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, 404, "Task not found")
		return
	}
	writeJSON(w, 200, map[string]any{"id": taskID, "status": "CANCELLED"})
}

func (s *Server) lastTasks(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	rows, err := s.Store.DB.QueryContext(r.Context(), `SELECT id, type, status, COALESCE(message,''), COALESCE(progress,0), created_at, updated_at, COALESCE(completed_at,'') FROM tasks t WHERE created_at = (SELECT MAX(created_at) FROM tasks t2 WHERE t2.type = t.type) ORDER BY type`)
	if err != nil {
		storeErr(w, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, typ, status, msg, created, updated, completed string
		var progress int
		if err := rows.Scan(&id, &typ, &status, &msg, &progress, &created, &updated, &completed); err == nil {
			items = append(items, map[string]any{"id": id, "type": typ, "status": status, "message": msg, "progress": progress, "createdAt": created, "updatedAt": updated, "completedAt": completed})
		}
	}
	writeJSON(w, 200, items)
}

func (s *Server) updateTaskCron(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	taskType := chi.URLParam(r, "taskType")
	var body struct {
		CronExpression string `json:"cronExpression"`
		Enabled        bool   `json:"enabled"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if err := s.Store.UpsertUserSetting(r.Context(), u.ID, "taskCron:"+taskType, map[string]any{"cronExpression": body.CronExpression, "enabled": body.Enabled}); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"taskType": taskType, "cronExpression": body.CronExpression, "enabled": body.Enabled})
}

// --- v2 book-notes get one ---

func (s *Server) getBookNoteV2(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	for _, b := range books {
		notes, err := s.Store.ListBookNotesV2(r.Context(), u.ID, b.ID)
		if err != nil {
			continue
		}
		for _, n := range notes {
			if n.ID == id {
				writeJSON(w, 200, n)
				return
			}
		}
	}
	writeErr(w, 404, "Note not found")
}

// --- media author photo/thumbnail, audiobook cover ---

func (s *Server) authorPhotoMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "authorId")
	if err != nil {
		writeErr(w, 400, "invalid authorId")
		return
	}
	thumb := strings.HasSuffix(r.URL.Path, "/thumbnail")
	candidates := []string{s.Layout.AuthorPhotoPath(id)}
	if thumb {
		candidates = []string{s.Layout.AuthorThumbnailPath(id), s.Layout.AuthorPhotoPath(id)}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Cache-Control", "private, max-age=3600")
			http.ServeFile(w, r, c)
			return
		}
	}
	writeErr(w, 404, "Photo not found")
}

func (s *Server) audiobookCoverMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	thumb := strings.HasSuffix(r.URL.Path, "/audiobook-thumbnail")
	candidates := []string{s.Layout.CoverPath(id)}
	if thumb {
		candidates = []string{s.Layout.ThumbnailPath(id), s.Layout.CoverPath(id)}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			w.Header().Set("Cache-Control", "private, max-age=3600")
			http.ServeFile(w, r, c)
			return
		}
	}
	writeErr(w, 404, "Cover not found")
}
