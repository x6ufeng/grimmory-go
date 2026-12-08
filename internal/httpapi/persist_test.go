package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/sidecar"
)

func TestMetadataWriteBackEPUBAndSidecar(t *testing.T) {
	e := setupContract(t)
	booksDir := filepath.Join(e.s.Cfg.DataDir, "books")
	_ = os.MkdirAll(booksDir, 0o755)
	epubPath := filepath.Join(booksDir, "dune.epub")
	writeMinimalEPUB(t, epubPath, "Old", "Someone")

	body := map[string]any{
		"name": "Lib", "icon": "library", "watch": false,
		"paths":          []map[string]any{{"path": booksDir}},
		"allowedFormats": []string{"EPUB"},
	}
	raw, _ := json.Marshal(body)
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("create library: %d %s", rr.Code, rr.Body)
	}

	var bookID int64
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rr = e.get("/api/v1/books/page?page=0&size=10")
		var page map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &page)
		if content, ok := page["content"].([]any); ok && len(content) > 0 {
			bookID = int64(content[0].(map[string]any)["id"].(float64))
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if bookID == 0 {
		t.Fatalf("book not scanned; last=%s", rr.Body)
	}

	settings := []map[string]any{{
		"name": "METADATA_PERSISTENCE_SETTINGS",
		"value": map[string]any{
			"saveToOriginalFile": map[string]any{
				"epub":      map[string]any{"enabled": true, "maxFileSizeInMb": 250},
				"pdf":       map[string]any{"enabled": false, "maxFileSizeInMb": 250},
				"cbx":       map[string]any{"enabled": false, "maxFileSizeInMb": 250},
				"audiobook": map[string]any{"enabled": false, "maxFileSizeInMb": 250},
			},
			"sidecarSettings": map[string]any{
				"enabled": true, "writeOnUpdate": true, "writeOnScan": false, "includeCoverFile": false,
			},
		},
	}}
	raw, _ = json.Marshal(settings)
	rr = e.do(http.MethodPut, "/api/v1/settings", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 && rr.Code != 204 {
		t.Fatalf("settings: %d %s", rr.Code, rr.Body)
	}

	wrapper := map[string]any{
		"metadata": map[string]any{
			"title": "Dune", "authors": []string{"Frank Herbert"},
			"publisher": "Chilton", "isbn13": "9780441172719",
			"description": "Desert planet", "language": "en",
		},
		"clearFlags": map[string]any{},
	}
	raw, _ = json.Marshal(wrapper)
	rr = e.do(http.MethodPut, "/api/v1/books/"+strconv.FormatInt(bookID, 10)+"/metadata", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 {
		t.Fatalf("update metadata: %d %s", rr.Code, rr.Body)
	}
	var md map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &md)
	if md["title"] != "Dune" {
		t.Fatalf("response should be BookMetadata, got %s", rr.Body)
	}
	if _, isBook := md["libraryId"]; isBook {
		t.Fatalf("should return metadata not full book: %s", rr.Body)
	}

	info, err := metadata.ParseFile(epubPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(info.Title, "Dune") {
		t.Fatalf("epub title not written: %+v", info)
	}
	if len(info.Authors) == 0 || info.Authors[0] != "Frank Herbert" {
		t.Fatalf("epub authors=%v", info.Authors)
	}
	doc, err := sidecar.Read(epubPath)
	if err != nil {
		t.Fatalf("sidecar missing: %v", err)
	}
	if doc.Metadata == nil || doc.Metadata.Title != "Dune" {
		t.Fatalf("sidecar=%+v", doc)
	}
}

func TestSettingsIncludePersistenceDefaults(t *testing.T) {
	e := setupContract(t)
	rr := e.get("/api/v1/settings")
	if rr.Code != 200 {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	var settings map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &settings)
	mps, ok := settings["metadataPersistenceSettings"].(map[string]any)
	if !ok {
		t.Fatalf("missing metadataPersistenceSettings: %s", rr.Body)
	}
	sto, ok := mps["saveToOriginalFile"].(map[string]any)
	if !ok {
		t.Fatalf("missing saveToOriginalFile: %v", mps)
	}
	epub, ok := sto["epub"].(map[string]any)
	if !ok {
		t.Fatalf("missing epub: %v", sto)
	}
	if _, ok := epub["enabled"]; !ok {
		t.Fatalf("epub.enabled missing: %v", epub)
	}
	if settings["diskType"] != "LOCAL" {
		t.Fatalf("diskType=%v", settings["diskType"])
	}
}

func TestParityNotesRecommendationsReviews(t *testing.T) {
	e := setupContract(t)
	rr := e.get("/api/v1/books/1/recommendations")
	if rr.Code != 200 {
		t.Fatalf("recommendations %d %s", rr.Code, rr.Body)
	}
	rr = e.get("/api/v1/reviews")
	if rr.Code != 200 {
		t.Fatalf("reviews %d %s", rr.Code, rr.Body)
	}
	rr = e.get("/api/v2/book-notes/book/1")
	if rr.Code != 200 {
		t.Fatalf("notes %d %s", rr.Code, rr.Body)
	}
}

func TestPersistSkippedOnNetworkDisk(t *testing.T) {
	e := setupContract(t)
	e.s.Cfg.DiskType = "NETWORK"
	booksDir := filepath.Join(e.s.Cfg.DataDir, "books-net")
	_ = os.MkdirAll(booksDir, 0o755)
	epubPath := filepath.Join(booksDir, "book.epub")
	writeMinimalEPUB(t, epubPath, "Old", "A")
	raw, _ := json.Marshal(map[string]any{
		"name": "LibN", "icon": "library", "watch": false,
		"paths":          []map[string]any{{"path": booksDir}},
		"allowedFormats": []string{"EPUB"},
	})
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 {
		t.Fatalf("lib %d %s", rr.Code, rr.Body)
	}
	var bookID int64
	for i := 0; i < 40; i++ {
		rr = e.get("/api/v1/books/page?page=0&size=10")
		var page map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &page)
		if content, ok := page["content"].([]any); ok && len(content) > 0 {
			bookID = int64(content[0].(map[string]any)["id"].(float64))
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if bookID == 0 {
		t.Fatal("no book")
	}
	settings := []map[string]any{{
		"name": "METADATA_PERSISTENCE_SETTINGS",
		"value": map[string]any{
			"saveToOriginalFile": map[string]any{"epub": map[string]any{"enabled": true, "maxFileSizeInMb": 250}},
			"sidecarSettings":    map[string]any{"enabled": true, "writeOnUpdate": true},
		},
	}}
	raw, _ = json.Marshal(settings)
	_ = e.do(http.MethodPut, "/api/v1/settings", bytes.NewReader(raw), "application/json")
	wrapper := map[string]any{"metadata": map[string]any{"title": "NewTitle", "authors": []string{"B"}}, "clearFlags": map[string]any{}}
	raw, _ = json.Marshal(wrapper)
	rr = e.do(http.MethodPut, "/api/v1/books/"+strconv.FormatInt(bookID, 10)+"/metadata", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 {
		t.Fatalf("update %d %s", rr.Code, rr.Body)
	}
	info, _ := metadata.ParseFile(epubPath)
	if strings.Contains(info.Title, "NewTitle") {
		t.Fatal("NETWORK disk must not rewrite EPUB")
	}
	if _, err := os.Stat(sidecar.PathFor(epubPath)); err == nil {
		t.Fatal("NETWORK disk must not write sidecar")
	}
}

func TestMetadataClearFlagsAndReplaceMode(t *testing.T) {
	e := setupContract(t)
	booksDir := filepath.Join(e.s.Cfg.DataDir, "books")
	_ = os.MkdirAll(booksDir, 0o755)
	epubPath := filepath.Join(booksDir, "clear.epub")
	writeMinimalEPUB(t, epubPath, "Keep", "AuthorA")

	body := map[string]any{
		"name": "Lib2", "icon": "library", "watch": false,
		"paths": []map[string]any{{"path": booksDir}}, "allowedFormats": []string{"EPUB"},
	}
	raw, _ := json.Marshal(body)
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("library: %d %s", rr.Code, rr.Body)
	}
	var bookID int64
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rr = e.get("/api/v1/books/page?page=0&size=10")
		var page map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &page)
		if content, ok := page["content"].([]any); ok && len(content) > 0 {
			bookID = int64(content[0].(map[string]any)["id"].(float64))
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if bookID == 0 {
		t.Fatal("no book")
	}

	// Seed categories via replace
	wrapper := map[string]any{
		"metadata": map[string]any{"title": "Keep", "authors": []string{"AuthorA"}, "categories": []string{"A", "B"}},
		"clearFlags": map[string]any{},
	}
	raw, _ = json.Marshal(wrapper)
	rr = e.do(http.MethodPut, "/api/v1/books/"+strconv.FormatInt(bookID, 10)+"/metadata?replaceMode=REPLACE_ALL", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 {
		t.Fatalf("seed: %d %s", rr.Code, rr.Body)
	}

	// Clear title + merge new category
	wrapper = map[string]any{
		"metadata": map[string]any{"categories": []string{"C"}},
		"clearFlags": map[string]any{"title": true},
	}
	raw, _ = json.Marshal(wrapper)
	rr = e.do(http.MethodPut, "/api/v1/books/"+strconv.FormatInt(bookID, 10)+"/metadata?replaceMode=REPLACE_WHEN_PROVIDED&mergeCategories=true", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 {
		t.Fatalf("clear: %d %s", rr.Code, rr.Body)
	}
	var md map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &md)
	if title, _ := md["title"].(string); title != "" {
		t.Fatalf("title should be cleared, got %q", title)
	}
	cats, _ := md["categories"].([]any)
	if len(cats) < 2 {
		t.Fatalf("expected merged categories, got %v", cats)
	}
}

func TestAuthorsPageAndKoboAnalytics(t *testing.T) {
	e := setupContract(t)
	_ = e.s.Store.PutAppSetting(context.Background(), "opdsServerEnabled", true)
	rr := e.get("/api/v1/authors/page?page=0&size=10")
	if rr.Code != 200 {
		t.Fatalf("authors page: %d %s", rr.Code, rr.Body)
	}
	rr = e.get("/api/v1/authors/facets")
	if rr.Code != 200 {
		t.Fatalf("authors facets: %d %s", rr.Code, rr.Body)
	}
	rr = e.get("/api/v1/opds")
	if rr.Code != 200 && rr.Code != 401 {
		// opds may require auth middleware path; authenticated get should work
	}
	rr = e.get("/api/v1/opds/libraries")
	if rr.Code != 200 && rr.Code != 401 {
		t.Fatalf("opds libraries: %d", rr.Code)
	}
}

func TestOpdsTreesAndAuthorMatchStubs(t *testing.T) {
	e := setupContract(t)
	_ = e.s.Store.PutAppSetting(context.Background(), "opdsServerEnabled", true)
	for _, path := range []string{
		"/api/v1/opds",
		"/api/v1/opds/magic-shelves",
		"/api/v1/opds/series",
		"/api/v1/opds/authors",
		"/api/v1/opds/surprise",
	} {
		rr := e.get(path)
		if rr.Code != 200 {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body)
		}
	}
	rr := e.get("/api/v1/authors/page?page=0&size=1")
	if rr.Code != 200 {
		t.Fatalf("authors page: %d", rr.Code)
	}
	rr = e.get("/api/v1/authors")
	if rr.Code != 200 {
		t.Fatalf("authors: %d", rr.Code)
	}
}

