package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

type contractEnv struct {
	t     *testing.T
	s     *Server
	h     http.Handler
	token string
}

func setupContract(t *testing.T) *contractEnv {
	t.Helper()
	s := testServer(t)
	h := s.Handler()
	body := `{"username":"admin","email":"a@example.com","name":"Admin","password":"password1"}`
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewBufferString(body)))
	if rr.Code != 200 {
		t.Fatalf("setup %d %s", rr.Code, rr.Body)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"password1"}`)))
	if rr.Code != 200 {
		t.Fatalf("login %d %s", rr.Code, rr.Body)
	}
	var tok model.AccessTokenDto
	if err := json.Unmarshal(rr.Body.Bytes(), &tok); err != nil {
		t.Fatal(err)
	}
	return &contractEnv{t: t, s: s, h: h, token: tok.AccessToken}
}

func (e *contractEnv) do(method, path string, body io.Reader, contentType string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Authorization", "Bearer "+e.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	return rr
}

func (e *contractEnv) get(path string) *httptest.ResponseRecorder {
	return e.do(http.MethodGet, path, nil, "")
}

func writeMinimalEPUB(t *testing.T, path, title, author string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w, _ := zw.Create("mimetype")
	_, _ = w.Write([]byte("application/epub+zip"))
	w, _ = zw.Create("META-INF/container.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	w, _ = zw.Create("OEBPS/content.opf")
	_, _ = w.Write([]byte(`<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>` + title + `</dc:title>
    <dc:creator>` + author + `</dc:creator>
    <dc:language>en</dc:language>
  </metadata>
  <manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest>
  <spine><itemref idref="nav"/></spine>
</package>`))
	w, _ = zw.Create("OEBPS/nav.xhtml")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><body><p>` + title + `</p></body></html>`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func parseBrowsePage(t *testing.T, rr *httptest.ResponseRecorder) model.BrowsePage[map[string]any] {
	t.Helper()
	if rr.Code != 200 {
		t.Fatalf("books/page %d %s", rr.Code, rr.Body)
	}
	var raw map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["content"]; !ok {
		t.Fatalf("missing content: %s", rr.Body)
	}
	page, ok := raw["page"].(map[string]any)
	if !ok {
		t.Fatalf("missing page object: %s", rr.Body)
	}
	for _, k := range []string{"number", "size", "totalElements", "totalPages", "cursor"} {
		if _, ok := page[k]; !ok {
			t.Fatalf("page missing %s: %s", k, rr.Body)
		}
	}
	links, ok := raw["links"].([]any)
	if !ok {
		t.Fatalf("missing links array: %s", rr.Body)
	}
	// This is the original bug: Angular does response.links.map(...)
	if links == nil {
		t.Fatal("links is null")
	}
	var out model.BrowsePage[map[string]any]
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Content == nil {
		t.Fatal("content is null")
	}
	return out
}

func TestBooksPageEmptyLibraryIsParseable(t *testing.T) {
	e := setupContract(t)
	rr := e.get("/api/v1/books/page?sort=title&size=60")
	page := parseBrowsePage(t, rr)
	if len(page.Content) != 0 {
		t.Fatalf("expected empty content, got %d", len(page.Content))
	}
	if page.Page.TotalElements != 0 || page.Page.Size != 60 {
		t.Fatalf("page meta %+v", page.Page)
	}
	if len(page.Links) == 0 {
		t.Fatal("expected at least a self link")
	}
}

func TestBooksPageQueryFacetSortAndCursor(t *testing.T) {
	e := setupContract(t)
	booksDir := t.TempDir()
	writeMinimalEPUB(t, filepath.Join(booksDir, "dune.epub"), "Dune", "Frank Herbert")
	writeMinimalEPUB(t, filepath.Join(booksDir, "foundation.epub"), "Foundation", "Isaac Asimov")

	create := `{"name":"Main","paths":[{"path":"` + filepath.ToSlash(booksDir) + `"}]}`
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewBufferString(create), "application/json")
	if rr.Code != 200 {
		t.Fatalf("create lib %d %s", rr.Code, rr.Body)
	}
	var lib model.Library
	if err := json.Unmarshal(rr.Body.Bytes(), &lib); err != nil || lib.ID == 0 {
		t.Fatalf("lib %s err=%v", rr.Body, err)
	}

	// POST /libraries already kicks off scan.Library. Wait for it instead of
	// scanning again; concurrent scans can race the hash/path uniqueness check.
	facet := url.QueryEscape("+library:" + itoaTest(lib.ID))
	var page model.BrowsePage[map[string]any]
	deadline := time.Now().Add(5 * time.Second)
	for {
		rr = e.get("/api/v1/books/page?facet=" + facet + "&sort=title&size=60")
		page = parseBrowsePage(t, rr)
		if page.Page.TotalElements == 2 && len(page.Content) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("want 2 books after scan, got total=%d content=%d body=%s", page.Page.TotalElements, len(page.Content), rr.Body)
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, b := range page.Content {
		if _, ok := b["id"]; !ok {
			t.Fatalf("book missing id: %v", b)
		}
		if b["libraryId"] == nil {
			t.Fatalf("book missing libraryId: %v", b)
		}
		if b["libraryName"] != "Main" {
			t.Fatalf("libraryName %v", b["libraryName"])
		}
		if b["metadata"] == nil {
			t.Fatalf("book missing metadata: %v", b)
		}
	}
	titles := []string{bookTitle(page.Content[0]), bookTitle(page.Content[1])}
	if titles[0] != "Dune" || titles[1] != "Foundation" {
		t.Fatalf("sort by title got %v", titles)
	}

	// query= uses the same param the Angular browse service sends
	rr = e.get("/api/v1/books/page?query=Dune&sort=title&size=60")
	page = parseBrowsePage(t, rr)
	if page.Page.TotalElements != 1 || bookTitle(page.Content[0]) != "Dune" {
		t.Fatalf("query=Dune got %+v %s", page, rr.Body)
	}

	// Dashboard-style recently added / discover requests must also parse.
	rr = e.get("/api/v1/books/page?sort=-addedOn&size=24")
	page = parseBrowsePage(t, rr)
	if page.Page.TotalElements != 2 {
		t.Fatalf("addedOn desc got %d", page.Page.TotalElements)
	}
	rr = e.get("/api/v1/books/page?facet=read_status:READING&facet=read_status:RE_READING&facet=read_status:PAUSED&facet=file_type:EPUB&facet=file_type:PDF&sort=-lastReadTime&size=48")
	page = parseBrowsePage(t, rr)
	if len(page.Content) != 0 {
		t.Fatalf("continue-reading should be empty, got %d", len(page.Content))
	}

	// Cursor pagination
	rr = e.get("/api/v1/books/page?sort=title&size=1")
	page = parseBrowsePage(t, rr)
	if len(page.Content) != 1 || bookTitle(page.Content[0]) != "Dune" {
		t.Fatalf("first page %v", page.Content)
	}
	var next string
	for _, l := range page.Links {
		if relHas(l.Rel, "next") {
			next = l.Href
		}
	}
	if next == "" || !strings.HasPrefix(next, "/api/v1/books/page") {
		t.Fatalf("missing next href in %+v", page.Links)
	}
	rr = e.get(next)
	page = parseBrowsePage(t, rr)
	if len(page.Content) != 1 || bookTitle(page.Content[0]) != "Foundation" {
		t.Fatalf("second page %v body=%s", page.Content, rr.Body)
	}
}

func TestBookFacetsIndex(t *testing.T) {
	e := setupContract(t)
	rr := e.get("/api/v1/books/facets")
	if rr.Code != 200 {
		t.Fatalf("facets %d %s", rr.Code, rr.Body)
	}
	var raw map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["links"].([]any); !ok {
		t.Fatalf("facets missing links: %s", rr.Body)
	}
	facets, ok := raw["facets"].([]any)
	if !ok || len(facets) == 0 {
		t.Fatalf("facets missing groups: %s", rr.Body)
	}
	var hasSort bool
	for _, g := range facets {
		m := g.(map[string]any)["metadata"].(map[string]any)
		if m["rel"] == "sort" {
			hasSort = true
			links := g.(map[string]any)["links"].([]any)
			var sawTitle, sawTitleDesc bool
			for _, l := range links {
				v, _ := l.(map[string]any)["value"].(string)
				if v == "title" {
					sawTitle = true
				}
				if v == "-title" {
					sawTitleDesc = true
				}
			}
			if !sawTitle || !sawTitleDesc {
				t.Fatalf("sort tokens missing title/-title: %s", rr.Body)
			}
		}
	}
	if !hasSort {
		t.Fatal("facet index missing sort group")
	}

	rr = e.get("/api/v1/books/facets/author?size=20")
	if rr.Code != 200 {
		t.Fatalf("facet page %d %s", rr.Code, rr.Body)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	groups, _ := raw["facets"].([]any)
	if len(groups) != 1 {
		t.Fatalf("expected one facet group, got %s", rr.Body)
	}
}

func TestSettingsDiskTypeAndKoboRoundTrip(t *testing.T) {
	e := setupContract(t)
	rr := e.get("/api/v1/settings")
	if rr.Code != 200 {
		t.Fatalf("settings %d %s", rr.Code, rr.Body)
	}
	var settings map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if settings["diskType"] != "LOCAL" {
		t.Fatalf("diskType=%v want LOCAL; body=%s", settings["diskType"], rr.Body)
	}
	mps, ok := settings["metadataProviderSettings"].(map[string]any)
	if !ok {
		t.Fatalf("missing metadataProviderSettings: %s", rr.Body)
	}
	kobo, ok := mps["kobo"].(map[string]any)
	if !ok {
		t.Fatalf("missing kobo defaults: %s", rr.Body)
	}
	if kobo["store"] != "us/en" {
		t.Fatalf("default kobo store %v", kobo["store"])
	}

	payload := `[{"name":"METADATA_PROVIDER_SETTINGS","value":{"kobo":{"enabled":true,"store":"tw/zh"},"google":{"enabled":true}}}]`
	rr = e.do(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(payload), "application/json")
	if rr.Code != 204 && rr.Code != 200 {
		t.Fatalf("put settings %d %s", rr.Code, rr.Body)
	}
	rr = e.get("/api/v1/settings")
	if err := json.Unmarshal(rr.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if settings["diskType"] != "LOCAL" {
		t.Fatalf("diskType lost after put: %v", settings["diskType"])
	}
	mps = settings["metadataProviderSettings"].(map[string]any)
	kobo = mps["kobo"].(map[string]any)
	if kobo["enabled"] != true || kobo["store"] != "tw/zh" {
		t.Fatalf("kobo not persisted: %v body=%s", kobo, rr.Body)
	}
	if e.s.koboStore(context.Background()) != "tw/zh" {
		t.Fatalf("koboStore=%s", e.s.koboStore(context.Background()))
	}
}

func TestCustomFontsFreshInstall(t *testing.T) {
	e := setupContract(t)
	rr := e.get("/api/v1/custom-fonts")
	if rr.Code != 200 {
		t.Fatalf("fonts %d %s", rr.Code, rr.Body)
	}
	var fonts []model.CustomFont
	if err := json.Unmarshal(rr.Body.Bytes(), &fonts); err != nil {
		t.Fatal(err)
	}
	if fonts == nil || len(fonts) != 0 {
		t.Fatalf("expected empty array, got %s", rr.Body)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "Demo.ttf")
	if err != nil {
		t.Fatal(err)
	}
	// A tiny, invalid TTF is enough to exercise the upload route; the reader
	// never has to parse the bytes in this test.
	_, _ = fw.Write([]byte("not-a-real-font"))
	_ = mw.WriteField("fontName", "Demo Font")
	mw.Close()
	rr = e.do(http.MethodPost, "/api/v1/custom-fonts/upload", &buf, mw.FormDataContentType())
	if rr.Code != 200 {
		t.Fatalf("upload %d %s", rr.Code, rr.Body)
	}
	var font model.CustomFont
	if err := json.Unmarshal(rr.Body.Bytes(), &font); err != nil || font.ID == 0 || font.FontName != "Demo Font" || font.Format != "TTF" {
		t.Fatalf("upload body %s err=%v", rr.Body, err)
	}

	rr = e.get("/api/v1/custom-fonts")
	if err := json.Unmarshal(rr.Body.Bytes(), &fonts); err != nil || len(fonts) != 1 {
		t.Fatalf("list after upload %s", rr.Body)
	}
	rr = e.get("/api/v1/custom-fonts/" + itoaTest(font.ID) + "/file")
	if rr.Code != 200 {
		t.Fatalf("file %d %s", rr.Code, rr.Body)
	}
	rr = e.do(http.MethodDelete, "/api/v1/custom-fonts/"+itoaTest(font.ID), nil, "")
	if rr.Code != 200 {
		t.Fatalf("delete %d %s", rr.Code, rr.Body)
	}
	rr = e.get("/api/v1/custom-fonts")
	if err := json.Unmarshal(rr.Body.Bytes(), &fonts); err != nil || len(fonts) != 0 {
		t.Fatalf("list after delete %s", rr.Body)
	}
}

func TestDiskTypeNetworkFromEnv(t *testing.T) {
	e := setupContract(t)
	e.s.Cfg.DiskType = "NETWORK"
	rr := e.get("/api/v1/settings")
	var settings map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &settings)
	if settings["diskType"] != "NETWORK" {
		t.Fatalf("diskType=%v", settings["diskType"])
	}
}

func bookTitle(b map[string]any) string {
	if t, ok := b["title"].(string); ok && t != "" {
		return t
	}
	if md, ok := b["metadata"].(map[string]any); ok {
		if t, ok := md["title"].(string); ok {
			return t
		}
	}
	return ""
}

func relHas(rel any, want string) bool {
	switch v := rel.(type) {
	case string:
		return v == want
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}

func itoaTest(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestMoodFacetPageAndFilter(t *testing.T) {
	e := setupContract(t)
	booksDir := t.TempDir()
	writeMinimalEPUB(t, filepath.Join(booksDir, "mood.epub"), "Mood Book", "Author A")
	create := `{"name":"MoodLib","paths":[{"path":"` + filepath.ToSlash(booksDir) + `"}]}`
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewBufferString(create), "application/json")
	if rr.Code != 200 {
		t.Fatalf("create lib %d %s", rr.Code, rr.Body)
	}
	var lib model.Library
	if err := json.Unmarshal(rr.Body.Bytes(), &lib); err != nil || lib.ID == 0 {
		t.Fatalf("lib %s", rr.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	var books []model.Book
	for time.Now().Before(deadline) {
		var err error
		books, _, err = e.s.Store.ListBooks(context.Background(), 0, &lib.ID, "", 0, 50, "title")
		if err == nil && len(books) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(books) == 0 {
		t.Fatal("scan did not import mood book")
	}
	md := model.BookMetadata{Title: "Mood Book", Authors: []string{"Author A"}, Moods: []string{"Hopeful", "Dark"}}
	if err := e.s.Store.ReplaceMetadata(context.Background(), books[0].ID, md, true); err != nil {
		t.Fatal(err)
	}

	rr = e.get("/api/v1/books/facets/mood?size=50")
	if rr.Code != 200 {
		t.Fatalf("mood facet %d %s", rr.Code, rr.Body)
	}
	var raw map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	groups, _ := raw["facets"].([]any)
	if len(groups) == 0 {
		t.Fatalf("no mood group: %s", rr.Body)
	}
	links, _ := groups[0].(map[string]any)["links"].([]any)
	vals := map[string]bool{}
	for _, l := range links {
		if v, ok := l.(map[string]any)["value"].(string); ok {
			vals[v] = true
		}
	}
	if !vals["Hopeful"] || !vals["Dark"] {
		t.Fatalf("mood values missing in %v body=%s", vals, rr.Body)
	}

	rr = e.get("/api/v1/books/page?facet=mood:Hopeful&size=20")
	page := parseBrowsePage(t, rr)
	if page.Page.TotalElements < 1 {
		t.Fatalf("mood filter empty: %s", rr.Body)
	}

	// match-all moods: book has both Hopeful and Dark
	rr = e.get("/api/v1/books/page?facet=%2Bmood:Hopeful&facet=%2Bmood:Dark&size=20")
	page = parseBrowsePage(t, rr)
	if page.Page.TotalElements < 1 {
		t.Fatalf("mood matchAll empty: %s", rr.Body)
	}
}
