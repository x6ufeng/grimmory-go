package httpapi

import (
	"bytes"
	crand "crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/image/draw"

	"github.com/x6ufeng/grimmory-go/internal/model"

	"encoding/json"
	rand "math/rand"
	"net/url"
)

const (
	authorsPagePath   = "/api/v1/authors/page"
	authorsFacetsPath = "/api/v1/authors/facets"
)

var authorFacetKeys = []string{
	"book_count", "genre", "language", "library", "read_status", "has_photo", "has_asin", "has_description",
}

var authorSortKeys = []string{
	"name", "sortName", "bookCount", "seriesCount", "addedOn", "lastReadTime",
	"personalRating", "amazonRating", "goodreadsRating", "hardcoverRating", "ranobedbRating",
}

func (s *Server) pageAuthors(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	authors, err := s.Store.ListAuthors(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("query"))
	if q == "" {
		q = strings.TrimSpace(r.URL.Query().Get("q"))
	}
	filtered := make([]model.Author, 0, len(authors))
	for _, a := range authors {
		if q != "" {
			low := strings.ToLower(q)
			if !strings.Contains(strings.ToLower(a.Name), low) && !strings.Contains(strings.ToLower(a.SortName), low) {
				continue
			}
		}
		if !s.authorMatchesFacets(a, r.URL.Query()["facet"]) {
			continue
		}
		filtered = append(filtered, a)
	}
	sortAuthors(filtered, r.URL.Query().Get("sort"))
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", defaultBrowsePageSize)
	if size <= 0 {
		size = defaultBrowsePageSize
	}
	if page < 0 {
		page = 0
	}
	total := len(filtered)
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	slice := filtered[start:end]
	links := []model.BrowseLink{{Rel: "self", Href: authorsPagePath}}
	if end < total {
		links = append(links, model.BrowseLink{Rel: "next", Href: fmt.Sprintf("%s?page=%d&size=%d", authorsPagePath, page+1, size)})
	}
	writeJSON(w, 200, model.NewBrowsePage(slice, total, start, size, "", links, nil))
}

func (s *Server) authorMatchesFacets(a model.Author, facets []string) bool {
	for _, f := range facets {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		neg := strings.HasPrefix(f, "-")
		f = strings.TrimPrefix(strings.TrimPrefix(f, "+"), "-")
		parts := strings.SplitN(f, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key, val := parts[0], parts[1]
		match := true
		switch key {
		case "has_photo":
			has := s.authorHasPhoto(a.ID)
			match = has
			if val == "false" || val == "0" {
				match = !has
			}
		case "has_description":
			has := strings.TrimSpace(a.Description) != ""
			match = has
			if val == "false" || val == "0" {
				match = !has
			}
		case "has_asin":
			has := strings.TrimSpace(a.Asin) != ""
			match = has
			if val == "false" || val == "0" {
				match = !has
			}
		case "book_count":
			if n, err := strconv.Atoi(strings.Split(val, "..")[0]); err == nil {
				match = a.BookCount >= n
			}
		}
		if neg {
			match = !match
		}
		if !match {
			return false
		}
	}
	return true
}

func (s *Server) authorHasPhoto(id int64) bool {
	for _, p := range []string{s.Layout.AuthorPhotoPath(id), s.Layout.AuthorThumbnailPath(id)} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

func sortAuthors(items []model.Author, sortParam string) {
	key := strings.TrimSpace(sortParam)
	desc := strings.HasPrefix(key, "-")
	key = strings.TrimPrefix(key, "-")
	if key == "" {
		key = "name"
	}
	sort.SliceStable(items, func(i, j int) bool {
		var less bool
		switch key {
		case "bookCount":
			less = items[i].BookCount < items[j].BookCount
		case "sortName":
			less = strings.ToLower(items[i].SortName) < strings.ToLower(items[j].SortName)
		default:
			less = strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
		}
		if desc {
			return !less
		}
		return less
	})
}

func (s *Server) authorFacetIndex(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	groups := make([]model.BrowseFacetGroup, 0, len(authorFacetKeys)+1)
	for _, key := range authorFacetKeys {
		groups = append(groups, model.BrowseFacetGroup{
			Metadata: model.BrowseFacetMetadata{Rel: "facet", Key: key, HasItems: boolPtr(true), Title: key},
			Links:    []model.BrowseFacetLink{},
		})
	}
	sortLinks := make([]model.BrowseFacetLink, 0, len(authorSortKeys)*2)
	for _, key := range authorSortKeys {
		sortLinks = append(sortLinks,
			model.BrowseFacetLink{Rel: "sort", Href: "", Type: browseJSONType, Title: key + " ascending", Value: key},
			model.BrowseFacetLink{Rel: "sort", Href: "", Type: browseJSONType, Title: key + " descending", Value: "-" + key},
		)
	}
	groups = append(groups, model.BrowseFacetGroup{
		Metadata: model.BrowseFacetMetadata{Rel: "sort", Key: "sort", Title: "Sort"},
		Links:    sortLinks,
	})
	writeJSON(w, 200, model.BrowseFacetResponse{
		Links:  []model.BrowseLink{{Rel: "self", Href: authorsFacetsPath, Type: browseJSONType}},
		Facets: groups,
	})
}

func (s *Server) authorFacetPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	key := pathParam(r, "facetName")
	if key == "" {
		key = pathParam(r, "key")
	}
	authors, err := s.Store.ListAuthors(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	counts := map[string]int{}
	for _, a := range authors {
		switch key {
		case "has_photo":
			if s.authorHasPhoto(a.ID) {
				counts["true"]++
			} else {
				counts["false"]++
			}
		case "has_description":
			if strings.TrimSpace(a.Description) != "" {
				counts["true"]++
			} else {
				counts["false"]++
			}
		case "has_asin":
			if strings.TrimSpace(a.Asin) != "" {
				counts["true"]++
			} else {
				counts["false"]++
			}
		default:
			// Placeholder value list so the UI can open the facet.
			if a.Name != "" {
				counts[a.Name]++
			}
		}
	}
	links := make([]model.BrowseFacetLink, 0, len(counts))
	for val, n := range counts {
		links = append(links, model.BrowseFacetLink{
			Rel: "facet", Href: authorsPagePath + "?facet=" + key + ":" + val, Type: browseJSONType,
			Title: val, Value: val, Properties: &model.BrowseFacetProps{NumberOfItems: n},
		})
	}
	sort.Slice(links, func(i, j int) bool { return links[i].Value < links[j].Value })
	writeJSON(w, 200, model.BrowseFacetResponse{
		Links: []model.BrowseLink{{Rel: "self", Href: authorsFacetsPath + "/" + key}},
		Facets: []model.BrowseFacetGroup{{
			Metadata: model.BrowseFacetMetadata{Rel: "facet", Key: key, HasItems: boolPtr(len(links) > 0), Title: key},
			Links:    links,
		}},
	})
}

func (s *Server) authorIDs(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	authors, err := s.Store.ListAuthors(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	ids := make([]int64, 0, len(authors))
	for _, a := range authors {
		ids = append(ids, a.ID)
	}
	writeJSON(w, 200, ids)
}

func (s *Server) uploadAuthorPhoto(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if id == 0 {
		id, _ = pathInt64(r, "authorId")
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, 400, "expected multipart file")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "file is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 8<<20))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.writeAuthorJPEG(id, data); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) uploadAuthorPhotoURL(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if id == 0 {
		id, _ = pathInt64(r, "authorId")
	}
	rawURL := r.URL.Query().Get("url")
	if rawURL == "" {
		var body map[string]string
		_ = readJSON(r, &body)
		rawURL = body["url"]
	}
	if rawURL == "" {
		writeErr(w, 400, "url is required")
		return
	}
	data, err := s.fetchSafeURL(r.Context(), rawURL, 8<<20)
	if err != nil {
		writeErr(w, 400, "failed to download photo: "+err.Error())
		return
	}
	if err := s.writeAuthorJPEG(id, data); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) writeAuthorJPEG(authorID int64, data []byte) error {
	if err := os.MkdirAll(s.Layout.AuthorDir(authorID), 0o755); err != nil {
		return err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("invalid image: %w", err)
	}
	f, err := os.Create(s.Layout.AuthorPhotoPath(authorID))
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		f.Close()
		return err
	}
	f.Close()
	b := img.Bounds()
	w, h := 250, 250
	if b.Dx() > 0 && b.Dy() > 0 {
		if b.Dx() > b.Dy() {
			h = max(1, b.Dy()*250/b.Dx())
		} else {
			w = max(1, b.Dx()*250/b.Dy())
		}
	}
	thumb := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(thumb, thumb.Bounds(), img, b, draw.Over, nil)
	tf, err := os.Create(s.Layout.AuthorThumbnailPath(authorID))
	if err != nil {
		return err
	}
	defer tf.Close()
	return jpeg.Encode(tf, thumb, &jpeg.Options{Quality: 80})
}

func (s *Server) koboAnalyticsGetTests(w http.ResponseWriter, r *http.Request) {
	b := make([]byte, 12)
	_, _ = crand.Read(b)
	writeJSON(w, 200, map[string]any{
		"Result":  "Success",
		"TestKey": hex.EncodeToString(b),
	})
}

func (s *Server) koboAnalyticsEvent(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
	w.WriteHeader(http.StatusOK)
}

func (s *Server) opdsLibraries(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	libs, err := s.Store.UserLibraries(r.Context(), u.ID, u.Permissions.Admin)
	if err != nil {
		storeErr(w, err)
		return
	}
	entries := make([]atomEntry, 0, len(libs))
	for _, lib := range libs {
		entries = append(entries, atomEntry{
			Title: lib.Name,
			ID:    fmt.Sprintf("urn:grimmory:library:%d", lib.ID),
			Link:  fmt.Sprintf("/api/v1/opds/catalog?libraryId=%d&page=1&size=%d", lib.ID, opdsDefaultPageSize),
			Rel:   "subsection",
			Type:  "application/atom+xml;profile=opds-catalog;kind=acquisition",
		})
	}
	s.writeAtomNav(w, "Libraries", "urn:grimmory:libraries", entries)
}

func (s *Server) opdsShelves(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	shelves, err := s.Store.ListShelves(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	entries := make([]atomEntry, 0, len(shelves))
	for _, sh := range shelves {
		entries = append(entries, atomEntry{
			Title: sh.Name,
			ID:    fmt.Sprintf("urn:grimmory:shelf:%d", sh.ID),
			Link:  fmt.Sprintf("/api/v1/opds/catalog?shelfId=%d&page=1&size=%d", sh.ID, opdsDefaultPageSize),
			Rel:   "subsection",
			Type:  "application/atom+xml;profile=opds-catalog;kind=acquisition",
		})
	}
	s.writeAtomNav(w, "Shelves", "urn:grimmory:shelves", entries)
}

func (s *Server) opdsRecent(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	page, size := opdsPageParams(r)
	sort := "addedOn,desc"
	if so := opdsSortOrder(r); so != "" {
		sort = opdsOrderBy(so)
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, sort)
	if err != nil {
		storeErr(w, err)
		return
	}
	books, err = s.filterBooksForUser(r.Context(), u.ID, books)
	if err != nil {
		storeErr(w, err)
		return
	}
	var totalPages int
	books, total, totalPages := paginateSlice(books, page, size)
	base := publicBase(r)
	entries := make([]atomEntry, 0, len(books))
	for _, b := range books {
		entries = append(entries, bookToAtomEntry(base, b))
	}
	s.writeAtomFeed(w, "Recently Added", "urn:grimmory:recent", entries, false, &opdsFeedOpts{
		Kind: "acquisition", SelfPath: opdsSelfURL(r, page, size),
		Page: page, Size: size, Total: total, TotalPages: totalPages, Request: r,
	})
}

func (s *Server) searchAuthorMetadata(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	// Providers are not wired here yet; return an empty list (no invented ratings/bios).
	writeJSON(w, 200, []any{})
}

func (s *Server) matchAuthor(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if id == 0 {
		id, _ = pathInt64(r, "authorId")
	}
	var body struct {
		Source      string `json:"source"`
		Asin        string `json:"asin"`
		Region      string `json:"region"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	_ = readJSON(r, &body)
	var name, desc, asin *string
	if strings.TrimSpace(body.Name) != "" {
		n := strings.TrimSpace(body.Name)
		name = &n
	}
	if body.Description != "" {
		d := body.Description
		desc = &d
	}
	if strings.TrimSpace(body.Asin) != "" {
		a := strings.TrimSpace(body.Asin)
		asin = &a
	}
	a, err := s.Store.UpdateAuthorFields(r.Context(), id, name, desc, asin)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, a)
}

func (s *Server) quickMatchAuthor(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if id == 0 {
		id, _ = pathInt64(r, "authorId")
	}
	a, err := s.Store.GetAuthor(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	// No external provider wired: return current author unchanged.
	writeJSON(w, 200, a)
}

func (s *Server) autoMatchAuthors(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	var ids []int64
	_ = readJSON(r, &ids)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	for _, id := range ids {
		a, err := s.Store.GetAuthor(r.Context(), id)
		if err != nil {
			continue
		}
		payload, _ := json.Marshal(a)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
		if flusher != nil {
			flusher.Flush()
		}
	}
}

func (s *Server) unmatchAuthors(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	var ids []int64
	_ = readJSON(r, &ids)
	if err := s.Store.ClearAuthorMatch(r.Context(), ids); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) searchAuthorPhotos(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	// Photo search provider not wired; close an empty SSE stream so the UI completes.
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte("event: complete\ndata: []\n\n"))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *Server) updateAuthor(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if id == 0 {
		id, _ = pathInt64(r, "authorId")
	}
	var body struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		Asin        *string `json:"asin"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "invalid body")
		return
	}
	a, err := s.Store.UpdateAuthorFields(r.Context(), id, body.Name, body.Description, body.Asin)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, a)
}

func (s *Server) opdsMagicShelves(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	items, err := s.Store.ListMagicShelves(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	entries := make([]atomEntry, 0, len(items))
	for _, m := range items {
		entries = append(entries, atomEntry{
			Title: m.Name,
			ID:    fmt.Sprintf("urn:grimmory:magic-shelf:%d", m.ID),
			Link:  fmt.Sprintf("/api/v1/opds/catalog?magicShelfId=%d&page=1&size=%d", m.ID, opdsDefaultPageSize),
			Rel:   "subsection",
			Type:  "application/atom+xml;profile=opds-catalog;kind=acquisition",
		})
	}
	s.writeAtomNav(w, "Magic Shelves", "urn:grimmory:magic-shelves", entries)
}

func (s *Server) opdsSeries(w http.ResponseWriter, r *http.Request) {
	page, size := opdsPageParams(r)
	series, err := s.Store.ListSeries(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	all := make([]atomEntry, 0, len(series))
	for _, row := range series {
		name, _ := row["name"].(string)
		if name == "" {
			name, _ = row["seriesName"].(string)
		}
		if name == "" {
			continue
		}
		all = append(all, atomEntry{
			Title: name,
			ID:    "urn:grimmory:series:" + name,
			Link:  "/api/v1/opds/catalog?series=" + url.QueryEscape(name) + fmt.Sprintf("&page=1&size=%d", opdsDefaultPageSize),
			Rel:   "subsection",
			Type:  "application/atom+xml;profile=opds-catalog;kind=acquisition",
		})
	}
	entries, total, totalPages := paginateSlice(all, page, size)
	s.writeAtomFeed(w, "Series", "urn:grimmory:series", entries, true, &opdsFeedOpts{
		Kind: "navigation", SelfPath: opdsSelfURL(r, page, size),
		Page: page, Size: size, Total: total, TotalPages: totalPages, Request: r,
	})
}

func (s *Server) opdsAuthorsNav(w http.ResponseWriter, r *http.Request) {
	page, size := opdsPageParams(r)
	authors, err := s.Store.ListAuthors(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	all := make([]atomEntry, 0, len(authors))
	for _, a := range authors {
		all = append(all, atomEntry{
			Title: a.Name,
			ID:    fmt.Sprintf("urn:grimmory:author:%d", a.ID),
			Link:  "/api/v1/opds/catalog?author=" + url.QueryEscape(a.Name) + fmt.Sprintf("&page=1&size=%d", opdsDefaultPageSize),
			Rel:   "subsection",
			Type:  "application/atom+xml;profile=opds-catalog;kind=acquisition",
		})
	}
	entries, total, totalPages := paginateSlice(all, page, size)
	s.writeAtomFeed(w, "Authors", "urn:grimmory:authors", entries, true, &opdsFeedOpts{
		Kind: "navigation", SelfPath: opdsSelfURL(r, page, size),
		Page: page, Size: size, Total: total, TotalPages: totalPages, Request: r,
	})
}

func (s *Server) opdsSurprise(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	_, size := opdsPageParams(r)
	if size > 25 {
		size = 25
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 200, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	books, err = s.filterBooksForUser(r.Context(), u.ID, books)
	if err != nil {
		storeErr(w, err)
		return
	}
	rand.Shuffle(len(books), func(i, j int) { books[i], books[j] = books[j], books[i] })
	if len(books) > size {
		books = books[:size]
	}
	base := publicBase(r)
	entries := make([]atomEntry, 0, len(books))
	for _, b := range books {
		entries = append(entries, bookToAtomEntry(base, b))
	}
	s.writeAtomFeed(w, "Surprise Me", "urn:grimmory:surprise", entries, false, &opdsFeedOpts{
		Kind: "acquisition", SelfPath: "/api/v1/opds/surprise",
		Page: 1, Size: size, Total: len(entries), TotalPages: 1, Request: r,
	})
}

func (s *Server) opdsCover(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	if id == 0 {
		id, _ = pathInt64(r, "id")
	}
	if _, ok := s.requireBookAccess(w, r, u, id); !ok {
		return
	}
	data := s.loadCoverJPEG(id)
	if len(data) == 0 {
		writeErr(w, 404, "cover not found")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(data)
}
