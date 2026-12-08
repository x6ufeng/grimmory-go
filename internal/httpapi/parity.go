package httpapi

import (
	"net/http"
	"os"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/sidecar"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func (s *Server) bookRecommendations(w http.ResponseWriter, r *http.Request) {
	// Similarity engine is not ported yet; return an empty list with the correct shape.
	writeJSON(w, 200, []any{})
}

func (s *Server) listReviews(w http.ResponseWriter, r *http.Request) {
	// Public review download providers are not wired; empty list keeps UI usable.
	writeJSON(w, 200, []any{})
}

func (s *Server) listBookNotesV2(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, _ := pathInt64(r, "bookId")
	items, err := s.Store.ListBookNotesV2(r.Context(), u.ID, bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) createBookNoteV2(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		BookID       int64  `json:"bookId"`
		CFI          string `json:"cfi"`
		SelectedText string `json:"selectedText"`
		NoteContent  string `json:"noteContent"`
		Color        string `json:"color"`
		ChapterTitle string `json:"chapterTitle"`
	}
	if err := readJSON(r, &body); err != nil || body.BookID == 0 || body.CFI == "" || body.NoteContent == "" {
		writeErr(w, 400, "bookId, cfi and noteContent are required")
		return
	}
	n, err := s.Store.CreateBookNoteV2(r.Context(), u.ID, body.BookID, body.CFI, body.SelectedText, body.NoteContent, body.Color, body.ChapterTitle)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, n)
}

func (s *Server) updateBookNoteV2(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	var body struct {
		NoteContent  *string `json:"noteContent"`
		Color        *string `json:"color"`
		ChapterTitle *string `json:"chapterTitle"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	n, err := s.Store.UpdateBookNoteV2(r.Context(), u.ID, id, body.NoteContent, body.Color, body.ChapterTitle)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, n)
}

func (s *Server) deleteBookNoteV2(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if err := s.Store.DeleteBookNoteV2(r.Context(), u.ID, id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) createReadingSession(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body map[string]any
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	bookID, _ := body["bookId"].(float64)
	if bookID == 0 {
		writeErr(w, 400, "bookId is required")
		return
	}
	bookType, _ := body["bookType"].(string)
	var duration *int
	if v, ok := body["durationSeconds"].(float64); ok {
		d := int(v)
		duration = &d
	}
	num := func(k string) *float64 {
		if v, ok := body[k].(float64); ok {
			return &v
		}
		return nil
	}
	str := func(k string) string {
		v, _ := body[k].(string)
		return v
	}
	id, err := s.Store.CreateReadingSession(r.Context(), u.ID, int64(bookID), store.ReadingSessionInput{
		BookType:      bookType,
		Duration:      duration,
		StartProgress: num("startProgress"),
		EndProgress:   num("endProgress"),
		ProgressDelta: num("progressDelta"),
		StartLocation: str("startLocation"),
		EndLocation:   str("endLocation"),
	})
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id})
}

func (s *Server) listReadingSessions(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID := queryInt(r, "bookId", 0)
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 20)
	items, total, err := s.Store.ListReadingSessions(r.Context(), u.ID, int64(bookID), page, size)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"content": items, "totalElements": total, "number": page, "size": size,
		"totalPages": (total + size - 1) / max(size, 1),
	})
}

func (s *Server) listBookmarks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID := queryInt64(r, "bookId")
	if bookID == nil {
		writeJSON(w, 200, []any{})
		return
	}
	items, err := s.Store.ListBookmarks(r.Context(), u.ID, *bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) createBookmark(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		BookID     int64  `json:"bookId"`
		Title      string `json:"title"`
		CFI        string `json:"cfi"`
		PageNumber *int   `json:"pageNumber"`
		Page       *int   `json:"page"`
		Color      string `json:"color"`
		Notes      string `json:"notes"`
		Priority   *int   `json:"priority"`
	}
	if err := readJSON(r, &body); err != nil || body.BookID == 0 {
		writeErr(w, 400, "bookId is required")
		return
	}
	pg := body.PageNumber
	if pg == nil {
		pg = body.Page
	}
	bm, err := s.Store.CreateBookmark(r.Context(), u.ID, body.BookID, body.Title, body.CFI, pg, body.Color, body.Notes, body.Priority)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, bm)
}

func (s *Server) deleteBookmark(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if err := s.Store.DeleteBookmark(r.Context(), u.ID, id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getSidecar(w http.ResponseWriter, r *http.Request) {
	id, _ := pathInt64(r, "bookId")
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	doc, err := sidecar.Read(f.FilePath)
	if err != nil {
		if os.IsNotExist(err) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, doc)
}

func (s *Server) sidecarStatus(w http.ResponseWriter, r *http.Request) {
	id, _ := pathInt64(r, "bookId")
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	status := "MISSING"
	if _, err := os.Stat(sidecar.PathFor(f.FilePath)); err == nil {
		status = "IN_SYNC" // lightweight: presence only
	}
	writeJSON(w, 200, map[string]string{"status": status})
}

func (s *Server) exportSidecar(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	u, _ := currentUser(r)
	b, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	md := model.BookMetadata{BookID: id}
	if b.Metadata != nil {
		md = *b.Metadata
		md.BookID = id
	}
	if _, err := sidecar.Write(f.FilePath, md, ""); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"message": "Sidecar metadata exported successfully"})
}

func (s *Server) getAuthor(w http.ResponseWriter, r *http.Request) {
	id, _ := pathInt64(r, "id")
	a, err := s.Store.GetAuthor(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, a)
}

func (s *Server) authorPhoto(w http.ResponseWriter, r *http.Request) {
	id, _ := pathInt64(r, "id")
	candidates := []string{
		s.Layout.AuthorPhotoPath(id),
		s.Layout.AuthorThumbnailPath(id),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			http.ServeFile(w, r, c)
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

func (s *Server) userStatsHeatmap(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, []any{})
}

func (s *Server) oidcTest(w http.ResponseWriter, r *http.Request) {
	settings, err := s.loadAppSettings(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	enabled, _ := settings["oidcEnabled"].(bool)
	if !enabled || s.Cfg.OIDC.ForceDisable {
		writeJSON(w, 200, map[string]any{"ok": false, "message": "OIDC is disabled"})
		return
	}
	issuer := s.Cfg.OIDC.Issuer
	if issuer == "" {
		if det := asMap(settings["oidcProviderDetails"]); det != nil {
			issuer, _ = det["issuerUri"].(string)
		}
	}
	writeJSON(w, 200, map[string]any{
		"ok": issuer != "", "issuer": issuer, "message": "OIDC configuration present",
	})
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
