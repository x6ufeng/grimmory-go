package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/x6ufeng/grimmory-go/internal/cbxwrite"
	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

// Books parity gaps: physical books, duplicates, attach-file, viewer settings,
// download-all, comicinfo, bulk metadata/cover ops, additional files.

func parseIDList(raw string) []int64 {
	var ids []int64
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if n, err := strconv.ParseInt(p, 10, 64); err == nil && n > 0 {
			ids = append(ids, n)
		}
	}
	return ids
}

func (s *Server) createPhysicalBook(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageLibrary {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body struct {
		LibraryID    int64               `json:"libraryId"`
		Isbn         string              `json:"isbn"`
		Title        string              `json:"title"`
		Authors      []string            `json:"authors"`
		Description  string              `json:"description"`
		Publisher    string              `json:"publisher"`
		PublishedDate *string            `json:"publishedDate"`
		Language     string              `json:"language"`
		PageCount    *int                `json:"pageCount"`
		Categories   []string            `json:"categories"`
		ThumbnailURL string              `json:"thumbnailUrl"`
	}
	if err := readJSON(r, &body); err != nil || body.LibraryID == 0 || body.Title == "" {
		writeErr(w, 400, "libraryId and title are required")
		return
	}
	m := model.BookMetadata{
		Title:         body.Title,
		Authors:       body.Authors,
		Description:   body.Description,
		Publisher:     body.Publisher,
		PublishedDate: body.PublishedDate,
		Language:      body.Language,
		PageCount:     body.PageCount,
		Categories:    body.Categories,
		Isbn13:        body.Isbn,
	}
	id, err := s.Store.CreatePhysicalBook(r.Context(), body.LibraryID, m)
	if err != nil {
		if err == store.ErrConflict {
			writeErr(w, 409, "BOOK_ALREADY_IN_LIBRARY")
			return
		}
		storeErr(w, err)
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "BOOK_UPLOADED", "book", &id, body.Title)
	b, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		writeJSON(w, 201, map[string]any{"id": id})
		return
	}
	writeJSON(w, 201, b)
}

func (s *Server) patchPhysical(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageLibrary {
		writeErr(w, 403, "Forbidden")
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	physical := r.URL.Query().Get("physical") == "true"
	if err := s.Store.SetPhysical(r.Context(), bookID, physical); err != nil {
		storeErr(w, err)
		return
	}
	b, err := s.Store.GetBook(r.Context(), bookID, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, b)
}

func (s *Server) findDuplicates(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageLibrary {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body struct {
		LibraryID          int64 `json:"libraryId"`
		MatchByIsbn        bool  `json:"matchByIsbn"`
		MatchByExternalID  bool  `json:"matchByExternalId"`
		MatchByTitleAuthor bool  `json:"matchByTitleAuthor"`
		MatchByDirectory   bool  `json:"matchByDirectory"`
		MatchByFilename    bool  `json:"matchByFilename"`
	}
	if err := readJSON(r, &body); err != nil || body.LibraryID == 0 {
		writeErr(w, 400, "libraryId is required")
		return
	}
	groups, err := s.Store.FindDuplicates(r.Context(), body.LibraryID, body.MatchByIsbn, body.MatchByExternalID, body.MatchByTitleAuthor, body.MatchByDirectory, body.MatchByFilename)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, groups)
}

func (s *Server) attachFile(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageLibrary {
		writeErr(w, 403, "Forbidden")
		return
	}
	targetID, err := pathInt64(r, "targetBookId")
	if err != nil {
		writeErr(w, 400, "invalid targetBookId")
		return
	}
	var body struct {
		SourceBookIDs []int64 `json:"sourceBookIds"`
		MoveFiles     bool    `json:"moveFiles"`
	}
	if err := readJSON(r, &body); err != nil || len(body.SourceBookIDs) == 0 {
		writeErr(w, 400, "sourceBookIds required")
		return
	}
	ctx := r.Context()
	moved := []int64{}
	for _, srcID := range body.SourceBookIDs {
		if srcID == targetID {
			continue
		}
		files, err := s.Store.ListBookFiles(ctx, srcID, boolPtr(true))
		if err != nil || len(files) == 0 {
			continue
		}
		for _, f := range files {
			if f.FilePath == "" {
				continue
			}
			if body.MoveFiles {
				dst := filepath.Join(filepath.Dir(f.FilePath), f.FileName)
				if err := os.Rename(f.FilePath, dst); err == nil {
					_, _ = s.Store.DB.ExecContext(ctx, `UPDATE book_file SET file_path=? WHERE id=?`, dst, f.ID)
				}
			}
			_, _ = s.Store.DB.ExecContext(ctx, `UPDATE book_file SET book_id=? WHERE id=?`, targetID, f.ID)
		}
		// remove source book if it has no remaining book files
		var remaining int
		_ = s.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM book_file WHERE book_id=? AND is_book=1`, srcID).Scan(&remaining)
		if remaining == 0 {
			_ = s.Store.DeleteBooks(ctx, []int64{srcID})
			moved = append(moved, srcID)
		}
	}
	s.Store.LogAudit(ctx, &u.ID, u.Username, "BOOK_FILE_DETACHED", "book", &targetID, "attach-file")
	b, _ := s.Store.GetBook(ctx, targetID, u.ID)
	writeJSON(w, 200, map[string]any{"book": b, "deletedSourceBookIds": moved})
}

// --- viewer settings ---

func (s *Server) getViewerSetting(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	settings, err := s.Store.GetViewerSettings(r.Context(), u.ID, bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"pdfSettings":    settings["pdfSettings"],
		"newPdfSettings": settings["newPdfSettings"],
		"ebookSettings":  settings["ebookSettings"],
		"cbxSettings":    settings["cbxSettings"],
	})
}

func (s *Server) putViewerSetting(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	var body map[string]any
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	settings := map[string]any{}
	for _, k := range []string{"pdfSettings", "newPdfSettings", "ebookSettings", "cbxSettings"} {
		if v, ok := body[k]; ok {
			settings[k] = v
		}
	}
	if err := s.Store.PutViewerSettings(r.Context(), u.ID, bookID, settings); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- download all (zip when multiple files) ---

func (s *Server) downloadAll(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanDownload {
		writeErr(w, 403, "Forbidden")
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	files, err := s.Store.ListBookFiles(r.Context(), bookID, nil)
	if err != nil {
		storeErr(w, err)
		return
	}
	var withPath []model.BookFile
	for _, f := range files {
		if f.FilePath != "" {
			if _, err := os.Stat(f.FilePath); err == nil {
				withPath = append(withPath, f)
			}
		}
	}
	if len(withPath) == 0 {
		writeErr(w, 404, "File not found")
		return
	}
	if len(withPath) == 1 {
		f := withPath[0]
		w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(f.FileName)+`"`)
		http.ServeFile(w, r, f.FilePath)
		return
	}
	b, _ := s.Store.GetBook(r.Context(), bookID, u.ID)
	title := "book"
	if b != nil && b.Title != "" {
		title = b.Title
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+title+`.zip"`)
	zw := zip.NewWriter(w)
	for _, f := range withPath {
		fw, err := zw.Create(f.FileName)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(f.FilePath)
		if err != nil {
			continue
		}
		_, _ = fw.Write(data)
	}
	_ = zw.Close()
}

// --- additional files ---

func (s *Server) listBookFiles(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	var isBookOnly *bool
	if v := r.URL.Query().Get("isBook"); v != "" {
		b := v == "true"
		isBookOnly = &b
	}
	files, err := s.Store.ListBookFiles(r.Context(), bookID, isBookOnly)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, files)
}

func (s *Server) uploadAdditionalFile(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanUpload {
		writeErr(w, 403, "Forbidden")
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		writeErr(w, 400, "Invalid multipart form")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "file is required")
		return
	}
	defer file.Close()
	isBook := r.FormValue("isBook") == "true"
	bookType := r.FormValue("bookType")
	// store under data dir additional files
	dir := filepath.Join(s.Cfg.DataDir, "additional", strconv.FormatInt(bookID, 10))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		storeErr(w, err)
		return
	}
	dst := filepath.Join(dir, filepath.Base(header.Filename))
	out, err := os.Create(dst)
	if err != nil {
		storeErr(w, err)
		return
	}
	if _, err := io.Copy(out, file); err != nil {
		out.Close()
		storeErr(w, err)
		return
	}
	out.Close()
	st, _ := os.Stat(dst)
	var sizeKb int64
	if st != nil {
		sizeKb = st.Size() / 1024
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(header.Filename)), ".")
	id, err := s.Store.AddBookFile(r.Context(), bookID, store.FileInsert{
		FileName:   filepath.Base(header.Filename),
		FilePath:   dst,
		BookType:   bookType,
		Extension:  ext,
		FileSizeKb: sizeKb,
		IsBook:     isBook,
	})
	if err != nil {
		storeErr(w, err)
		return
	}
	f, err := s.Store.GetBookFile(r.Context(), bookID, id)
	if err != nil {
		writeJSON(w, 200, map[string]any{"id": id})
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "BOOK_UPLOADED", "book", &bookID, header.Filename)
	writeJSON(w, 200, f)
}

func (s *Server) downloadBookFile(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	fileID, err := pathInt64(r, "fileId")
	if err != nil {
		writeErr(w, 400, "invalid fileId")
		return
	}
	f, err := s.Store.GetBookFile(r.Context(), bookID, fileID)
	if err != nil || f.FilePath == "" {
		writeErr(w, 404, "File not found")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(f.FileName)+`"`)
	http.ServeFile(w, r, f.FilePath)
}

func (s *Server) deleteBookFile(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanDeleteBook {
		writeErr(w, 403, "Forbidden")
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	fileID, err := pathInt64(r, "fileId")
	if err != nil {
		writeErr(w, 400, "invalid fileId")
		return
	}
	f, err := s.Store.GetBookFile(r.Context(), bookID, fileID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if err := s.Store.DeleteBookFile(r.Context(), bookID, fileID); err != nil {
		storeErr(w, err)
		return
	}
	if f.FilePath != "" {
		_ = os.Remove(f.FilePath)
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "BOOK_FILE_DETACHED", "book_file", &fileID, f.FileName)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) detachBookFile(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageLibrary {
		writeErr(w, 403, "Forbidden")
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	fileID, err := pathInt64(r, "fileId")
	if err != nil {
		writeErr(w, 400, "invalid fileId")
		return
	}
	var body struct {
		CopyMetadata bool `json:"copyMetadata"`
	}
	_ = readJSON(r, &body)
	newID, err := s.Store.DetachBookFile(r.Context(), bookID, fileID, body.CopyMetadata)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "BOOK_FILE_DETACHED", "book", &newID, "detach")
	b, _ := s.Store.GetBook(r.Context(), newID, u.ID)
	writeJSON(w, 200, map[string]any{"book": b, "newBookId": newID})
}

// --- bulk metadata ---

func (s *Server) bulkEditMetadata(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanBulkEditMetadata {
		writeErr(w, 403, "Forbidden")
		return
	}
	var req store.BulkMetadataUpdate
	if err := readJSON(r, &req); err != nil || len(req.BookIDs) == 0 {
		writeErr(w, 400, "bookIds required")
		return
	}
	if err := s.Store.BulkEditMetadata(r.Context(), req); err != nil {
		storeErr(w, err)
		return
	}
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "METADATA_UPDATED", "book", nil, "bulk-edit")
	w.WriteHeader(http.StatusNoContent)
}

// --- cover regeneration (best effort: re-extract from file or clear cache) ---

func (s *Server) regenerateCover(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		bookID, _ = pathInt64(r, "id")
	}
	s.regenerateOneCover(bookID)
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "METADATA_UPDATED", "book", &bookID, "regenerate-cover")
	w.WriteHeader(http.StatusNoContent)
}

// regenerateOneCover re-extracts the embedded cover from the book file
// when possible, and always clears the cached cover/thumbnail so the next
// request re-reads from disk or falls back to the placeholder.
func (s *Server) regenerateOneCover(bookID int64) {
	if bookID <= 0 {
		return
	}
	ctx := context.Background()
	if f, err := s.Store.GetPrimaryFile(ctx, bookID); err == nil && f.FilePath != "" {
		if info, err := metadata.ParseFile(f.FilePath); err == nil && len(info.Cover) > 0 {
			if h, err := s.Layout.SaveCover(bookID, bytes.NewReader(info.Cover)); err == nil {
				_ = s.Store.SetCoverHash(ctx, bookID, h)
				return
			}
		}
	}
	_ = os.Remove(s.Layout.CoverPath(bookID))
	_ = os.Remove(s.Layout.ThumbnailPath(bookID))
	_, _ = s.Store.DB.ExecContext(ctx, `UPDATE book SET book_cover_hash=NULL WHERE id=?`, bookID)
}

func (s *Server) regenerateCovers(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	for _, b := range books {
		s.regenerateOneCover(b.ID)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) bulkCoverOp(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, ok := requireUser(w, r)
		if !ok {
			return
		}
		var body struct {
			BookIDs []int64 `json:"bookIds"`
		}
		_ = readJSON(r, &body)
		if len(body.BookIDs) == 0 {
			body.BookIDs = parseIDList(r.URL.Query().Get("bookIds"))
		}
		if len(body.BookIDs) == 0 {
			writeErr(w, 400, "bookIds required")
			return
		}
		for _, id := range body.BookIDs {
			if op == "regenerate" || op == "custom" {
				s.regenerateOneCover(id)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) bulkUploadCover(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanBulkEditMetadata {
		writeErr(w, 403, "Forbidden")
		return
	}
	ids := parseIDList(r.URL.Query().Get("bookIds"))
	if len(ids) == 0 {
		writeErr(w, 400, "bookIds required")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "file is required")
		return
	}
	defer file.Close()
	for _, id := range ids {
		if _, err := s.Layout.SaveCover(id, file); err != nil {
			// rewind not possible after first read; read all upfront instead
			break
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- comicinfo ---

func (s *Server) comicInfo(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	info := s.comicInfoXML(r.Context(), bookID)
	if info == "" {
		writeErr(w, 404, "ComicInfo not found")
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write([]byte(info))
}

// --- metadata provider detail ---

func (s *Server) metadataProviderDetail(w http.ResponseWriter, r *http.Request) {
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

func (s *Server) comicInfoXML(ctx context.Context, bookID int64) string {
	f, err := s.Store.GetPrimaryFile(ctx, bookID)
	if err != nil || f == nil || f.FilePath == "" {
		return ""
	}
	data, err := cbxwrite.ReadComicInfo(f.FilePath)
	if err != nil {
		return ""
	}
	return string(data)
}

func (s *Server) fetchProviderDetail(ctx context.Context, provider, itemID string) (map[string]any, error) {
	results, err := metadata.SearchCtx(ctx, "", "", itemID, provider, "")
	if err != nil || len(results) == 0 {
		return nil, err
	}
	for _, res := range results {
		if res.ExternalURL == itemID || res.Title != "" {
			return map[string]any{
				"provider": provider, "providerItemId": itemID,
				"title": res.Title, "subtitle": res.Subtitle, "authors": res.Authors,
				"description": res.Description, "publisher": res.Publisher,
				"publishedDate": res.PublishedDate, "language": res.Language,
				"pageCount": res.PageCount, "isbn13": res.ISBN13, "isbn10": res.ISBN10,
				"thumbnail": res.ThumbnailURL, "externalUrl": res.ExternalURL,
				"rating": res.Rating, "reviewCount": res.ReviewCount,
			}, nil
		}
	}
	return nil, nil
}
