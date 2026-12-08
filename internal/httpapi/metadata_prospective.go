package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"

	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/model"
)

type fetchMetadataRequest struct {
	BookID    int64    `json:"bookId"`
	Providers []string `json:"providers"`
	ISBN      string   `json:"isbn"`
	Title     string   `json:"title"`
	Author    string   `json:"author"`
	Asin      string   `json:"asin"`
}

func (s *Server) prospectiveMetadata(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireMetadataEdit(w, r)
	if !ok {
		return
	}
	bookID, err := strconv.ParseInt(chi.URLParam(r, "bookId"), 10, 64)
	if err != nil || bookID <= 0 {
		writeErr(w, 400, "Invalid book id")
		return
	}
	book, err := s.Store.GetBook(r.Context(), bookID, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !u.Permissions.Admin && !s.Store.UserCanAccessLibrary(r.Context(), u.ID, book.LibraryID, false) {
		writeErr(w, 403, "Forbidden")
		return
	}

	var body fetchMetadataRequest
	_ = readJSON(r, &body)
	title := strings.TrimSpace(body.Title)
	author := strings.TrimSpace(body.Author)
	isbn := strings.TrimSpace(body.ISBN)
	if title == "" && book.Metadata != nil {
		title = book.Metadata.Title
	}
	if author == "" && book.Metadata != nil && len(book.Metadata.Authors) > 0 {
		author = book.Metadata.Authors[0]
	}
	if isbn == "" && book.Metadata != nil {
		isbn = firstNonEmpty(book.Metadata.Isbn13, book.Metadata.Isbn10)
	}
	providers := body.Providers
	if len(providers) == 0 {
		providers = s.enabledMetadataProviders(r.Context())
	}

	flusher, canFlush := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(200)
	if canFlush {
		flusher.Flush()
	}

	type hit struct {
		meta model.BookMetadata
	}
	out := make(chan hit, 16)
	var wg sync.WaitGroup
	for _, provider := range providers {
		provider := provider
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := s.searchMetadata(r.Context(), title, author, isbn, provider)
			if err != nil || len(items) == 0 {
				return
			}
			for _, it := range items {
				m := infoToMetadata(it)
				m.Provider = frontendProviderID(provider, it.Provider)
				select {
				case <-r.Context().Done():
					return
				case out <- hit{meta: m}:
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(out)
	}()

	enc := json.NewEncoder(w)
	for h := range out {
		if _, err := fmt.Fprint(w, "data:"); err != nil {
			return
		}
		if err := enc.Encode(h.meta); err != nil {
			return
		}
		// Encode ends with \n; SSE events need a blank line.
		if _, err := fmt.Fprint(w, "\n"); err != nil {
			return
		}
		if canFlush {
			flusher.Flush()
		}
	}
}

func (s *Server) prospectiveCovers(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireMetadataEdit(w, r)
	if !ok {
		return
	}
	bookID, err := strconv.ParseInt(chi.URLParam(r, "bookId"), 10, 64)
	if err != nil || bookID <= 0 {
		writeErr(w, 400, "Invalid book id")
		return
	}
	if _, err := s.Store.GetBook(r.Context(), bookID, u.ID); err != nil {
		storeErr(w, err)
		return
	}
	var body struct {
		Title  string `json:"title"`
		Author string `json:"author"`
	}
	_ = readJSON(r, &body)

	flusher, canFlush := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(200)
	if canFlush {
		flusher.Flush()
	}

	providers := s.enabledMetadataProviders(r.Context())
	if len(providers) > 3 {
		providers = providers[:3]
	}
	enc := json.NewEncoder(w)
	seen := map[string]bool{}
	idx := 0
	for _, provider := range providers {
		items, err := s.searchMetadata(r.Context(), body.Title, body.Author, "", provider)
		if err != nil {
			continue
		}
		for _, it := range items {
			u := strings.TrimSpace(it.ThumbnailURL)
			if u == "" || seen[u] {
				continue
			}
			seen[u] = true
			payload := map[string]any{"url": u, "width": 0, "height": 0, "index": idx}
			idx++
			if _, err := fmt.Fprint(w, "data:"); err != nil {
				return
			}
			if err := enc.Encode(payload); err != nil {
				return
			}
			if _, err := fmt.Fprint(w, "\n"); err != nil {
				return
			}
			if canFlush {
				flusher.Flush()
			}
		}
	}
}

func (s *Server) isbnLookup(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireLibraryManage(w, r); !ok {
		return
	}
	var body struct {
		ISBN string `json:"isbn"`
	}
	if err := readJSON(r, &body); err != nil || strings.TrimSpace(body.ISBN) == "" {
		writeErr(w, 400, "isbn required")
		return
	}
	isbn := strings.TrimSpace(body.ISBN)
	for _, provider := range []string{"Google", "OpenLibrary", "GoodReads", "Douban", "Kobo"} {
		items, err := s.searchMetadata(r.Context(), "", "", isbn, provider)
		if err != nil || len(items) == 0 {
			continue
		}
		m := infoToMetadata(items[0])
		m.Provider = frontendProviderID(provider, items[0].Provider)
		writeJSON(w, 200, m)
		return
	}
	writeErr(w, 404, "No metadata found")
}

func (s *Server) fileMetadata(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	bookID, err := strconv.ParseInt(chi.URLParam(r, "bookId"), 10, 64)
	if err != nil || bookID <= 0 {
		writeErr(w, 400, "Invalid book id")
		return
	}
	book, err := s.Store.GetBook(r.Context(), bookID, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	f, err := s.Store.GetPrimaryFile(r.Context(), book.ID)
	if err != nil || f == nil || strings.TrimSpace(f.FilePath) == "" {
		writeJSON(w, 200, model.BookMetadata{BookID: book.ID})
		return
	}
	path := f.FilePath
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.Cfg.DataDir, path)
	}
	info, err := metadata.ParseFile(path)
	if err != nil {
		writeJSON(w, 200, model.BookMetadata{BookID: book.ID, Title: filepath.Base(path)})
		return
	}
	m := infoToMetadata(info)
	m.BookID = book.ID
	writeJSON(w, 200, m)
}

func frontendProviderID(requested, fromInfo string) string {
	req := strings.TrimSpace(requested)
	if req != "" {
		switch strings.ToLower(req) {
		case "openlibrary", "open_library", "openlib":
			return "OpenLibrary"
		case "goodreads", "good_reads":
			return "GoodReads"
		case "google", "google_books":
			return "Google"
		case "kobo", "kobo_store", "kobostore":
			return "Kobo"
		case "douban":
			return "Douban"
		default:
			for _, id := range []string{"OpenLibrary", "GoodReads", "Google", "Douban", "Kobo"} {
				if strings.EqualFold(id, req) {
					return id
				}
			}
		}
	}
	switch strings.ToLower(strings.TrimSpace(fromInfo)) {
	case "openlibrary":
		return "OpenLibrary"
	case "goodreads":
		return "GoodReads"
	case "google":
		return "Google"
	case "douban":
		return "Douban"
	case "kobo":
		return "Kobo"
	default:
		return fromInfo
	}
}
