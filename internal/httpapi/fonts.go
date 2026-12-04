package httpapi

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

var fontFormats = map[string]string{
	".ttf":   "TTF",
	".otf":   "OTF",
	".woff":  "WOFF",
	".woff2": "WOFF2",
}

var fontMIME = map[string]string{
	"TTF":   "font/ttf",
	"OTF":   "font/otf",
	"WOFF":  "font/woff",
	"WOFF2": "font/woff2",
}

func (s *Server) listCustomFonts(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	fonts, err := s.Store.ListCustomFonts(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if fonts == nil {
		fonts = []model.CustomFont{}
	}
	writeJSON(w, 200, fonts)
}

func (s *Server) uploadCustomFont(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageFonts {
		writeErr(w, 403, "Forbidden")
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, 400, "Invalid multipart form")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "file is required")
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	format, ok := fontFormats[ext]
	if !ok {
		writeErr(w, 400, "Unsupported font format. Use .ttf, .otf, .woff, or .woff2")
		return
	}
	name := strings.TrimSpace(r.FormValue("fontName"))
	if name == "" {
		name = strings.TrimSuffix(hdr.Filename, filepath.Ext(hdr.Filename))
	}
	if name == "" {
		writeErr(w, 400, "fontName is required")
		return
	}
	dir := filepath.Join(s.Cfg.DataDir, "custom-fonts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, 32<<20))
	if err != nil {
		writeErr(w, 400, "Unable to read font file")
		return
	}
	tmp, err := os.CreateTemp(dir, "upload-*"+ext)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmp.Name())
		writeErr(w, 500, err.Error())
		return
	}
	tmp.Close()

	font, err := s.Store.CreateCustomFont(r.Context(), u.ID, model.CustomFont{
		FontName:         name,
		OriginalFileName: hdr.Filename,
		Format:           format,
		FileSize:         int64(len(data)),
	}, tmp.Name())
	if err != nil {
		_ = os.Remove(tmp.Name())
		storeErr(w, err)
		return
	}
	final := filepath.Join(dir, formatFileName(font.ID, ext))
	if err := os.Rename(tmp.Name(), final); err == nil {
		// Best-effort path update: keep the temp path if the update fails.
		_ = s.replaceFontPath(font.ID, u.ID, final)
	}
	writeJSON(w, 200, font)
}

func (s *Server) replaceFontPath(id, userID int64, path string) error {
	_, err := s.Store.DB.Exec(`UPDATE custom_font SET file_path=? WHERE id=? AND user_id=?`, path, id, userID)
	return err
}

func formatFileName(id int64, ext string) string {
	return strings.TrimPrefix(ext, ".") + "-" + strconv.FormatInt(id, 10) + ext
}

func (s *Server) deleteCustomFont(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageFonts {
		writeErr(w, 403, "Forbidden")
		return
	}
	id, err := pathInt64(r, "fontId")
	if err != nil {
		writeErr(w, 400, "invalid fontId")
		return
	}
	path, err := s.Store.DeleteCustomFont(r.Context(), u.ID, id)
	if err != nil {
		storeErr(w, err)
		return
	}
	store.RemoveFontFile(path)
	w.WriteHeader(http.StatusOK)
}

func (s *Server) serveCustomFont(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "fontId")
	if err != nil {
		writeErr(w, 400, "invalid fontId")
		return
	}
	font, path, err := s.Store.GetCustomFont(r.Context(), u.ID, id)
	if err != nil {
		storeErr(w, err)
		return
	}
	mime := fontMIME[font.Format]
	if mime == "" {
		mime = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", "inline")
	http.ServeFile(w, r, path)
}
