package httpapi

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/auth"
	"github.com/x6ufeng/grimmory-go/internal/comic"
	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/scan"
	"github.com/x6ufeng/grimmory-go/internal/storage"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func (s *Server) listShelves(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListShelves(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) getShelf(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "shelfId")
	sh, err := s.Store.GetShelf(r.Context(), id, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, sh)
}

func (s *Server) createShelf(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Name     string `json:"name"`
		Icon     string `json:"icon"`
		IconType string `json:"iconType"`
	}
	if err := readJSON(r, &body); err != nil || body.Name == "" {
		writeErr(w, 400, "name is required")
		return
	}
	sh, err := s.Store.CreateShelf(r.Context(), u.ID, body.Name, body.Icon, body.IconType)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, sh)
}

func (s *Server) updateShelf(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "shelfId")
	var body struct {
		Name     string `json:"name"`
		Icon     string `json:"icon"`
		IconType string `json:"iconType"`
	}
	_ = readJSON(r, &body)
	sh, err := s.Store.UpdateShelf(r.Context(), id, u.ID, body.Name, body.Icon, body.IconType)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, sh)
}

func (s *Server) deleteShelf(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "shelfId")
	if err := s.Store.DeleteShelf(r.Context(), id, u.ID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) shelfBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "shelfId")
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	var out []model.Book
	for _, b := range books {
		for _, sh := range b.Shelves {
			if sh.ID == id {
				out = append(out, b)
				break
			}
		}
	}
	if out == nil {
		out = []model.Book{}
	}
	writeJSON(w, 200, out)
}

func (s *Server) listMagicShelves(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListMagicShelves(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) getMagicShelf(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	m, err := s.Store.GetMagicShelf(r.Context(), id, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, m)
}

func (s *Server) saveMagicShelf(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		ID         *int64           `json:"id"`
		Name       string           `json:"name"`
		Icon       string           `json:"icon"`
		IconType   string           `json:"iconType"`
		FilterJson model.FilterJSON `json:"filterJson"`
	}
	if err := readJSON(r, &body); err != nil || body.Name == "" {
		writeErr(w, 400, "name is required")
		return
	}
	m, err := s.Store.SaveMagicShelf(r.Context(), u.ID, body.ID, body.Name, body.Icon, body.IconType, body.FilterJson)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, m)
}

func (s *Server) deleteMagicShelf(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if err := s.Store.DeleteMagicShelf(r.Context(), id, u.ID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listAuthors(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListAuthors(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) listSeries(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListSeries(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) listTags(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListTags(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) listCategories(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListCategories(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.Store.ListAppSettings(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, s.enrichAppSettings(r.Context(), settings))
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageGlobalPreferences {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body map[string]any
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if err := s.Store.PutAppSettings(r.Context(), body); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listBookdrop(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	_, _ = scan.Bookdrop(r.Context(), s.Store, s.Layout)
	items, err := s.Store.ListBookdrop(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) bookdropNotify(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	items, err := s.Store.ListBookdrop(r.Context(), "PENDING_REVIEW")
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"count": len(items)})
}

func (s *Server) finalizeBookdrop(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	var body struct {
		LibraryID int64   `json:"libraryId"`
		FileIDs   []int64 `json:"fileIds"`
	}
	if err := readJSON(r, &body); err != nil || body.LibraryID == 0 {
		writeErr(w, 400, "libraryId is required")
		return
	}
	lib, err := s.Store.GetLibrary(r.Context(), body.LibraryID)
	if err != nil {
		storeErr(w, err)
		return
	}
	var pathID *int64
	if len(lib.Paths) > 0 {
		pathID = &lib.Paths[0].ID
	}
	imported := 0
	ids := body.FileIDs
	if len(ids) == 0 {
		pending, _ := s.Store.ListBookdrop(r.Context(), "PENDING_REVIEW")
		for _, f := range pending {
			ids = append(ids, f.ID)
		}
	}
	for _, id := range ids {
		f, err := s.Store.GetBookdrop(r.Context(), id)
		if err != nil {
			continue
		}
		if _, err := scan.ImportOne(r.Context(), s.Store, s.Layout, body.LibraryID, pathID, f.FilePath); err != nil {
			continue
		}
		_ = s.Store.SetBookdropStatus(r.Context(), id, "IMPORTED")
		imported++
	}
	writeJSON(w, 200, map[string]any{"imported": imported})
}

func (s *Server) deleteBookdropFile(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if err := s.Store.DeleteBookdrop(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) bookdropCover(w http.ResponseWriter, r *http.Request) {
	id, _ := pathInt64(r, "bookdropId")
	f, err := s.Store.GetBookdrop(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	info, err := metadataparse(f.FilePath)
	if err != nil || len(info) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(info)
}

func (s *Server) requireBookdrop(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	u, ok := requireUser(w, r)
	if !ok {
		return u, false
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessBookdrop {
		writeErr(w, 403, "Forbidden")
		return u, false
	}
	return u, true
}

func (s *Server) listAnnotations(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID := queryInt64(r, "bookId")
	if bookID == nil {
		writeJSON(w, 200, []model.Annotation{})
		return
	}
	items, err := s.Store.ListAnnotations(r.Context(), u.ID, *bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) createAnnotation(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var a model.Annotation
	if err := readJSON(r, &a); err != nil || a.BookID == 0 {
		writeErr(w, 400, "bookId is required")
		return
	}
	id, err := s.Store.CreateAnnotation(r.Context(), u.ID, a)
	if err != nil {
		storeErr(w, err)
		return
	}
	a.ID = id
	writeJSON(w, 200, a)
}

func (s *Server) updateAnnotation(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	var a model.Annotation
	_ = readJSON(r, &a)
	if err := s.Store.UpdateAnnotation(r.Context(), u.ID, id, a); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteAnnotation(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if err := s.Store.DeleteAnnotation(r.Context(), u.ID, id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ListTasks(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessTaskManager {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body struct {
		Type      string `json:"type"`
		LibraryID int64  `json:"libraryId"`
	}
	_ = readJSON(r, &body)
	switch strings.ToUpper(body.Type) {
	case "LIBRARY_SCAN", "SCAN", "REFRESH_LIBRARY":
		if body.LibraryID != 0 {
			go s.scanLibrary(body.LibraryID)
		} else {
			libs, _ := s.Store.ListLibraries(r.Context())
			for _, lib := range libs {
				go s.scanLibrary(lib.ID)
			}
		}
	case "BOOKDROP_SCAN":
		go func() { _, _ = scan.Bookdrop(background(), s.Store, s.Layout) }()
	}
	writeJSON(w, 202, map[string]any{"status": "accepted"})
}

func (s *Server) uploadFiles(w http.ResponseWriter, r *http.Request) {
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
	libraryID, _ := strconv.ParseInt(r.FormValue("libraryId"), 10, 64)
	if libraryID == 0 {
		writeErr(w, 400, "libraryId is required")
		return
	}
	lib, err := s.Store.GetLibrary(r.Context(), libraryID)
	if err != nil {
		storeErr(w, err)
		return
	}
	dest := s.Layout.BookdropDir
	if len(lib.Paths) > 0 {
		dest = lib.Paths[0].Path
	}
	_ = os.MkdirAll(dest, 0o755)
	var imported []int64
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
			var pathID *int64
			if len(lib.Paths) > 0 {
				pathID = &lib.Paths[0].ID
			}
			if id, err := scan.ImportOne(r.Context(), s.Store, s.Layout, libraryID, pathID, outPath); err == nil {
				imported = append(imported, id)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"imported": imported})
}

func (s *Server) cbxPage(w http.ResponseWriter, r *http.Request) {
	id, _ := pathInt64(r, "bookId")
	page, _ := pathInt64(r, "pageNumber")
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	rc, ctype, err := comic.Page(f.FilePath, int(page))
	if err != nil {
		if os.IsNotExist(err) {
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
	_, _ = io.Copy(w, rc)
}

func (s *Server) koboSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	st, err := s.Store.GetOrCreateKoboToken(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) opdsAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "search.opds") {
			next.ServeHTTP(w, r)
			return
		}
		if tok := bearerToken(r); tok != "" {
			s.jwtAuth(next).ServeHTTP(w, r)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="Grimmory OPDS"`)
			writeErr(w, 401, "Unauthorized")
			return
		}
		u, err := s.Store.GetUserByUsername(r.Context(), user)
		if err != nil || !auth.CheckPassword(u.PasswordHash, pass) {
			w.Header().Set("WWW-Authenticate", `Basic realm="Grimmory OPDS"`)
			writeErr(w, 401, "Unauthorized")
			return
		}
		if !u.Permissions.Admin && !u.Permissions.CanAccessOpds {
			writeErr(w, 403, "Forbidden")
			return
		}
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), AuthUser{ID: u.ID, Username: u.Username, Permissions: u.Permissions, Row: u})))
	})
}

func (s *Server) opdsRoot(w http.ResponseWriter, r *http.Request) {
	s.writeAtom(w, "Grimmory", []atomEntry{
		{Title: "All books", ID: "urn:grimmory:catalog", Link: "/api/v1/opds/catalog"},
	})
}

func (s *Server) opdsSearchDesc(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/opensearchdescription+xml")
	_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/"><ShortName>Grimmory</ShortName><Url type="application/atom+xml" template="%s/api/v1/opds/catalog?q={searchTerms}"/></OpenSearchDescription>`, publicBase(r))
}

func (s *Server) opdsCatalog(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	q := r.URL.Query().Get("q")
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, q, 0, 100, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	entries := make([]atomEntry, 0, len(books))
	base := publicBase(r)
	for _, b := range books {
		entries = append(entries, atomEntry{
			Title: b.Title,
			ID:    fmt.Sprintf("urn:grimmory:book:%d", b.ID),
			Link:  fmt.Sprintf("%s/api/v1/opds/books/%d/download", base, b.ID),
		})
	}
	s.writeAtom(w, "Grimmory catalog", entries)
}

type atomEntry struct{ Title, ID, Link string }

func (s *Server) writeAtom(w http.ResponseWriter, title string, entries []atomEntry) {
	type link struct {
		XMLName xml.Name `xml:"link"`
		Href    string   `xml:"href,attr"`
		Rel     string   `xml:"rel,attr,omitempty"`
		Type    string   `xml:"type,attr,omitempty"`
	}
	type entry struct {
		Title string `xml:"title"`
		ID    string `xml:"id"`
		Link  link   `xml:"link"`
	}
	type feed struct {
		XMLName xml.Name `xml:"feed"`
		Xmlns   string   `xml:"xmlns,attr"`
		Title   string   `xml:"title"`
		ID      string   `xml:"id"`
		Updated string   `xml:"updated"`
		Entries []entry  `xml:"entry"`
	}
	f := feed{Xmlns: "http://www.w3.org/2005/Atom", Title: title, ID: "urn:grimmory:root", Updated: time.Now().UTC().Format(time.RFC3339)}
	for _, e := range entries {
		f.Entries = append(f.Entries, entry{Title: e.Title, ID: e.ID, Link: link{Href: e.Link, Rel: "http://opds-spec.org/acquisition", Type: "application/octet-stream"}})
	}
	w.Header().Set("Content-Type", "application/atom+xml;charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(f)
}

func publicBase(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) koboAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := pathParam(r, "token")
		userID, err := s.Store.UserByKoboToken(r.Context(), token)
		if err != nil {
			writeErr(w, 401, "Invalid Kobo token")
			return
		}
		u, err := s.Store.GetUserByID(r.Context(), userID)
		if err != nil {
			writeErr(w, 401, "Unauthorized")
			return
		}
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), AuthUser{ID: u.ID, Username: u.Username, Permissions: u.Permissions, Row: u})))
	})
}

func (s *Server) koboInit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"Resources": map[string]any{
			"image_host": publicBase(r),
		},
	})
}

func (s *Server) koboSync(w http.ResponseWriter, r *http.Request) {
	s.koboLibrarySync(w, r)
}

func (s *Server) koboMetadata(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, _ := pathInt64(r, "bookId")
	b, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, b)
}

func (s *Server) koboGetState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{})
}

func (s *Server) koboPutState(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, _ := pathInt64(r, "bookId")
	var body any
	_ = readJSON(r, &body)
	if err := s.Store.SaveKoboState(r.Context(), u.ID, id, body); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) koboDeviceAuth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"AccessToken": "local", "TokenType": "Bearer"})
}

func (s *Server) koboProfile(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	writeJSON(w, 200, map[string]any{"Name": u.Username})
}

var (
	_ = storage.Layout{}
	_ = store.ErrNotFound
)

func metadataparse(path string) ([]byte, error) {
	info, err := metadata.ParseFile(path)
	if err != nil {
		return nil, err
	}
	return info.Cover, nil
}
