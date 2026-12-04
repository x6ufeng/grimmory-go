package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

const (
	opdsDefaultPageSize = 50
	opdsMaxPageSize     = 100
)

var opdsPaginationWhitelist = []string{
	"q", "libraryId", "shelfId", "shelfIds", "magicShelfId", "author", "series",
}

type atomAcq struct {
	Href  string
	Type  string
	Title string
}

type atomEntry struct {
	Title        string
	ID           string
	Link         string
	Cover        string
	Rel          string
	Type         string
	Authors      []string
	Updated      string
	Summary      string
	Acquisitions []atomAcq
}

func opdsPageParams(r *http.Request) (page, size int) {
	page = queryInt(r, "page", 1)
	if page < 1 {
		page = 1
	}
	size = queryInt(r, "size", opdsDefaultPageSize)
	if size < 1 {
		size = opdsDefaultPageSize
	}
	if size > opdsMaxPageSize {
		size = opdsMaxPageSize
	}
	return page, size
}

func paginateSlice[T any](items []T, page, size int) (slice []T, total, totalPages int) {
	total = len(items)
	if size <= 0 {
		size = opdsDefaultPageSize
	}
	totalPages = (total + size - 1) / size
	if totalPages == 0 {
		totalPages = 0
	}
	start := (page - 1) * size
	if start >= total {
		return []T{}, total, totalPages
	}
	end := start + size
	if end > total {
		end = total
	}
	return items[start:end], total, totalPages
}

func opdsFileMime(f model.BookFile) string {
	typ := strings.ToUpper(strings.TrimSpace(f.BookType))
	name := strings.ToLower(f.FileName)
	ext := strings.ToLower(strings.TrimPrefix(f.Extension, "."))
	if ext == "" {
		ext = strings.ToLower(strings.TrimPrefix(filepath.Ext(f.FileName), "."))
	}
	switch typ {
	case "PDF":
		return "application/pdf"
	case "EPUB":
		return "application/epub+zip"
	case "MOBI":
		return "application/x-mobipocket-ebook"
	case "AZW3":
		return "application/vnd.amazon.ebook"
	case "FB2":
		if ext == "zip" || strings.HasSuffix(name, ".fb2.zip") {
			return "application/zip"
		}
		return "application/x-fictionbook+xml"
	case "CBX", "CBZ", "CBR", "CB7":
		arch := strings.ToUpper(f.ArchiveType)
		switch {
		case arch == "RAR" || ext == "cbr" || strings.HasSuffix(name, ".cbr"):
			return "application/vnd.comicbook-rar"
		case arch == "SEVEN_ZIP" || arch == "7Z" || ext == "cb7" || strings.HasSuffix(name, ".cb7"):
			return "application/x-7z-compressed"
		default:
			return "application/vnd.comicbook+zip"
		}
	case "AUDIOBOOK":
		switch {
		case strings.HasSuffix(name, ".mp3") || ext == "mp3":
			return "audio/mpeg"
		case strings.HasSuffix(name, ".opus") || ext == "opus":
			return "audio/opus"
		case strings.HasSuffix(name, ".flac") || ext == "flac":
			return "audio/flac"
		case strings.HasSuffix(name, ".ogg") || ext == "ogg":
			return "audio/ogg"
		default:
			return "audio/mp4"
		}
	}
	switch ext {
	case "pdf":
		return "application/pdf"
	case "epub":
		return "application/epub+zip"
	case "mobi":
		return "application/x-mobipocket-ebook"
	case "azw3":
		return "application/vnd.amazon.ebook"
	case "cbz":
		return "application/vnd.comicbook+zip"
	case "cbr":
		return "application/vnd.comicbook-rar"
	case "mp3":
		return "audio/mpeg"
	}
	return "application/octet-stream"
}

func bookAcquisitionLinks(base string, b model.Book) []atomAcq {
	var out []atomAcq
	add := func(f model.BookFile) {
		if f.ID == 0 {
			return
		}
		title := f.BookType
		if title == "" {
			title = strings.ToUpper(strings.TrimPrefix(filepath.Ext(f.FileName), "."))
		}
		out = append(out, atomAcq{
			Href:  fmt.Sprintf("%s/api/v1/opds/%d/download?fileId=%d", base, b.ID, f.ID),
			Type:  opdsFileMime(f),
			Title: title,
		})
	}
	if b.PrimaryFile != nil {
		add(*b.PrimaryFile)
	}
	for _, f := range b.AlternativeFormats {
		add(f)
	}
	if len(out) == 0 {
		// Fallback without fileId (primary download route still works).
		out = append(out, atomAcq{
			Href: fmt.Sprintf("%s/api/v1/opds/%d/download", base, b.ID),
			Type: "application/octet-stream",
		})
	}
	return out
}

func bookToAtomEntry(base string, b model.Book) atomEntry {
	updated := time.Now().UTC().Format(time.RFC3339)
	if b.AddedOn != nil && *b.AddedOn != "" {
		updated = *b.AddedOn
	}
	var authors []string
	var summary string
	if b.Metadata != nil {
		authors = append([]string{}, b.Metadata.Authors...)
		summary = b.Metadata.Description
	}
	return atomEntry{
		Title:        b.Title,
		ID:           fmt.Sprintf("urn:grimmory:book:%d", b.ID),
		Cover:        fmt.Sprintf("%s/api/v1/opds/%d/cover", base, b.ID),
		Authors:      authors,
		Updated:      updated,
		Summary:      summary,
		Acquisitions: bookAcquisitionLinks(base, b),
	}
}

func (s *Server) writeAtom(w http.ResponseWriter, title string, entries []atomEntry) {
	s.writeAtomFeed(w, title, "urn:grimmory:catalog", entries, false, nil)
}

func (s *Server) writeAtomNav(w http.ResponseWriter, title, id string, entries []atomEntry) {
	s.writeAtomFeed(w, title, id, entries, true, nil)
}

type opdsFeedOpts struct {
	Kind       string // navigation | acquisition
	SelfPath   string // request URI path + rebuilt query with page/size
	Page       int
	Size       int
	Total      int
	TotalPages int
	Request    *http.Request
}

func (s *Server) writeAtomFeed(w http.ResponseWriter, title, id string, entries []atomEntry, nav bool, opts *opdsFeedOpts) {
	kind := "acquisition"
	if nav {
		kind = "navigation"
	}
	if opts != nil && opts.Kind != "" {
		kind = opts.Kind
	}
	mediaType := "application/atom+xml;profile=opds-catalog;kind=" + kind

	var b strings.Builder
	b.WriteString(xmlHeader())
	b.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom" xmlns:dc="http://purl.org/dc/terms/" xmlns:opds="http://opds-spec.org/2010/catalog" xmlns:opensearch="http://a9.com/-/spec/opensearch/1.1/">`)
	b.WriteString("\n  <title>")
	b.WriteString(xmlEscape(title))
	b.WriteString("</title>\n  <id>")
	b.WriteString(xmlEscape(id))
	b.WriteString("</id>\n  <updated>")
	b.WriteString(time.Now().UTC().Format(time.RFC3339))
	b.WriteString("</updated>\n")

	if opts != nil && opts.Total >= 0 && opts.Page > 0 && opts.Size > 0 {
		start := ((opts.Page - 1) * opts.Size) + 1
		if opts.Total == 0 {
			start = 0
		}
		fmt.Fprintf(&b, "  <opensearch:totalResults>%d</opensearch:totalResults>\n", opts.Total)
		fmt.Fprintf(&b, "  <opensearch:startIndex>%d</opensearch:startIndex>\n", start)
		fmt.Fprintf(&b, "  <opensearch:itemsPerPage>%d</opensearch:itemsPerPage>\n", opts.Size)
	}

	selfHref := "/api/v1/opds"
	if opts != nil && opts.SelfPath != "" {
		selfHref = opts.SelfPath
	}
	fmt.Fprintf(&b, `  <link rel="self" href="%s" type="%s"/>`+"\n", xmlEscape(selfHref), xmlEscape(mediaType))
	fmt.Fprintf(&b, `  <link rel="start" href="/api/v1/opds" type="application/atom+xml;profile=opds-catalog;kind=navigation"/>`+"\n")
	b.WriteString(`  <link rel="search" type="application/opensearchdescription+xml" title="Search" href="/api/v1/opds/search.opds"/>` + "\n")

	if opts != nil && opts.Request != nil && opts.Size > 0 {
		appendOpdsPaginationLinks(&b, opts.Request, kind, opts.Page, opts.TotalPages, opts.Size)
	}

	for _, e := range entries {
		b.WriteString("  <entry>\n    <title>")
		b.WriteString(xmlEscape(e.Title))
		b.WriteString("</title>\n    <id>")
		b.WriteString(xmlEscape(e.ID))
		b.WriteString("</id>\n")
		if e.Updated != "" {
			b.WriteString("    <updated>")
			b.WriteString(xmlEscape(e.Updated))
			b.WriteString("</updated>\n")
		}
		for _, a := range e.Authors {
			b.WriteString("    <author><name>")
			b.WriteString(xmlEscape(a))
			b.WriteString("</name></author>\n")
		}
		if e.Summary != "" {
			b.WriteString("    <summary>")
			b.WriteString(xmlEscape(e.Summary))
			b.WriteString("</summary>\n")
		}
		if len(e.Acquisitions) > 0 {
			for _, acq := range e.Acquisitions {
				fmt.Fprintf(&b, `    <link href="%s" rel="http://opds-spec.org/acquisition" type="%s"`, xmlEscape(acq.Href), xmlEscape(acq.Type))
				if acq.Title != "" {
					fmt.Fprintf(&b, ` title="%s"`, xmlEscape(acq.Title))
				}
				b.WriteString("/>\n")
			}
		} else if e.Link != "" {
			rel := e.Rel
			typ := e.Type
			if rel == "" {
				if nav {
					rel = "subsection"
				} else {
					rel = "http://opds-spec.org/acquisition"
				}
			}
			if typ == "" {
				if nav {
					typ = "application/atom+xml;profile=opds-catalog;kind=acquisition"
				} else {
					typ = "application/octet-stream"
				}
			}
			fmt.Fprintf(&b, `    <link href="%s" rel="%s" type="%s"/>`+"\n", xmlEscape(e.Link), xmlEscape(rel), xmlEscape(typ))
		}
		if e.Cover != "" {
			fmt.Fprintf(&b, `    <link href="%s" rel="http://opds-spec.org/image" type="image/jpeg"/>`+"\n", xmlEscape(e.Cover))
			fmt.Fprintf(&b, `    <link href="%s" rel="http://opds-spec.org/image/thumbnail" type="image/jpeg"/>`+"\n", xmlEscape(e.Cover))
		}
		b.WriteString("  </entry>\n")
	}
	b.WriteString("</feed>\n")

	w.Header().Set("Content-Type", "application/atom+xml;profile=opds-catalog;kind="+kind+";charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func xmlHeader() string { return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" }

func xmlEscape(s string) string {
	replacer := strings.NewReplacer(
		`&`, "&amp;",
		`<`, "&lt;",
		`>`, "&gt;",
		`"`, "&quot;",
		`'`, "&apos;",
	)
	return replacer.Replace(s)
}

func appendOpdsPaginationLinks(b *strings.Builder, r *http.Request, kind string, page, totalPages, size int) {
	mediaType := "application/atom+xml;profile=opds-catalog;kind=" + kind
	if totalPages > 0 {
		fmt.Fprintf(b, `  <link rel="first" href="%s" type="%s"/>`+"\n", xmlEscape(buildOpdsPageURL(r, 1, size)), xmlEscape(mediaType))
	}
	if page > 1 {
		fmt.Fprintf(b, `  <link rel="previous" href="%s" type="%s"/>`+"\n", xmlEscape(buildOpdsPageURL(r, page-1, size)), xmlEscape(mediaType))
	}
	if page < totalPages {
		fmt.Fprintf(b, `  <link rel="next" href="%s" type="%s"/>`+"\n", xmlEscape(buildOpdsPageURL(r, page+1, size)), xmlEscape(mediaType))
	}
	if totalPages > 0 {
		fmt.Fprintf(b, `  <link rel="last" href="%s" type="%s"/>`+"\n", xmlEscape(buildOpdsPageURL(r, totalPages, size)), xmlEscape(mediaType))
	}
}

func buildOpdsPageURL(r *http.Request, page, size int) string {
	path := r.URL.Path
	q := url.Values{}
	for _, key := range opdsPaginationWhitelist {
		if v := r.URL.Query().Get(key); v != "" {
			q.Set(key, v)
		}
	}
	q.Set("page", strconv.Itoa(page))
	q.Set("size", strconv.Itoa(size))
	return path + "?" + q.Encode()
}

func opdsSelfURL(r *http.Request, page, size int) string {
	return buildOpdsPageURL(r, page, size)
}
