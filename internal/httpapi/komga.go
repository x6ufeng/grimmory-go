package httpapi

import (
	"net/http"
	"os"
	"strconv"
	"strings"

	"sort"

	"github.com/go-chi/chi/v5"
	"github.com/x6ufeng/grimmory-go/internal/comic"
	"github.com/x6ufeng/grimmory-go/internal/model"
)

// Komga-compatible API under /komga/api, HTTP Basic auth against OPDS users.

func (s *Server) komgaAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.appSettingBool(r.Context(), "komgaApiEnabled", false) {
			writeErr(w, 404, "Komga API is disabled")
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="Grimmory Komga API"`)
			writeErr(w, 401, "Authentication required")
			return
		}
		uid, ok2 := s.Store.OpdsUserIDByCredentials(r.Context(), user, pass)
		if !ok2 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Grimmory Komga API"`)
			writeErr(w, 401, "Authentication required")
			return
		}
		row, err := s.Store.GetUserByID(r.Context(), uid)
		if err != nil {
			writeErr(w, 401, "Authentication required")
			return
		}
		if !row.Permissions.Admin && !row.Permissions.CanAccessOpds {
			writeErr(w, 403, "Forbidden")
			return
		}
		u := AuthUser{ID: row.ID, Username: row.Username, Row: row}
		u.Permissions = row.Permissions
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), u)))
	})
}

func (s *Server) komgaLibraries(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	libs, err := s.Store.UserLibraries(r.Context(), u.ID, u.Permissions.Admin)
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]map[string]any, 0, len(libs))
	for _, l := range libs {
		out = append(out, map[string]any{
			"id": strconv.FormatInt(l.ID, 10), "name": l.Name, "root": "", "unavailable": false,
			"scanCbx": true, "scanEpub": true, "scanPdf": true, "scanOnStartup": false,
			"scanInterval": "NEVER", "scanForceModifiedTime": false,
			"importComicInfoBook": true, "importComicInfoSeries": true, "importComicInfoCollection": false, "importComicInfoReadList": false,
			"importEpubBook": true, "importEpubSeries": true, "importLocalArtwork": true, "importBarcodeIsbn": true,
			"repairExtensions": false, "convertToCbz": false, "emptyTrashAfterScan": false,
			"seriesCover": "FIRST", "hashFiles": false, "hashPages": false, "hashKoreader": false, "analyzeDimensions": false,
		})
	}
	writeJSON(w, 200, out)
}

func (s *Server) komgaLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "libraryId"), 10, 64)
	if err != nil {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	libs, err := s.Store.ListLibraries(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	for _, l := range libs {
		if l.ID == id {
			root := ""
			if len(l.Paths) > 0 {
				root = l.Paths[0].Path
			}
			writeJSON(w, 200, map[string]any{"id": strconv.FormatInt(l.ID, 10), "name": l.Name, "root": root, "unavailable": false})
			return
		}
	}
	writeErr(w, 404, "Library not found")
}

func komgaPage[T any](content []T, total, page, size int, unpaged bool) map[string]any {
	totalPages := 0
	if size > 0 {
		totalPages = (total + size - 1) / size
	}
	return map[string]any{
		"content": content, "number": page, "size": size, "numberOfElements": len(content),
		"totalElements": total, "totalPages": totalPages, "first": page == 0, "last": page >= totalPages-1, "empty": len(content) == 0,
	}
}

func komgaSeriesKey(libraryID int64, name string) string {
	return strconv.FormatInt(libraryID, 10) + "-" + slugify(name)
}

func slugify(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(s) {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlnum {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteRune('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func (s *Server) komgaSeries(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 20)
	unpaged := r.URL.Query().Get("unpaged") == "true"
	var libraryID *int64
	if raw := r.URL.Query().Get("library_id"); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
			libraryID = &id
		}
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, libraryID, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	bySeries := map[string][]int64{}
	var libOf = map[string]int64{}
	for _, b := range books {
		if b.Metadata == nil || b.Metadata.SeriesName == "" {
			continue
		}
		bySeries[b.Metadata.SeriesName] = append(bySeries[b.Metadata.SeriesName], b.ID)
		libOf[b.Metadata.SeriesName] = b.LibraryID
	}
	names := make([]string, 0, len(bySeries))
	for n := range bySeries {
		names = append(names, n)
	}
	sort.Strings(names)
	total := len(names)
	if unpaged {
		size = total
		if size == 0 {
			size = 1
		}
	}
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	content := make([]map[string]any, 0, end-start)
	for _, name := range names[start:end] {
		ids := bySeries[name]
		read, unread, inprogress := 0, 0, 0
		for _, id := range ids {
			b, err := s.Store.GetBook(r.Context(), id, u.ID)
			if err != nil || b == nil || b.ReadStatus == nil {
				unread++
				continue
			}
			switch *b.ReadStatus {
			case "READ":
				read++
			case "READING", "RE_READING":
				inprogress++
			default:
				unread++
			}
		}
		content = append(content, map[string]any{
			"id": komgaSeriesKey(libOf[name], name), "libraryId": strconv.FormatInt(libOf[name], 10),
			"name": name, "url": "/komga/api/v1/series/" + komgaSeriesKey(libOf[name], name),
			"booksCount": len(ids), "booksReadCount": read, "booksUnreadCount": unread, "booksInProgressCount": inprogress,
			"metadata": map[string]any{"name": name},
			"deleted": false, "oneshot": false,
		})
	}
	writeJSON(w, 200, komgaPage(content, total, page, size, unpaged))
}

func (s *Server) komgaResolveSeries(r *http.Request, seriesID string) (int64, string, bool) {
	parts := strings.SplitN(seriesID, "-", 2)
	if len(parts) != 2 {
		return 0, "", false
	}
	libraryID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, "", false
	}
	slug := parts[1]
	series, err := s.Store.ListSeries(r.Context())
	if err != nil {
		return 0, "", false
	}
	for _, m := range series {
		name, _ := m["name"].(string)
		if slugify(name) == slug {
			return libraryID, name, true
		}
	}
	return 0, "", false
}

func (s *Server) komgaSeriesDetail(w http.ResponseWriter, r *http.Request) {
	s.komgaSeriesBooksOrDetail(w, r, false)
}

func (s *Server) komgaSeriesBooks(w http.ResponseWriter, r *http.Request) {
	s.komgaSeriesBooksOrDetail(w, r, true)
}

func (s *Server) komgaSeriesBooksOrDetail(w http.ResponseWriter, r *http.Request, booksOnly bool) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	seriesID := chi.URLParam(r, "seriesId")
	libraryID, name, found := s.komgaResolveSeries(r, seriesID)
	if !found {
		writeErr(w, 404, "Series not found")
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, &libraryID, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	var matched []map[string]any
	ids := []int64{}
	for _, b := range books {
		if b.Metadata != nil && b.Metadata.SeriesName == name {
			ids = append(ids, b.ID)
			matched = append(matched, s.komgaBookDto(r, b))
		}
	}
	if booksOnly {
		page := queryInt(r, "page", 0)
		size := queryInt(r, "size", 20)
		total := len(matched)
		start := page * size
		if start > total {
			start = total
		}
		end := start + size
		if end > total {
			end = total
		}
		writeJSON(w, 200, komgaPage(matched[start:end], total, page, size, false))
		return
	}
	read, unread, inprogress := 0, 0, 0
	for _, id := range ids {
		b, _ := s.Store.GetBook(r.Context(), id, u.ID)
		if b == nil || b.ReadStatus == nil {
			unread++
		} else {
			switch *b.ReadStatus {
			case "READ":
				read++
			case "READING", "RE_READING":
				inprogress++
			default:
				unread++
			}
		}
	}
	writeJSON(w, 200, map[string]any{
		"id": seriesID, "libraryId": strconv.FormatInt(libraryID, 10), "name": name,
		"url": "/komga/api/v1/series/" + seriesID,
		"booksCount": len(ids), "booksReadCount": read, "booksUnreadCount": unread, "booksInProgressCount": inprogress,
		"metadata": map[string]any{"name": name}, "deleted": false, "oneshot": false,
	})
}

func (s *Server) komgaSeriesThumbnail(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	seriesID := chi.URLParam(r, "seriesId")
	libraryID, name, found := s.komgaResolveSeries(r, seriesID)
	if !found {
		writeErr(w, 404, "Series not found")
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, &libraryID, "", 0, 1, "")
	if err != nil || len(books) == 0 {
		writeErr(w, 404, "Thumbnail not found")
		return
	}
	for _, b := range books {
		if b.Metadata != nil && b.Metadata.SeriesName == name {
			s.serveCoverAs(w, r, b.ID)
			return
		}
	}
	writeErr(w, 404, "Thumbnail not found")
}

func (s *Server) serveCoverAs(w http.ResponseWriter, r *http.Request, bookID int64) {
	for _, p := range []string{s.Layout.ThumbnailPath(bookID), s.Layout.CoverPath(bookID)} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			w.Header().Set("Content-Type", "image/jpeg")
			http.ServeFile(w, r, p)
			return
		}
	}
	writeErr(w, 404, "Cover not found")
}

func (s *Server) komgaBookDto(r *http.Request, b model.Book) map[string]any {
	seriesID := ""
	if b.Metadata != nil && b.Metadata.SeriesName != "" {
		seriesID = komgaSeriesKey(b.LibraryID, b.Metadata.SeriesName)
	}
	pages := 0
	if b.Metadata != nil && b.Metadata.PageCount != nil {
		pages = *b.Metadata.PageCount
	}
	sizeBytes := int64(0)
	mediaType := ""
	if b.PrimaryFile != nil {
		if b.PrimaryFile.FileSizeKb != nil {
			sizeBytes = *b.PrimaryFile.FileSizeKb * 1024
		}
		mediaType = strings.ToUpper(b.PrimaryFile.Extension)
	}
	authors := []map[string]any{}
	if b.Metadata != nil {
		for _, a := range b.Metadata.Authors {
			authors = append(authors, map[string]any{"name": a, "role": "author"})
		}
	}
	tags := []string{}
	if b.Metadata != nil {
		tags = b.Metadata.Tags
	}
	var readProgress any
	if b.ReadStatus != nil {
		readProgress = map[string]any{"page": 1, "completed": *b.ReadStatus == "READ", "readDate": strPtrVal(b.LastReadTime)}
	}
	return map[string]any{
		"id": strconv.FormatInt(b.ID, 10), "seriesId": seriesID,
		"seriesTitle": func() string { if b.Metadata != nil { return b.Metadata.SeriesName }; return "" }(),
		"libraryId":   strconv.FormatInt(b.LibraryID, 10),
		"name":        b.Title, "url": "/komga/api/v1/books/" + strconv.FormatInt(b.ID, 10),
		"created": strPtrVal(b.AddedOn), "lastModified": strPtrVal(b.AddedOn),
		"sizeBytes": sizeBytes, "size": sizeBytes,
		"media": map[string]any{"status": "READY", "mediaType": mediaType, "pagesCount": pages},
		"metadata": map[string]any{
			"title": b.Title, "summary": func() string { if b.Metadata != nil { return b.Metadata.Description }; return "" }(),
			"authors": authors, "tags": tags,
			"isbn": func() string { if b.Metadata != nil { return b.Metadata.Isbn13 }; return "" }(),
			"releaseDate": func() *string { if b.Metadata != nil { return b.Metadata.PublishedDate }; return nil }(),
		},
		"readProgress": readProgress, "deleted": false,
	}
}

func (s *Server) komgaBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 20)
	var libraryID *int64
	if raw := r.URL.Query().Get("library_id"); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
			libraryID = &id
		}
	}
	books, total, err := s.Store.ListBooks(r.Context(), u.ID, libraryID, "", page, size, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	content := make([]map[string]any, 0, len(books))
	for _, b := range books {
		content = append(content, s.komgaBookDto(r, b))
	}
	writeJSON(w, 200, komgaPage(content, total, page, size, false))
}

func (s *Server) komgaBook(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	b, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		writeErr(w, 404, "Book not found")
		return
	}
	writeJSON(w, 200, s.komgaBookDto(r, *b))
}

func (s *Server) komgaBookPages(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	b, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		writeErr(w, 404, "Book not found")
		return
	}
	pages := 0
	if b.Metadata != nil && b.Metadata.PageCount != nil {
		pages = *b.Metadata.PageCount
	}
	out := make([]map[string]any, 0, pages)
	for i := 1; i <= pages; i++ {
		out = append(out, map[string]any{
			"number": i, "fileName": "page-" + strconv.Itoa(i), "mediaType": "image/jpeg",
		})
	}
	writeJSON(w, 200, out)
}

func (s *Server) komgaBookPageImage(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	page, err := pathInt64(r, "pageNumber")
	if err != nil {
		writeErr(w, 400, "invalid pageNumber")
		return
	}
	b, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		writeErr(w, 404, "Book not found")
		return
	}
	f := b.PrimaryFile
	if f == nil || f.FilePath == "" {
		writeErr(w, 404, "File not found")
		return
	}
	ct := "image/jpeg"
	if r.URL.Query().Get("convert") == "png" {
		ct = "image/png"
	}
	rc, _, err := comic.Page(f.FilePath, int(page))
	if err != nil {
		writeErr(w, 404, "Page not found")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", ct)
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

func (s *Server) komgaBookFile(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil || f.FilePath == "" {
		writeErr(w, 404, "File not found")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.FileName+`"`)
	http.ServeFile(w, r, f.FilePath)
}

func (s *Server) komgaBookThumbnail(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 400, "invalid bookId")
		return
	}
	s.serveCoverAs(w, r, id)
}

func (s *Server) komgaMe(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	writeJSON(w, 200, map[string]any{
		"id": strconv.FormatInt(u.ID, 10), "email": emailOf(u), "roles": []string{"USER"},
		"sharedAllLibraries": u.Permissions.Admin, "sharedLibrariesIds": []string{},
		"labelsAllow": []string{}, "labelsExclude": []string{},
	})
}

func (s *Server) komgaCollections(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 20)
	shelves, err := s.Store.ListMagicShelves(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	total := len(shelves)
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	content := make([]map[string]any, 0, end-start)
	for _, sh := range shelves[start:end] {
		content = append(content, map[string]any{
			"id": strconv.FormatInt(sh.ID, 10), "name": sh.Name, "ordered": false, "seriesCount": 0,
		})
	}
	writeJSON(w, 200, komgaPage(content, total, page, size, false))
}

func komgaNotImplemented(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 501, map[string]any{"status": 501, "message": "Not Implemented"})
}

func komgaNotFound(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 404, map[string]any{"status": 404, "message": "Not Found"})
}


func emailOf(u AuthUser) string {
	if u.Row != nil && u.Row.Email.Valid {
		return u.Row.Email.String
	}
	return ""
}

// --- Kobo missing device endpoints ---

func (s *Server) koboDeals(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"Deals": []any{}})
}

func (s *Server) koboRemoveFromShelf(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, 401, "Unauthorized")
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 404, "Not found")
		return
	}
	// remove from the user's Kobo shelf
	shelves, _ := s.Store.ListShelves(r.Context(), u.ID)
	for _, sh := range shelves {
		if strings.Contains(strings.ToLower(sh.Name), "kobo") {
			_ = s.Store.UnassignShelves(r.Context(), []int64{bookID}, []int64{sh.ID})
		}
	}
	w.WriteHeader(200)
}

func (s *Server) koboNextRead(w http.ResponseWriter, r *http.Request) {
	if _, err := pathInt64(r, "bookId"); err != nil {
		writeErr(w, 404, "Not found")
		return
	}
	w.WriteHeader(200)
}

func (s *Server) koboRateBook(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, 401, "Unauthorized")
		return
	}
	bookID, err := pathInt64(r, "bookId")
	if err != nil {
		writeErr(w, 404, "Not found")
		return
	}
	if _, ok := s.requireBookAccess(w, r, u, bookID); !ok {
		return
	}
	rating, _ := pathInt64(r, "rating")
	if rating < 0 || rating > 5 {
		writeErr(w, 400, "invalid rating")
		return
	}
	_ = s.Store.SetPersonalRating(r.Context(), u.ID, bookID, int(rating)*2)
	w.WriteHeader(200)
}

func (s *Server) koboThumbnail(w http.ResponseWriter, r *http.Request) {
	imageID := chi.URLParam(r, "imageId")
	if strings.HasPrefix(imageID, "BL-") {
		id, err := strconv.ParseInt(strings.TrimPrefix(imageID, "BL-"), 10, 64)
		if err == nil {
			s.serveCoverAs(w, r, id)
			return
		}
	}
	writeErr(w, 404, "Not found")
}

func (s *Server) koboFallback(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(200)
}
