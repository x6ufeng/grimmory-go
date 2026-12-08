package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/auth"
	"github.com/x6ufeng/grimmory-go/internal/comic"
	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/rules"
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
	for i := range items {
		if n, err := s.Store.ShelfBookCount(r.Context(), items[i].ID); err == nil {
			items[i].BookCount = &n
		}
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
	if _, err := s.Store.GetShelf(r.Context(), id, u.ID); err != nil {
		storeErr(w, err)
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	books = s.filterBooksByLibrary(r.Context(), u, books)
	books, _ = s.filterBooksForUser(r.Context(), u.ID, books)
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
		IsPublic   *bool            `json:"isPublic"`
	}
	if err := readJSON(r, &body); err != nil || body.Name == "" {
		writeErr(w, 400, "name is required")
		return
	}
	m, err := s.Store.SaveMagicShelf(r.Context(), u.ID, body.ID, body.Name, body.Icon, body.IconType, body.FilterJson, body.IsPublic)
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
	if err := readJSON(r, &a); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if err := s.Store.UpdateAnnotation(r.Context(), u.ID, id, a); err != nil {
		storeErr(w, err)
		return
	}
	updated, err := s.Store.GetAnnotation(r.Context(), u.ID, id)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, updated)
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
	if !s.userCanAccessLibrary(r.Context(), u, libraryID) {
		writeErr(w, 403, "Forbidden")
		return
	}
	lib, err := s.Store.GetLibrary(r.Context(), libraryID)
	if err != nil {
		storeErr(w, err)
		return
	}
	dest := s.Layout.BookdropDir
	var pathID *int64
	if rawPathID := strings.TrimSpace(r.FormValue("pathId")); rawPathID != "" {
		pid, perr := strconv.ParseInt(rawPathID, 10, 64)
		if perr != nil || pid <= 0 {
			writeErr(w, 400, "invalid pathId")
			return
		}
		found := false
		for _, lp := range lib.Paths {
			if lp.ID == pid {
				dest = lp.Path
				idCopy := lp.ID
				pathID = &idCopy
				found = true
				break
			}
		}
		if !found {
			writeErr(w, 400, "pathId does not belong to library")
			return
		}
	} else if len(lib.Paths) > 0 {
		dest = lib.Paths[0].Path
		idCopy := lib.Paths[0].ID
		pathID = &idCopy
	}
	_ = os.MkdirAll(dest, 0o755)
	var imported []int64
	for _, fhs := range r.MultipartForm.File {
		for _, fh := range fhs {
			base := filepath.Base(fh.Filename)
			if base == "" || base == "." || base == ".." {
				writeErr(w, 400, "invalid filename")
				return
			}
			ext := strings.ToLower(filepath.Ext(base))
			isFBZ := strings.HasSuffix(strings.ToLower(base), ".fb2.zip") || ext == ".fbz"
			if !storage.IsBookExtension(ext) && !isFBZ {
				writeErr(w, 400, "unsupported file extension: "+ext)
				return
			}
			src, err := fh.Open()
			if err != nil {
				continue
			}
			outPath := filepath.Join(dest, base)
			s.suppressWatchPath(outPath)
			out, err := os.Create(outPath)
			if err != nil {
				src.Close()
				continue
			}
			_, _ = io.Copy(out, src)
			out.Close()
			src.Close()
			if id, err := scan.ImportOne(r.Context(), s.Store, s.Layout, libraryID, pathID, outPath); err == nil {
				imported = append(imported, id)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"imported": imported})
}

func (s *Server) cbxPage(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	page, _ := pathInt64(r, "pageNumber")
	f, err := s.resolveBookFile(r.Context(), id, r.URL.Query().Get("bookType"), 0)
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
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = io.Copy(w, rc)
}

func (s *Server) requireKoboSync(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	u, ok := requireUser(w, r)
	if !ok {
		return u, false
	}
	if !u.Permissions.Admin && !u.Permissions.CanSyncKobo {
		writeErr(w, 403, "Forbidden")
		return u, false
	}
	return u, true
}

func (s *Server) koboSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireKoboSync(w, r)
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

func (s *Server) koboSettingsToken(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireKoboSync(w, r)
	if !ok {
		return
	}
	st, err := s.Store.RegenerateKoboToken(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) updateKoboSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireKoboSync(w, r)
	if !ok {
		return
	}
	var body model.KoboSyncSettings
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	st, err := s.Store.UpdateKoboSettings(r.Context(), u.ID, body)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) opdsAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.appSettingBool(r.Context(), "opdsServerEnabled", false) {
			writeErr(w, 404, "OPDS is disabled")
			return
		}
		if strings.HasSuffix(r.URL.Path, "search.opds") {
			next.ServeHTTP(w, r)
			return
		}
		if tok := bearerToken(r); tok != "" {
			s.jwtAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				u, ok := currentUser(r)
				if !ok || (!u.Permissions.Admin && !u.Permissions.CanAccessOpds) {
					writeErr(w, 403, "Forbidden")
					return
				}
				next.ServeHTTP(w, r)
			})).ServeHTTP(w, r)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="Grimmory OPDS"`)
			writeErr(w, 401, "Unauthorized")
			return
		}
		// Upstream authenticates OPDS Basic against the dedicated OPDS v2
		// user table; fall back to a main account with OPDS access.
		if uid, ok := s.Store.OpdsUserIDByCredentials(r.Context(), user, pass); ok {
			if u, err := s.Store.GetUserByID(r.Context(), uid); err == nil {
				if !u.Permissions.Admin && !u.Permissions.CanAccessOpds {
					writeErr(w, 403, "Forbidden")
					return
				}
				ctx := withUser(r.Context(), AuthUser{ID: u.ID, Username: u.Username, Permissions: u.Permissions, Row: u})
				if so, ok := s.Store.OpdsUserSortOrder(r.Context(), user); ok {
					ctx = context.WithValue(ctx, opdsSortKey{}, so)
				}
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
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
		if !u.Permissions.Admin && !u.Permissions.CanSyncKobo {
			writeErr(w, 403, "Forbidden")
			return
		}
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), AuthUser{ID: u.ID, Username: u.Username, Permissions: u.Permissions, Row: u})))
	})
}

type opdsSortKey struct{}

// opdsSortOrder returns the OPDS user's preferred sort order, if any.
func opdsSortOrder(r *http.Request) string {
	v, _ := r.Context().Value(opdsSortKey{}).(string)
	return v
}

// opdsOrderBy maps an OpdsSortOrder enum value to a SQL ORDER BY clause.
func opdsOrderBy(sort string) string {
	switch strings.ToUpper(sort) {
	case "TITLE_ASC":
		return "m.title ASC"
	case "TITLE_DESC":
		return "m.title DESC"
	case "AUTHOR_ASC", "AUTHOR_DESC":
		return "b.id ASC"
	case "SERIES_ASC":
		return "m.series_name ASC"
	case "SERIES_DESC":
		return "m.series_name DESC"
	default: // RECENT
		return "b.added_on DESC"
	}
}

func (s *Server) opdsRoot(w http.ResponseWriter, r *http.Request) {
	size := opdsDefaultPageSize
	s.writeAtomNav(w, "Grimmory Catalog", "urn:grimmory:root", []atomEntry{
		{Title: "All books", ID: "urn:grimmory:catalog", Link: fmt.Sprintf("/api/v1/opds/catalog?page=1&size=%d", size), Rel: "subsection", Type: "application/atom+xml;profile=opds-catalog;kind=acquisition"},
		{Title: "Recently Added", ID: "urn:grimmory:recent", Link: fmt.Sprintf("/api/v1/opds/recent?page=1&size=%d", size), Rel: "subsection", Type: "application/atom+xml;profile=opds-catalog;kind=acquisition"},
		{Title: "Libraries", ID: "urn:grimmory:libraries", Link: "/api/v1/opds/libraries", Rel: "subsection", Type: "application/atom+xml;profile=opds-catalog;kind=navigation"},
		{Title: "Shelves", ID: "urn:grimmory:shelves", Link: "/api/v1/opds/shelves", Rel: "subsection", Type: "application/atom+xml;profile=opds-catalog;kind=navigation"},
		{Title: "Magic Shelves", ID: "urn:grimmory:magic-shelves", Link: "/api/v1/opds/magic-shelves", Rel: "subsection", Type: "application/atom+xml;profile=opds-catalog;kind=navigation"},
		{Title: "Authors", ID: "urn:grimmory:authors", Link: fmt.Sprintf("/api/v1/opds/authors?page=1&size=%d", size), Rel: "subsection", Type: "application/atom+xml;profile=opds-catalog;kind=navigation"},
		{Title: "Series", ID: "urn:grimmory:series", Link: fmt.Sprintf("/api/v1/opds/series?page=1&size=%d", size), Rel: "subsection", Type: "application/atom+xml;profile=opds-catalog;kind=navigation"},
		{Title: "Surprise Me", ID: "urn:grimmory:surprise", Link: "/api/v1/opds/surprise", Rel: "subsection", Type: "application/atom+xml;profile=opds-catalog;kind=acquisition"},
	})
}

func (s *Server) opdsSearchDesc(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/opensearchdescription+xml")
	_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/"><ShortName>Grimmory</ShortName><Url type="application/atom+xml" template="%s/api/v1/opds/catalog?q={searchTerms}"/></OpenSearchDescription>`, publicBase(r))
}

func (s *Server) opdsCatalog(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	page, size := opdsPageParams(r)
	q := r.URL.Query().Get("q")
	var libID *int64
	if v := r.URL.Query().Get("libraryId"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			libID = &n
		}
	}
	author := strings.TrimSpace(r.URL.Query().Get("author"))
	series := strings.TrimSpace(r.URL.Query().Get("series"))
	shelfIDs := parseOpdsShelfIDs(r)
	var magicID int64
	if p := queryInt64(r, "magicShelfId"); p != nil {
		magicID = *p
	}

	restrictions, _ := s.Store.ListContentRestrictions(r.Context(), u.ID)
	needsMemoryFilter := author != "" || series != "" || magicID > 0 || len(shelfIDs) > 0 || len(restrictions) > 0
	var books []model.Book
	var total int
	var err error
	if needsMemoryFilter {
		books, _, err = s.Store.ListBooks(r.Context(), u.ID, libID, q, 0, 0, "title")
		if err != nil {
			storeErr(w, err)
			return
		}
		if magicID > 0 {
			if ms, merr := s.Store.GetMagicShelf(r.Context(), magicID, u.ID); merr == nil && ms != nil {
				books = rules.Filter(books, string(ms.FilterJson))
			} else {
				books = nil
			}
		}
		if author != "" || series != "" || len(shelfIDs) > 0 {
			filtered := books[:0]
			for _, b := range books {
				if len(shelfIDs) > 0 && !bookOnAnyShelf(b, shelfIDs) {
					continue
				}
				md := b.Metadata
				if author != "" {
					if md == nil {
						continue
					}
					ok := false
					for _, a := range md.Authors {
						if strings.EqualFold(a, author) || strings.Contains(strings.ToLower(a), strings.ToLower(author)) {
							ok = true
							break
						}
					}
					if !ok {
						continue
					}
				}
				if series != "" {
					if md == nil || !strings.EqualFold(md.SeriesName, series) {
						continue
					}
				}
				filtered = append(filtered, b)
			}
			books = filtered
		}
		books, err = s.filterBooksForUser(r.Context(), u.ID, books)
		if err != nil {
			storeErr(w, err)
			return
		}
		var totalPages int
		books, total, totalPages = paginateSlice(books, page, size)
		_ = totalPages
	} else {
		sort := "title"
		if so := opdsSortOrder(r); so != "" {
			sort = opdsOrderBy(so)
		}
		books, total, err = s.Store.ListBooks(r.Context(), u.ID, libID, q, page-1, size, sort)
		if err != nil {
			storeErr(w, err)
			return
		}
	}
	totalPages := 0
	if size > 0 {
		totalPages = (total + size - 1) / size
	}
	title := "Grimmory Catalog"
	feedID := "urn:grimmory:catalog"
	if magicID > 0 {
		feedID = fmt.Sprintf("urn:grimmory:magic-shelf:%d", magicID)
		title = "Magic Shelf"
	} else if len(shelfIDs) == 1 {
		feedID = fmt.Sprintf("urn:grimmory:shelf:%d", shelfIDs[0])
		title = "Shelf"
	} else if libID != nil {
		feedID = fmt.Sprintf("urn:grimmory:library:%d", *libID)
		title = "Library"
	} else if author != "" {
		feedID = "urn:grimmory:author:" + author
		title = "Books by " + author
	} else if series != "" {
		feedID = "urn:grimmory:series:" + series
		title = series + " series"
	}
	base := publicBase(r)
	entries := make([]atomEntry, 0, len(books))
	for _, b := range books {
		entries = append(entries, bookToAtomEntry(base, b))
	}
	s.writeAtomFeed(w, title, feedID, entries, false, &opdsFeedOpts{
		Kind: "acquisition", SelfPath: opdsSelfURL(r, page, size),
		Page: page, Size: size, Total: total, TotalPages: totalPages, Request: r,
	})
}

func parseOpdsShelfIDs(r *http.Request) []int64 {
	seen := map[int64]bool{}
	var out []int64
	add := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			n, err := strconv.ParseInt(part, 10, 64)
			if err != nil || n <= 0 || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	add(r.URL.Query().Get("shelfId"))
	add(r.URL.Query().Get("shelfIds"))
	return out
}

func bookOnAnyShelf(b model.Book, shelfIDs []int64) bool {
	want := map[int64]bool{}
	for _, id := range shelfIDs {
		want[id] = true
	}
	for _, sh := range b.Shelves {
		if want[sh.ID] {
			return true
		}
	}
	return false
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
		if !u.Permissions.Admin && !u.Permissions.CanSyncKobo {
			writeErr(w, 403, "Forbidden")
			return
		}
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), AuthUser{ID: u.ID, Username: u.Username, Permissions: u.Permissions, Row: u})))
	})
}

func (s *Server) koboSync(w http.ResponseWriter, r *http.Request) {
	s.koboLibrarySync(w, r)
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
