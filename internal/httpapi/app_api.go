package httpapi

import (
	"context"
	"math/rand"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/rules"
)

// App-facing endpoints (parity with upstream App*Controller). Shapes follow the
// existing /api/v1/app/books responses (model.Book + page envelope).

func appPage[T any](items []T, total, page, size int) map[string]any {
	totalPages := 0
	if size > 0 {
		totalPages = (total + size - 1) / size
	}
	return map[string]any{
		"content":       items,
		"page":          page,
		"size":          size,
		"totalElements": total,
		"totalPages":    totalPages,
		"hasNext":       page < totalPages-1,
		"hasPrevious":   page > 0,
	}
}

func clampSize(size, def, max int) int {
	if size <= 0 {
		size = def
	}
	if size > max {
		size = max
	}
	return size
}

func (s *Server) authorPhotoExists(id int64) (string, bool) {
	for _, p := range []string{s.Layout.AuthorPhotoPath(id), s.Layout.AuthorThumbnailPath(id)} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	return "", false
}

func (s *Server) appBooksIDs(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, queryInt64(r, "libraryId"), r.URL.Query().Get("search"), 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	ids := make([]int64, 0, len(books))
	for _, b := range books {
		ids = append(ids, b.ID)
	}
	writeJSON(w, 200, ids)
}

func (s *Server) appBooksRandom(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	page := queryInt(r, "page", 0)
	size := clampSize(queryInt(r, "size", 20), 20, 50)
	books, total, err := s.Store.ListBooks(r.Context(), u.ID, queryInt64(r, "libraryId"), "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	if total == 0 {
		writeJSON(w, 200, appPage(books, 0, page, size))
		return
	}
	maxOffset := total - size
	if maxOffset < 0 {
		maxOffset = 0
	}
	offset := rand.Intn(maxOffset + 1)
	end := offset + size
	if end > total {
		end = total
	}
	writeJSON(w, 200, appPage(books[offset:end], total, page, size))
}

func (s *Server) appBooksRecentlyScanned(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	limit := clampSize(queryInt(r, "limit", 10), 10, 50)
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, queryInt64(r, "libraryId"), "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	var out []model.Book
	for _, b := range books {
		if b.ScannedOn != nil {
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strPtrVal(out[i].ScannedOn) > strPtrVal(out[j].ScannedOn)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []model.Book{}
	}
	writeJSON(w, 200, out)
}

func strPtrVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *Server) appBooksContinueListening(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	limit := clampSize(queryInt(r, "limit", 10), 10, 50)
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	var out []model.Book
	for _, b := range books {
		if b.LastReadTime == nil {
			continue
		}
		if b.ReadStatus == nil || (*b.ReadStatus != "READING" && *b.ReadStatus != "RE_READING") {
			continue
		}
		hasAudio := false
		if b.PrimaryFile != nil && strings.EqualFold(b.PrimaryFile.BookType, "AUDIOBOOK") {
			hasAudio = true
		}
		for _, f := range b.AlternativeFormats {
			if strings.EqualFold(f.BookType, "AUDIOBOOK") {
				hasAudio = true
			}
		}
		if !hasAudio {
			continue
		}
		out = append(out, b)
	}
	sort.SliceStable(out, func(i, j int) bool { return strPtrVal(out[i].LastReadTime) > strPtrVal(out[j].LastReadTime) })
	if len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []model.Book{}
	}
	writeJSON(w, 200, out)
}

func (s *Server) appAuthors(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	page := queryInt(r, "page", 0)
	size := clampSize(queryInt(r, "size", 30), 30, 50)
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	authors, err := s.Store.ListAuthors(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	type row struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		Asin      string `json:"asin,omitempty"`
		BookCount int    `json:"bookCount"`
		HasPhoto  bool   `json:"hasPhoto"`
	}
	var filtered []row
	for _, a := range authors {
		if search != "" && !strings.Contains(strings.ToLower(a.Name), search) {
			continue
		}
		_, hasPhoto := s.authorPhotoExists(a.ID)
		filtered = append(filtered, row{ID: a.ID, Name: a.Name, Asin: a.Asin, BookCount: a.BookCount, HasPhoto: hasPhoto})
	}
	sortField := r.URL.Query().Get("sort")
	desc := r.URL.Query().Get("dir") != "asc"
	sort.SliceStable(filtered, func(i, j int) bool {
		var less bool
		switch sortField {
		case "bookCount", "book_count":
			less = filtered[i].BookCount < filtered[j].BookCount
		case "recent", "id":
			less = filtered[i].ID < filtered[j].ID
		default:
			less = strings.ToLower(filtered[i].Name) < strings.ToLower(filtered[j].Name)
		}
		if desc {
			return !less && filtered[i] != filtered[j]
		}
		return less
	})
	total := len(filtered)
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	writeJSON(w, 200, appPage(filtered[start:end], total, page, size))
}

func (s *Server) appAuthorDetail(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "authorId")
	if err != nil {
		id, err = pathInt64(r, "id")
		if err != nil {
			writeErr(w, 400, "invalid authorId")
			return
		}
	}
	a, err := s.Store.GetAuthor(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	_, hasPhoto := s.authorPhotoExists(a.ID)
	writeJSON(w, 200, map[string]any{
		"id":          a.ID,
		"name":        a.Name,
		"description": a.Description,
		"asin":        a.Asin,
		"bookCount":   a.BookCount,
		"hasPhoto":    hasPhoto,
	})
}

func (s *Server) appLibraries(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	libs, err := s.Store.ListLibraries(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	type pathRow struct {
		ID   int64  `json:"id"`
		Path string `json:"path"`
	}
	out := make([]map[string]any, 0, len(libs))
	for _, l := range libs {
		if !u.Permissions.Admin {
			if !s.Store.UserCanAccessLibrary(r.Context(), u.ID, l.ID, false) {
				continue
			}
		}
		_, total, _ := s.Store.ListBooks(r.Context(), u.ID, &l.ID, "", 0, 0, "")
		paths := []pathRow{}
		for _, p := range l.Paths {
			paths = append(paths, pathRow{ID: p.ID, Path: p.Path})
		}
		out = append(out, map[string]any{
			"id":             l.ID,
			"name":           l.Name,
			"icon":           l.Icon,
			"bookCount":      total,
			"allowedFormats": l.AllowedFormats,
			"paths":          paths,
		})
	}
	writeJSON(w, 200, out)
}

func (s *Server) appSeries(w http.ResponseWriter, r *http.Request) {
	_, ok := requireUser(w, r)
	if !ok {
		return
	}
	page := queryInt(r, "page", 0)
	size := clampSize(queryInt(r, "size", 20), 20, 50)
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	series, err := s.Store.ListSeries(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	type row struct {
		Name      string `json:"seriesName"`
		BookCount int    `json:"bookCount"`
	}
	var filtered []row
	for _, m := range series {
		name, _ := m["name"].(string)
		n, _ := m["bookCount"].(int)
		if search != "" && !strings.Contains(strings.ToLower(name), search) {
			continue
		}
		filtered = append(filtered, row{Name: name, BookCount: n})
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].Name < filtered[j].Name })
	total := len(filtered)
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	writeJSON(w, 200, appPage(filtered[start:end], total, page, size))
}

func (s *Server) appSeriesBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	seriesName := chi.URLParam(r, "seriesName")
	page := queryInt(r, "page", 0)
	size := clampSize(queryInt(r, "size", 20), 20, 50)
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, queryInt64(r, "libraryId"), "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	var filtered []model.Book
	for _, b := range books {
		if b.Metadata != nil && b.Metadata.SeriesName == seriesName {
			filtered = append(filtered, b)
		}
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
	writeJSON(w, 200, appPage(filtered[start:end], total, page, size))
}

func (s *Server) appShelves(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	shelves, err := s.Store.ListShelves(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]map[string]any, 0, len(shelves))
	for _, sh := range shelves {
		count, _ := s.Store.ShelfBookCount(r.Context(), sh.ID)
		out = append(out, map[string]any{
			"id":          sh.ID,
			"name":        sh.Name,
			"icon":        sh.Icon,
			"bookCount":   count,
			"publicShelf": sh.PublicShelf,
		})
	}
	writeJSON(w, 200, out)
}

func (s *Server) appMagicShelves(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	shelves, err := s.Store.ListMagicShelves(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]map[string]any, 0, len(shelves))
	for _, sh := range shelves {
		out = append(out, map[string]any{
			"id":          sh.ID,
			"name":        sh.Name,
			"icon":        sh.Icon,
			"iconType":    sh.IconType,
			"publicShelf": sh.Public,
		})
	}
	writeJSON(w, 200, out)
}

func (s *Server) appMagicShelfBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "magicShelfId")
	if err != nil {
		writeErr(w, 400, "invalid magicShelfId")
		return
	}
	ms, err := s.Store.GetMagicShelf(r.Context(), id, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	page := queryInt(r, "page", 0)
	size := clampSize(queryInt(r, "size", 20), 20, 50)
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	filtered := books
	if ms.FilterJson != "" {
		filtered = rules.Filter(books, string(ms.FilterJson))
	}
	filtered, err = s.filterBooksForUser(r.Context(), u.ID, filtered)
	if err != nil {
		storeErr(w, err)
		return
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
	writeJSON(w, 200, appPage(filtered[start:end], total, page, size))
}

func (s *Server) appFilterOptions(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, queryInt64(r, "libraryId"), "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	type opt struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	group := func(fn func(b model.Book) []string) []opt {
		m := map[string]int{}
		for _, b := range books {
			for _, k := range fn(b) {
				if k != "" {
					m[k]++
				}
			}
		}
		out := make([]opt, 0, len(m))
		for k, c := range m {
			out = append(out, opt{Name: k, Count: c})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
		if len(out) > 1000 {
			out = out[:1000]
		}
		return out
	}
	metaStrings := func(b model.Book, pick func(m *model.BookMetadata) []string) []string {
		if b.Metadata == nil {
			return nil
		}
		return pick(b.Metadata)
	}
	fileTypes := func(b model.Book) []string {
		if b.PrimaryFile != nil && b.PrimaryFile.BookType != "" {
			return []string{b.PrimaryFile.BookType}
		}
		return nil
	}
	readStatuses := func(b model.Book) []string {
		if b.ReadStatus != nil && *b.ReadStatus != "" {
			return []string{*b.ReadStatus}
		}
		return []string{"UNSET"}
	}
	resp := map[string]any{
		"authors":    group(func(b model.Book) []string { return metaStrings(b, func(m *model.BookMetadata) []string { return m.Authors }) }),
		"fileTypes":  group(fileTypes),
		"categories": group(func(b model.Book) []string { return metaStrings(b, func(m *model.BookMetadata) []string { return m.Categories }) }),
		"tags":       group(func(b model.Book) []string { return metaStrings(b, func(m *model.BookMetadata) []string { return m.Tags }) }),
		"moods":      group(func(b model.Book) []string { return metaStrings(b, func(m *model.BookMetadata) []string { return m.Moods }) }),
		"series":     group(func(b model.Book) []string { return metaStrings(b, func(m *model.BookMetadata) []string { if m.SeriesName != "" { return []string{m.SeriesName} }; return nil }) }),
		"publishers": group(func(b model.Book) []string { return metaStrings(b, func(m *model.BookMetadata) []string { if m.Publisher != "" { return []string{m.Publisher} }; return nil }) }),
		"languages":  group(func(b model.Book) []string { return metaStrings(b, func(m *model.BookMetadata) []string { if m.Language != "" { return []string{m.Language} }; return nil }) }),
		"readStatuses": group(readStatuses),
	}
	writeJSON(w, 200, resp)
}

// --- notebook (app view over annotations / notes v2 / bookmarks) ---

type appNotebookEntry struct {
	ID           int64  `json:"id"`
	Type         string `json:"type"`
	BookID       int64  `json:"bookId"`
	Text         string `json:"text"`
	Note         string `json:"note"`
	Color        string `json:"color,omitempty"`
	Style        string `json:"style,omitempty"`
	ChapterTitle string `json:"chapterTitle,omitempty"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

func (s *Server) appNotebookEntries(ctx context.Context, userID, bookID int64) ([]appNotebookEntry, error) {
	var out []appNotebookEntry
	anns, err := s.Store.ListAnnotations(ctx, userID, bookID)
	if err != nil {
		return nil, err
	}
	for _, a := range anns {
		out = append(out, appNotebookEntry{ID: a.ID, Type: "HIGHLIGHT", BookID: a.BookID, Text: a.Text, Note: a.Note, Color: a.Color, Style: a.Style, ChapterTitle: a.ChapterTitle, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt})
	}
	notes, err := s.Store.ListBookNotesV2(ctx, userID, bookID)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		out = append(out, appNotebookEntry{ID: n.ID, Type: "NOTE", BookID: n.BookID, Text: n.SelectedText, Note: n.NoteContent, Color: n.Color, ChapterTitle: n.ChapterTitle, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt})
	}
	bms, err := s.Store.ListBookmarks(ctx, userID, bookID)
	if err != nil {
		return nil, err
	}
	for _, bm := range bms {
		out = append(out, appNotebookEntry{ID: bm.ID, Type: "BOOKMARK", BookID: bm.BookID, Text: bm.Title, CreatedAt: bm.CreatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}

func (s *Server) appNotebookBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	page := queryInt(r, "page", 0)
	size := clampSize(queryInt(r, "size", 20), 20, 50)
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	type row struct {
		BookID    int64    `json:"bookId"`
		BookTitle string   `json:"bookTitle"`
		NoteCount int      `json:"noteCount"`
		Authors   []string `json:"authors"`
	}
	var rows []row
	for _, b := range books {
		entries, err := s.appNotebookEntries(r.Context(), u.ID, b.ID)
		if err != nil || len(entries) == 0 {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(b.Title), search) {
			continue
		}
		authors := []string{}
		if b.Metadata != nil {
			authors = b.Metadata.Authors
		}
		rows = append(rows, row{BookID: b.ID, BookTitle: b.Title, NoteCount: len(entries), Authors: authors})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].BookTitle < rows[j].BookTitle })
	total := len(rows)
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	writeJSON(w, 200, appPage(rows[start:end], total, page, size))
}

func (s *Server) appNotebookBookEntries(w http.ResponseWriter, r *http.Request) {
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
	size := clampSize(queryInt(r, "size", 20), 20, 50)
	entries, err := s.appNotebookEntries(r.Context(), u.ID, bookID)
	if err != nil {
		storeErr(w, err)
		return
	}
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	if search != "" {
		var filtered []appNotebookEntry
		for _, e := range entries {
			if strings.Contains(strings.ToLower(e.Text+e.Note+e.ChapterTitle), search) {
				filtered = append(filtered, e)
			}
		}
		entries = filtered
	}
	total := len(entries)
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	writeJSON(w, 200, appPage(entries[start:end], total, page, size))
}

func (s *Server) appNotebookUpdateEntry(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "entryId")
	if err != nil {
		writeErr(w, 400, "invalid entryId")
		return
	}
	entryType := strings.ToUpper(r.URL.Query().Get("type"))
	var body struct {
		Note  string `json:"note"`
		Color string `json:"color"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	ctx := r.Context()
	switch entryType {
	case "HIGHLIGHT":
		a := model.Annotation{Note: body.Note, Color: body.Color}
		if err := s.Store.UpdateAnnotation(ctx, u.ID, id, a); err != nil {
			storeErr(w, err)
			return
		}
	case "NOTE":
		if _, err := s.Store.UpdateBookNoteV2(ctx, u.ID, id, &body.Note, &body.Color, nil); err != nil {
			storeErr(w, err)
			return
		}
	case "BOOKMARK":
		if err := s.Store.UpdateBookmark(ctx, u.ID, id, &body.Note, &body.Color); err != nil {
			storeErr(w, err)
			return
		}
	default:
		writeErr(w, 400, "type must be HIGHLIGHT, NOTE or BOOKMARK")
		return
	}
	writeJSON(w, 200, map[string]any{"id": id, "updated": true})
}

func (s *Server) appNotebookDeleteEntry(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "entryId")
	if err != nil {
		writeErr(w, 400, "invalid entryId")
		return
	}
	entryType := strings.ToUpper(r.URL.Query().Get("type"))
	ctx := r.Context()
	switch entryType {
	case "HIGHLIGHT":
		err = s.Store.DeleteAnnotation(ctx, u.ID, id)
	case "NOTE":
		err = s.Store.DeleteBookNoteV2(ctx, u.ID, id)
	case "BOOKMARK":
		err = s.Store.DeleteBookmark(ctx, u.ID, id)
	default:
		writeErr(w, 400, "type must be HIGHLIGHT, NOTE or BOOKMARK")
		return
	}
	if err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
