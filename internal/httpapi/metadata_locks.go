package httpapi

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

func (s *Server) toggleAllMetadataLocks(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	var body struct {
		BookIDs []int64 `json:"bookIds"`
		Lock    string  `json:"lock"`
	}
	if err := readJSON(r, &body); err != nil || len(body.BookIDs) == 0 {
		writeErr(w, 400, "bookIds is required")
		return
	}
	locked := strings.EqualFold(body.Lock, "LOCK")
	if err := s.Store.SetAllMetadataLocks(r.Context(), body.BookIDs, locked); err != nil {
		storeErr(w, err)
		return
	}
	out := make([]model.BookMetadata, 0, len(body.BookIDs))
	for _, id := range body.BookIDs {
		book, err := s.Store.GetBook(r.Context(), id, 0)
		if err != nil || book == nil || book.Metadata == nil {
			continue
		}
		out = append(out, *book.Metadata)
	}
	writeJSON(w, 200, out)
}

func (s *Server) toggleFieldLocks(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	var body struct {
		BookIDs      []int64           `json:"bookIds"`
		FieldActions map[string]string `json:"fieldActions"`
	}
	if err := readJSON(r, &body); err != nil || len(body.BookIDs) == 0 {
		writeErr(w, 400, "bookIds is required")
		return
	}
	if err := s.Store.SetMetadataFieldLocks(r.Context(), body.BookIDs, body.FieldActions); err != nil {
		storeErr(w, err)
		return
	}
	// Original returns 200 with empty body.
	w.WriteHeader(http.StatusOK)
}

func (s *Server) recalculateMatchScores(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin {
		writeErr(w, 403, "Forbidden")
		return
	}
	// Match-score engine is not ported; acknowledge without inventing scores.
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listMetadataProviders(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	settings, _ := s.loadAppSettings(r.Context())
	mps := asMap(settings["metadataProviderSettings"])
	enabled := func(key string, def bool) bool {
		if mps == nil {
			return def
		}
		if pm := asMap(mps[key]); pm != nil {
			if v, ok := pm["enabled"].(bool); ok {
				return v
			}
		}
		return def
	}
	writeJSON(w, 200, []map[string]any{
		{"name": "Google", "enabled": enabled("google", true)},
		{"name": "OpenLibrary", "enabled": enabled("openLibrary", false)},
		{"name": "GoodReads", "enabled": enabled("goodReads", true)},
		{"name": "Douban", "enabled": enabled("douban", false)},
		{"name": "Kobo", "enabled": enabled("kobo", s.Cfg.KoboFetcherURL != "")},
	})
}

func (s *Server) uploadAudiobookCover(w http.ResponseWriter, r *http.Request) {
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
	data, err := io.ReadAll(file)
	if err != nil {
		writeErr(w, 400, "failed to read file")
		return
	}
	if err := os.MkdirAll(s.Layout.ImagesDir(id), 0o755); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	path := s.Layout.AudiobookCoverPath(id)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// Also refresh main cover when missing so UI has something to show.
	if !s.Layout.HasCover(id) {
		if hash, err := s.Layout.SaveCover(id, bytes.NewReader(data)); err == nil {
			_ = s.Store.SetCoverHash(r.Context(), id, hash)
			s.broadcastCoverUpdate(id, hash)
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) uploadBookdrop(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanUpload {
		writeErr(w, 403, "Forbidden")
		return
	}
	if err := r.ParseMultipartForm(1024 << 20); err != nil {
		writeErr(w, 400, "multipart required")
		return
	}
	dest := s.Layout.BookdropDir
	if dest == "" {
		writeErr(w, 500, "bookdrop directory not configured")
		return
	}
	if s.Watcher != nil {
		s.Watcher.PauseBookdrop()
		defer s.Watcher.ResumeBookdrop()
	}
	_ = os.MkdirAll(dest, 0o755)
	var ids []int64
	for _, fhs := range r.MultipartForm.File {
		for _, fh := range fhs {
			src, err := fh.Open()
			if err != nil {
				continue
			}
			outPath := filepath.Join(dest, filepath.Base(fh.Filename))
			out, err := os.Create(outPath)
			if err != nil {
				src.Close()
				continue
			}
			_, _ = io.Copy(out, src)
			out.Close()
			src.Close()
			s.intakeBookdropFile(r.Context(), outPath)
			abs, _ := filepath.Abs(outPath)
			if id, ok, _ := s.Store.FindBookdropIDByPath(r.Context(), abs); ok {
				ids = append(ids, id)
			}
		}
	}
	s.broadcastBookdrop()
	writeJSON(w, 200, map[string]any{"uploaded": ids})
}
