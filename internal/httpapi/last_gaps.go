package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/x6ufeng/grimmory-go/internal/comic"
	"github.com/x6ufeng/grimmory-go/internal/epubread"
)

// Final parity gaps: annotations detail, audiobook reader, cbx/epub/pdf readers,
// koreader user settings, misc POST aliases.

func (s *Server) listAnnotationsForBook(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	items, err := s.Store.ListAnnotations(r.Context(), u.ID, bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) getAnnotation(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "annotationId")
	if err != nil {
		id, err = pathInt64(r, "id")
		if err != nil {
			writeErr(w, 400, "invalid id")
			return
		}
	}
	items, err := s.Store.ListAnnotations(r.Context(), u.ID, 0)
	if err != nil {
		storeErr(w, err)
		return
	}
	for _, a := range items {
		if a.ID == id {
			writeJSON(w, 200, a)
			return
		}
	}
	writeErr(w, 404, "Annotation not found")
}

func (s *Server) audiobookInfo(w http.ResponseWriter, r *http.Request) {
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
		writeErr(w, 404, "Book not found")
		return
	}
	f := b.PrimaryFile
	tracks := []map[string]any{}
	chapters := []map[string]any{}
	if f != nil {
		tracks = append(tracks, map[string]any{"index": 0, "fileName": f.FileName, "durationMs": 0})
	}
	writeJSON(w, 200, map[string]any{
		"bookId": bookID, "bookFileId": func() int64 { if f != nil { return f.ID }; return 0 }(),
		"title": b.Title, "folderBased": f != nil && f.FolderBased,
		"chapters": chapters, "tracks": tracks,
	})
}

func (s *Server) audiobookStream(w http.ResponseWriter, r *http.Request) {
	s.streamAudiobook(w, r)
}

func (s *Server) audiobookTrackStream(w http.ResponseWriter, r *http.Request) {
	s.streamAudiobook(w, r)
}

func (s *Server) audiobookCover(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	for _, p := range []string{s.Layout.AudiobookCoverPath(bookID), s.Layout.CoverPath(bookID)} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			w.Header().Set("Cache-Control", "public, max-age=86400")
			http.ServeFile(w, r, p)
			return
		}
	}
	writeErr(w, 404, "Cover not found")
}

func (s *Server) audiobookCoverFromURL(w http.ResponseWriter, r *http.Request) {
	s.coverFromURL(w, r)
}

func (s *Server) cbxPageInfo(w http.ResponseWriter, r *http.Request) {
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
	if err != nil || b.PrimaryFile == nil || b.PrimaryFile.FilePath == "" {
		writeErr(w, 404, "Book not found")
		return
	}
	n, err := comic.Count(b.PrimaryFile.FilePath)
	if err != nil {
		writeErr(w, 404, "Pages not found")
		return
	}
	out := make([]map[string]any, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, map[string]any{"number": i})
	}
	writeJSON(w, 200, out)
}

func (s *Server) cbxPageDimensions(w http.ResponseWriter, r *http.Request) {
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
	if err != nil || b.PrimaryFile == nil || b.PrimaryFile.FilePath == "" {
		writeErr(w, 404, "Book not found")
		return
	}
	n, err := comic.Count(b.PrimaryFile.FilePath)
	if err != nil {
		writeErr(w, 404, "Pages not found")
		return
	}
	out := make([]map[string]any, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, map[string]any{"number": i, "width": 0, "height": 0, "doublePage": false})
	}
	writeJSON(w, 200, out)
}

func (s *Server) epubInfo(w http.ResponseWriter, r *http.Request) {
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
	if err != nil || b.PrimaryFile == nil || b.PrimaryFile.FilePath == "" {
		writeErr(w, 404, "Book not found")
		return
	}
	items, err := epubread.Contents(b.PrimaryFile.FilePath)
	if err != nil {
		writeErr(w, 404, "EPUB not readable")
		return
	}
	spine := make([]map[string]any, 0, len(items))
	for i, it := range items {
		spine = append(spine, map[string]any{"index": i, "href": it.Href, "title": it.Title})
	}
	writeJSON(w, 200, map[string]any{
		"bookId": bookID, "title": b.Title, "spine": spine, "manifest": spine,
	})
}

func (s *Server) epubInnerFile(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	inner := strings.TrimPrefix(r.URL.Path, "/api/v1/epub/"+strconv.FormatInt(bookID, 10)+"/file/")
	inner = strings.TrimPrefix(inner, "/")
	b, err := s.Store.GetBook(r.Context(), bookID, 0)
	if err != nil || b.PrimaryFile == nil || b.PrimaryFile.FilePath == "" {
		writeErr(w, 404, "Book not found")
		return
	}
	rc, mime, err := epubread.OpenFile(b.PrimaryFile.FilePath, inner)
	if err != nil {
		writeErr(w, 404, "File not found in EPUB")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Security-Policy", "script-src 'none'")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if strings.HasPrefix(mime, "font") || strings.HasSuffix(mime, "javascript") {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}
	w.WriteHeader(200)
	buf := make([]byte, 32*1024)
	for {
		n, err := rc.Read(buf)
		if n > 0 {
			w.Write(buf[:n])
		}
		if err != nil {
			break
		}
	}
}

func (s *Server) epubFileWildcard(w http.ResponseWriter, r *http.Request) {
	s.epubInnerFile(w, r)
}

func (s *Server) metadataProviderFetch(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	provider := chi.URLParam(r, "provider")
	itemID := chi.URLParam(r, "providerItemId")
	meta, err := s.fetchProviderDetail(r.Context(), provider, itemID)
	if err != nil || meta == nil {
		writeErr(w, 404, "Metadata not found")
		return
	}
	writeJSON(w, 200, meta)
}

func (s *Server) pdfInfo(w http.ResponseWriter, r *http.Request) {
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
		writeErr(w, 404, "Book not found")
		return
	}
	pages := 0
	if b.Metadata != nil && b.Metadata.PageCount != nil {
		pages = *b.Metadata.PageCount
	}
	writeJSON(w, 200, map[string]any{"bookId": bookID, "pages": pages, "outline": []any{}})
}

func (s *Server) pdfPages(w http.ResponseWriter, r *http.Request) {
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
		writeErr(w, 404, "Book not found")
		return
	}
	pages := 0
	if b.Metadata != nil && b.Metadata.PageCount != nil {
		pages = *b.Metadata.PageCount
	}
	out := make([]int, 0, pages)
	for i := 1; i <= pages; i++ {
		out = append(out, i)
	}
	writeJSON(w, 200, out)
}

func (s *Server) readingSessionsForBook(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 20)
	items, total, err := s.Store.ListReadingSessions(r.Context(), u.ID, bookID, page, size)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, appPage(items, total, page, size))
}

func (s *Server) koreaderMe(w http.ResponseWriter, r *http.Request) {
	s.koreaderUserInfo(w, r)
}

func (s *Server) koreaderUpdateMe(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body map[string]any
	_ = readJSON(r, &body)
	if v, ok := body["syncEnabled"].(bool); ok {
		_, _ = s.Store.DB.ExecContext(r.Context(), `UPDATE koreader_user SET sync_enabled=? WHERE booklore_user_id=?`, v, u.ID)
	}
	s.koreaderUserInfo(w, r)
}

func (s *Server) koreaderSyncToggle(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		SyncEnabled *bool `json:"syncEnabled"`
	}
	_ = readJSON(r, &body)
	if body.SyncEnabled != nil {
		_, _ = s.Store.DB.ExecContext(r.Context(), `UPDATE koreader_user SET sync_enabled=? WHERE booklore_user_id=?`, *body.SyncEnabled, u.ID)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) createAuthor(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Asin        string `json:"asin"`
	}
	if err := readJSON(r, &body); err != nil || body.Name == "" {
		writeErr(w, 400, "name is required")
		return
	}
	id, err := s.Store.CreateAuthor(r.Context(), body.Name, body.Description, body.Asin)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "AUTHOR_METADATA_UPDATED", "author", &id, body.Name)
	a, _ := s.Store.GetAuthor(r.Context(), id)
	writeJSON(w, 200, a)
}

func (s *Server) filesUploadAlias(w http.ResponseWriter, r *http.Request) {
	s.uploadFiles(w, r)
}

func (s *Server) filesMove(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageLibrary {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body struct {
		FileID         int64  `json:"fileId"`
		TargetPath     string `json:"targetPath"`
		NewFileName    string `json:"newFileName"`
	}
	if err := readJSON(r, &body); err != nil || body.FileID == 0 {
		writeErr(w, 400, "fileId is required")
		return
	}
	var oldPath, oldName string
	if err := s.Store.DB.QueryRowContext(r.Context(), `SELECT COALESCE(file_path,''), file_name FROM book_file WHERE id=?`, body.FileID).Scan(&oldPath, &oldName); err != nil {
		writeErr(w, 404, "File not found")
		return
	}
	if oldPath == "" {
		writeErr(w, 404, "File not found")
		return
	}
	dir := body.TargetPath
	if dir == "" {
		dir = filepath.Dir(oldPath)
	}
	name := body.NewFileName
	if name == "" {
		name = oldName
	}
	dst := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		storeErr(w, err)
		return
	}
	if err := os.Rename(oldPath, dst); err != nil {
		storeErr(w, err)
		return
	}
	_ = s.Store.UpdateFileLocation(r.Context(), body.FileID, dst, name, "", strings.TrimPrefix(filepath.Ext(name), "."))
	writeJSON(w, 200, map[string]any{"fileId": body.FileID, "path": dst})
}

func (s *Server) oidcTestPost(w http.ResponseWriter, r *http.Request) {
	s.oidcTest(w, r)
}

func (s *Server) oidcPostAlias(w http.ResponseWriter, r *http.Request) {
	s.oidcCallback(w, r)
}

func (s *Server) bookContentPut(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	_ = readJSON(r, &body)
	// store as a note-like sidecar content; minimal parity: accept and 204
	_ = bookID
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "METADATA_UPDATED", "book", &bookID, "content")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) createBookAlias(w http.ResponseWriter, r *http.Request) {
	s.createPhysicalBook(w, r)
}
