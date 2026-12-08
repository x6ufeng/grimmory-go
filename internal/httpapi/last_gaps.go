package httpapi

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/x6ufeng/grimmory-go/internal/comic"
	"github.com/x6ufeng/grimmory-go/internal/epubread"
	"github.com/x6ufeng/grimmory-go/internal/fingerprint"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/pathpattern"
	"github.com/x6ufeng/grimmory-go/internal/pdfread"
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
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	if _, ok := s.requireBookAccess(w, r, u, bookID); !ok {
		return
	}
	f, err := s.resolveBookFile(r.Context(), bookID, r.URL.Query().Get("bookType"), 0)
	if err != nil || f.FilePath == "" {
		writeErr(w, 404, "Book not found")
		return
	}
	pages, err := comic.ListPages(f.FilePath)
	if err != nil {
		writeErr(w, 404, "Pages not found")
		return
	}
	writeJSON(w, 200, pages)
}

func (s *Server) cbxPageDimensions(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	if _, ok := s.requireBookAccess(w, r, u, bookID); !ok {
		return
	}
	f, err := s.resolveBookFile(r.Context(), bookID, r.URL.Query().Get("bookType"), 0)
	if err != nil || f.FilePath == "" {
		writeErr(w, 404, "Book not found")
		return
	}
	dims, err := comic.Dimensions(f.FilePath)
	if err != nil {
		writeErr(w, 404, "Pages not found")
		return
	}
	writeJSON(w, 200, dims)
}

func (s *Server) epubInfo(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	if _, ok := s.requireBookAccess(w, r, u, bookID); !ok {
		return
	}
	f, err := s.resolveBookFile(r.Context(), bookID, r.URL.Query().Get("bookType"), 0)
	if err != nil || f.FilePath == "" {
		writeErr(w, 404, "Book not found")
		return
	}
	info, err := epubread.Inspect(f.FilePath)
	if err != nil {
		writeErr(w, 404, "EPUB not readable")
		return
	}
	writeJSON(w, 200, info)
}

func (s *Server) epubInnerFile(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	if _, ok := s.requireBookAccess(w, r, u, bookID); !ok {
		return
	}
	f, err := s.resolveBookFile(r.Context(), bookID, r.URL.Query().Get("bookType"), 0)
	if err != nil || f.FilePath == "" {
		writeErr(w, 404, "Book not found")
		return
	}
	inner := chi.URLParam(r, "*")
	if inner == "" {
		inner = strings.TrimPrefix(r.URL.Path, "/api/v1/epub/"+strconv.FormatInt(bookID, 10)+"/file/")
	}
	inner = strings.TrimPrefix(inner, "/")
	if decoded, decErr := url.PathUnescape(inner); decErr == nil {
		inner = decoded
	}
	rc, mime, err := epubread.OpenFileResolved(f.FilePath, inner)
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
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	b, ok := s.requireBookAccess(w, r, u, bookID)
	if !ok {
		return
	}
	pages := 0
	outline := []pdfread.OutlineItem{}
	if f, ferr := s.resolveBookFile(r.Context(), bookID, r.URL.Query().Get("bookType"), 0); ferr == nil && f.FilePath != "" {
		if info, ierr := pdfread.Inspect(f.FilePath); ierr == nil {
			pages = info.PageCount
			if info.Outline != nil {
				outline = info.Outline
			}
		}
	}
	if pages == 0 && b.Metadata != nil && b.Metadata.PageCount != nil {
		pages = *b.Metadata.PageCount
	}
	writeJSON(w, 200, map[string]any{"bookId": bookID, "pageCount": pages, "pages": pages, "outline": outline})
}

func (s *Server) pdfPages(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	b, ok := s.requireBookAccess(w, r, u, bookID)
	if !ok {
		return
	}
	pages := 0
	if f, ferr := s.resolveBookFile(r.Context(), bookID, r.URL.Query().Get("bookType"), 0); ferr == nil && f.FilePath != "" {
		if info, ierr := pdfread.Inspect(f.FilePath); ierr == nil {
			pages = info.PageCount
		}
	}
	if pages == 0 && b.Metadata != nil && b.Metadata.PageCount != nil {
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
	writeJSON(w, 200, model.NewNestedPage(items, total, page, size))
}

func (s *Server) koreaderUpdateMe(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanSyncKoReader {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		SyncEnabled *bool  `json:"syncEnabled"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	uname := strings.TrimSpace(body.Username)
	if uname == "" {
		uname = u.Username
	}
	var passMD5 string
	if body.Password != "" {
		sum := md5.Sum([]byte(body.Password))
		passMD5 = hex.EncodeToString(sum[:])
	}
	if body.Username != "" || body.Password != "" {
		if _, err := s.Store.EnsureKoreaderUser(r.Context(), u.ID, uname, passMD5); err != nil {
			storeErr(w, err)
			return
		}
	}
	if body.SyncEnabled != nil {
		_, _ = s.Store.DB.ExecContext(r.Context(), `UPDATE koreader_user SET sync_enabled=?, updated_at=datetime('now') WHERE booklore_user_id=?`, *body.SyncEnabled, u.ID)
	}
	s.koreaderUserInfo(w, r)
}

func (s *Server) koreaderSyncToggle(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanSyncKoReader {
		writeErr(w, 403, "Forbidden")
		return
	}
	var enabled *bool
	if raw := strings.TrimSpace(r.URL.Query().Get("enabled")); raw != "" {
		if b, err := strconv.ParseBool(raw); err == nil {
			enabled = &b
		}
	}
	if enabled == nil {
		var body struct {
			SyncEnabled *bool `json:"syncEnabled"`
		}
		_ = readJSON(r, &body)
		enabled = body.SyncEnabled
	}
	if enabled == nil {
		writeErr(w, 400, "enabled is required")
		return
	}
	res, err := s.Store.DB.ExecContext(r.Context(), `UPDATE koreader_user SET sync_enabled=?, updated_at=datetime('now') WHERE booklore_user_id=?`, *enabled, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, 404, "KOReader user not configured")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) koreaderSyncWithGrimmory(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanSyncKoReader {
		writeErr(w, 403, "Forbidden")
		return
	}
	var enabled *bool
	if raw := strings.TrimSpace(r.URL.Query().Get("enabled")); raw != "" {
		if b, err := strconv.ParseBool(raw); err == nil {
			enabled = &b
		}
	}
	if enabled == nil {
		var body struct {
			Enabled                  *bool `json:"enabled"`
			SyncProgressWithGrimmory *bool `json:"syncProgressWithGrimmory"`
		}
		_ = readJSON(r, &body)
		if body.Enabled != nil {
			enabled = body.Enabled
		} else {
			enabled = body.SyncProgressWithGrimmory
		}
	}
	if enabled == nil {
		writeErr(w, 400, "enabled is required")
		return
	}
	res, err := s.Store.DB.ExecContext(r.Context(), `UPDATE koreader_user SET sync_progress_with_grimmory=?, updated_at=datetime('now') WHERE booklore_user_id=?`, *enabled, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, 404, "KOReader user not configured")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) createAuthor(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanEditMetadata && !u.Permissions.CanManageLibrary {
		writeErr(w, 403, "Forbidden")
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

func moveFileSafe(src, dst string) error {
	if src == dst {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// Cross-device fallback: copy + remove.
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(src)
	return nil
}

func (s *Server) filesMove(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageLibrary && !u.Permissions.CanMoveOrganizeFiles {
		writeErr(w, 403, "Forbidden")
		return
	}
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	var batch struct {
		Moves []struct {
			BookID              int64  `json:"bookId"`
			TargetLibraryID     *int64 `json:"targetLibraryId"`
			TargetLibraryPathID *int64 `json:"targetLibraryPathId"`
		} `json:"moves"`
	}
	if err := json.Unmarshal(raw, &batch); err == nil && len(batch.Moves) > 0 {
		ctx := r.Context()
		for _, mv := range batch.Moves {
			if mv.BookID <= 0 {
				writeErr(w, 400, "bookId is required")
				return
			}
			b, ok := s.requireBookAccess(w, r, u, mv.BookID)
			if !ok {
				return
			}
			targetLibID := b.LibraryID
			if mv.TargetLibraryID != nil && *mv.TargetLibraryID > 0 {
				targetLibID = *mv.TargetLibraryID
			}
			if !s.userCanAccessLibrary(ctx, u, targetLibID) {
				writeErr(w, 403, "Forbidden")
				return
			}
			lib, err := s.Store.GetLibrary(ctx, targetLibID)
			if err != nil {
				storeErr(w, err)
				return
			}
			if len(lib.Paths) == 0 {
				writeErr(w, 400, "Target library has no paths")
				return
			}
			destPath := lib.Paths[0]
			if mv.TargetLibraryPathID != nil && *mv.TargetLibraryPathID > 0 {
				found := false
				for _, lp := range lib.Paths {
					if lp.ID == *mv.TargetLibraryPathID {
						destPath = lp
						found = true
						break
					}
				}
				if !found {
					writeErr(w, 400, "targetLibraryPathId does not belong to target library")
					return
				}
			}
			files, err := s.Store.ListBookFiles(ctx, mv.BookID, nil)
			if err != nil {
				storeErr(w, err)
				return
			}
			for _, f := range files {
				if f.FilePath == "" {
					continue
				}
				rel := filepath.Base(f.FileName)
				if rel == "" || rel == "." {
					rel = filepath.Base(f.FilePath)
				}
				if lib.FileNamingPattern != "" && b.Metadata != nil {
					rel = pathpattern.Resolve(lib.FileNamingPattern, pathpattern.Input{
						Title:           b.Metadata.Title,
						Subtitle:        b.Metadata.Subtitle,
						Authors:         b.Metadata.Authors,
						SeriesName:      b.Metadata.SeriesName,
						SeriesNumber:    b.Metadata.SeriesNumber,
						Language:        b.Metadata.Language,
						Publisher:       b.Metadata.Publisher,
						ISBN13:          b.Metadata.Isbn13,
						ISBN10:          b.Metadata.Isbn10,
						CurrentFilename: filepath.Base(f.FileName),
						FolderBased:     f.FolderBased,
					})
				} else if f.FileSubPath != "" {
					rel = f.FileSubPath
				}
				dst, err := pathpattern.SafeJoin(destPath.Path, rel)
				if err != nil {
					writeErr(w, 400, err.Error())
					return
				}
				s.suppressWatchPath(f.FilePath, dst)
				if err := moveFileSafe(f.FilePath, dst); err != nil {
					storeErr(w, err)
					return
				}
				newName := filepath.Base(dst)
				subPath, _ := filepath.Rel(destPath.Path, dst)
				_ = s.Store.UpdateFileLocation(ctx, f.ID, dst, newName, filepath.ToSlash(subPath), strings.TrimPrefix(filepath.Ext(newName), "."))
			}
			_, _ = s.Store.DB.ExecContext(ctx, `UPDATE book SET library_id=?, library_path_id=? WHERE id=?`, targetLibID, destPath.ID, mv.BookID)
			if nb, err := s.Store.GetBook(ctx, mv.BookID, u.ID); err == nil {
				s.broadcastBookUpdate(nb)
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	var body struct {
		FileID      int64  `json:"fileId"`
		TargetPath  string `json:"targetPath"`
		NewFileName string `json:"newFileName"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.FileID == 0 {
		writeErr(w, 400, "fileId or moves is required")
		return
	}
	var oldPath, oldName string
	var libID int64
	if err := s.Store.DB.QueryRowContext(r.Context(), `SELECT COALESCE(bf.file_path,''), bf.file_name, b.library_id FROM book_file bf JOIN book b ON b.id=bf.book_id WHERE bf.id=?`, body.FileID).Scan(&oldPath, &oldName, &libID); err != nil {
		writeErr(w, 404, "File not found")
		return
	}
	if oldPath == "" {
		writeErr(w, 404, "File not found")
		return
	}
	if !s.userCanAccessLibrary(r.Context(), u, libID) {
		writeErr(w, 403, "Forbidden")
		return
	}
	lib, err := s.Store.GetLibrary(r.Context(), libID)
	if err != nil {
		storeErr(w, err)
		return
	}
	dir := body.TargetPath
	if dir == "" {
		dir = filepath.Dir(oldPath)
	}
	name := filepath.Base(body.NewFileName)
	if body.NewFileName == "" || name == "." || name == ".." {
		name = filepath.Base(oldName)
	}
	dst := filepath.Clean(filepath.Join(dir, name))
	insideLib := false
	for _, lp := range lib.Paths {
		absRoot, err1 := filepath.Abs(lp.Path)
		absDst, err2 := filepath.Abs(dst)
		if err1 == nil && err2 == nil && strings.HasPrefix(absDst, absRoot+string(filepath.Separator)) {
			insideLib = true
			break
		}
	}
	if !insideLib {
		writeErr(w, 400, "targetPath must stay within a library root")
		return
	}
	s.suppressWatchPath(oldPath, dst)
	if err := moveFileSafe(oldPath, dst); err != nil {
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
	if !u.Permissions.Admin && !u.Permissions.CanEditMetadata {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	if _, ok := s.requireBookAccess(w, r, u, bookID); !ok {
		return
	}
	f, err := s.resolveBookFile(r.Context(), bookID, r.URL.Query().Get("bookType"), 0)
	if err != nil || f.FilePath == "" {
		writeErr(w, 404, "File not found")
		return
	}
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 512<<20))
	if err != nil {
		writeErr(w, 400, "Failed to read request body")
		return
	}
	if len(data) == 0 {
		writeErr(w, 400, "Content is required")
		return
	}
	if strings.EqualFold(filepath.Ext(f.FilePath), ".pdf") || strings.EqualFold(f.BookType, "PDF") {
		if !bytes.HasPrefix(data, []byte("%PDF-")) {
			writeErr(w, 400, "Invalid PDF content")
			return
		}
	}
	s.suppressWatchPath(f.FilePath)
	tmpPath := f.FilePath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		storeErr(w, err)
		return
	}
	if err := os.Rename(tmpPath, f.FilePath); err != nil {
		_ = os.Remove(tmpPath)
		storeErr(w, err)
		return
	}
	sizeKb := int64(len(data)) / 1024
	hash, _ := fingerprint.File(f.FilePath)
	if hash != "" {
		_, _ = s.Store.DB.ExecContext(r.Context(), `UPDATE book_file SET file_size_kb=?, current_hash=? WHERE id=?`, sizeKb, hash, f.ID)
	} else {
		_, _ = s.Store.DB.ExecContext(r.Context(), `UPDATE book_file SET file_size_kb=? WHERE id=?`, sizeKb, f.ID)
	}
	pdfread.Invalidate(f.FilePath)
	s.Store.LogAudit(r.Context(), &u.ID, u.Username, "METADATA_UPDATED", "book", &bookID, "content")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) createBookAlias(w http.ResponseWriter, r *http.Request) {
	s.createPhysicalBook(w, r)
}
