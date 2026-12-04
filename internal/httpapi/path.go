package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxListedFolders = 5000

// listFolders returns absolute subdirectory paths under ?path= for the
// Angular directory picker used when creating a library.
func (s *Server) listFolders(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	raw := r.URL.Query().Get("path")
	if strings.TrimSpace(raw) == "" {
		raw = "/"
	}
	dir := filepath.Clean(raw)
	if !filepath.IsAbs(dir) {
		writeErr(w, http.StatusBadRequest, "Path must be absolute")
		return
	}
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "Path not found")
			return
		}
		writeErr(w, http.StatusBadRequest, "Unable to read path")
		return
	}
	if !info.IsDir() {
		writeErr(w, http.StatusBadRequest, "Path is not a directory")
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeErr(w, http.StatusForbidden, "Unable to read path")
		return
	}
	folders := make([]string, 0, len(entries))
	for _, entry := range entries {
		if len(folders) >= maxListedFolders {
			break
		}
		if !entry.IsDir() {
			continue
		}
		folders = append(folders, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(folders)
	writeJSON(w, http.StatusOK, folders)
}
