package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/comic"
	"github.com/x6ufeng/grimmory-go/internal/epubread"
	"github.com/x6ufeng/grimmory-go/internal/kepub"
	"github.com/x6ufeng/grimmory-go/internal/model"
)

func (s *Server) kepubCachePath(bookID int64, fileHash, src string) string {
	name := fmt.Sprintf("%d", bookID)
	if fileHash != "" {
		name += "-" + fileHash
	} else {
		name += "-" + filepath.Base(src)
	}
	return filepath.Join(s.Layout.DataDir, "kepub", name+".kepub.epub")
}

// ensureKepub converts an EPUB to KEPUB and caches it under the data dir.
func (s *Server) ensureKepub(bookID int64, src string, fileHash string) (string, error) {
	if kepub.AlreadyKepub(src) {
		return src, nil
	}
	if !kepub.IsEPUB(src) {
		return "", fmt.Errorf("KEPUB 转换只支持 EPUB 文件")
	}
	dst := s.kepubCachePath(bookID, fileHash, src)
	if st, err := os.Stat(dst); err == nil {
		if in, err2 := os.Stat(src); err2 == nil && !st.ModTime().Before(in.ModTime()) && st.Size() > 0 {
			return dst, nil
		}
	}
	if err := kepub.Convert(src, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func (s *Server) downloadKepub(w http.ResponseWriter, r *http.Request) {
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
	if !u.Permissions.Admin && !u.Permissions.CanDownload {
		writeErr(w, 403, "Forbidden")
		return
	}
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	hash := ""
	// FileHash may not be on the DTO; cache key still includes book id.
	out, err := s.ensureKepub(id, f.FilePath, hash)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	name := strings.TrimSuffix(filepath.Base(f.FileName), filepath.Ext(f.FileName)) + ".kepub.epub"
	w.Header().Set("Content-Type", "application/epub+zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, out)
}

func (s *Server) convertKepub(w http.ResponseWriter, r *http.Request) {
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
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	out, err := s.ensureKepub(id, f.FilePath, "")
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	st, _ := os.Stat(out)
	size := int64(0)
	if st != nil {
		size = st.Size()
	}
	writeJSON(w, 200, map[string]any{
		"bookId":   id,
		"path":     out,
		"size":     size,
		"download": fmt.Sprintf("/api/v1/books/%d/kepub", id),
	})
}

// koboDownload mirrors upstream BookDownloadService: EPUB sources are served
// as KEPUB only when convertToKepub is enabled and the file is within the
// conversion size limit; other formats are rejected with 400 for Kobo devices.
func (s *Server) koboDownload(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	ks := s.getKoboSettings(r)
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(f.FilePath), "."))
	isEpub := ext == "EPUB" || kepub.IsEPUB(f.FilePath)
	isCbx := ext == "CBZ" || ext == "CBR" || ext == "CB7"
	if isEpub {
		b, berr := s.Store.GetBook(r.Context(), id, 0)
		fixedLayout := berr == nil && b != nil && b.Metadata != nil && b.Metadata.IsFixedLayout != nil && *b.Metadata.IsFixedLayout
		if !fixedLayout && ks.ConvertToKepub && withinLimit(f.FileSizeKb, int64(ks.ConversionLimitInMb)) && !kepub.AlreadyKepub(f.FilePath) {
			out, cerr := s.ensureKepub(id, f.FilePath, "")
			if cerr == nil {
				name := strings.TrimSuffix(filepath.Base(f.FileName), filepath.Ext(f.FileName)) + ".kepub.epub"
				w.Header().Set("Content-Type", "application/epub+zip")
				w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
				http.ServeFile(w, r, out)
				return
			}
			// Fall back to the original EPUB rather than failing the device sync.
		}
		http.ServeFile(w, r, f.FilePath)
		return
	}
	if isCbx && ks.ConvertCbxToEpub && withinLimit(f.FileSizeKb, int64(ks.ConversionLimitInMbForCbx)) {
		writeErr(w, 400, "CBX to EPUB conversion is not available for this book")
		return
	}
	writeErr(w, 400, "Book format is not supported for Kobo download")
}

func withinLimit(sizeKb *int64, limitMb int64) bool {
	if sizeKb == nil {
		return true
	}
	return *sizeKb <= limitMb*1024
}

func (s *Server) epubNav(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	items, err := epubread.Contents(f.FilePath)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) epubPart(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	inner := r.URL.Query().Get("path")
	if inner == "" {
		inner = pathParam(r, "path")
	}
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	rc, ctype, err := epubread.OpenFile(f.FilePath, inner)
	if err != nil {
		if epubread.IsNotFound(err) {
			http.NotFound(w, r)
			return
		}
		writeErr(w, 400, err.Error())
		return
	}
	defer rc.Close()
	if ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'none'; object-src 'none'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if strings.Contains(ctype, "html") || strings.Contains(ctype, "xml") || strings.Contains(ctype, "css") {
		body, err := io.ReadAll(rc)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		tok := bearerToken(r)
		prefix := fmt.Sprintf("/api/v1/epub/%d/file", id)
		if strings.Contains(ctype, "css") {
			body = []byte(epubread.RewriteCSS(string(body), inner, prefix, tok))
		} else {
			body = []byte(epubread.RewriteHTML(string(body), inner, prefix, tok))
		}
		_, _ = w.Write(body)
		return
	}
	_, _ = io.Copy(w, rc)
}

func (s *Server) cbxCount(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	f, err := s.resolveBookFile(r.Context(), id, r.URL.Query().Get("bookType"), 0)
	if err != nil {
		storeErr(w, err)
		return
	}
	n, err := comic.Count(f.FilePath)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	out := make([]int, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, i)
	}
	writeJSON(w, 200, out)
}

var _ = model.Book{}
