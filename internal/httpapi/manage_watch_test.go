package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/metadata"
)

func TestMetadataManageConsolidateWritesEPUB(t *testing.T) {
	e := setupContract(t)
	booksDir := filepath.Join(e.s.Cfg.DataDir, "books")
	_ = os.MkdirAll(booksDir, 0o755)
	epubPath := filepath.Join(booksDir, "old-author.epub")
	writeMinimalEPUB(t, epubPath, "Title", "Old Author")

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
		t.Fatal("book not scanned")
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
			"moveFilesToLibraryPattern": false,
			"sidecarSettings": map[string]any{
				"enabled": false, "writeOnUpdate": false, "writeOnScan": false, "includeCoverFile": false,
			},
		},
	}}
	raw, _ = json.Marshal(settings)
	rr = e.do(http.MethodPut, "/api/v1/settings", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 && rr.Code != 204 {
		t.Fatalf("settings: %d %s", rr.Code, rr.Body)
	}

	req := map[string]any{
		"metadataType":  "authors",
		"targetValues":  []string{"New Author"},
		"valuesToMerge": []string{"Old Author"},
	}
	raw, _ = json.Marshal(req)
	rr = e.do(http.MethodPost, "/api/v1/books/metadata/manage/consolidate", bytes.NewReader(raw), "application/json")
	if rr.Code != 204 && rr.Code != 200 {
		t.Fatalf("consolidate: %d %s", rr.Code, rr.Body)
	}

	info, err := metadata.ParseFile(epubPath)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(info.Authors, ",")
	if !strings.Contains(joined, "New Author") {
		t.Fatalf("epub authors not rewritten after consolidate: %+v", info)
	}

	rr = e.get("/api/v1/books/" + strconv.FormatInt(bookID, 10))
	var book map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &book)
	md, _ := book["metadata"].(map[string]any)
	authors, _ := md["authors"].([]any)
	found := false
	for _, a := range authors {
		if a == "New Author" {
			found = true
		}
		if a == "Old Author" {
			t.Fatalf("old author still present: %v", authors)
		}
	}
	if !found {
		t.Fatalf("new author missing in DB metadata: %v", authors)
	}
}

func TestMetadataManageDeleteThenProvidersAndLocks(t *testing.T) {
	e := setupContract(t)

	rr := e.get("/api/v1/metadata/providers")
	if rr.Code != 200 {
		t.Fatalf("providers %d %s", rr.Code, rr.Body)
	}
	var providers []map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &providers); err != nil || len(providers) == 0 {
		t.Fatalf("providers body %s", rr.Body)
	}

	booksDir := filepath.Join(e.s.Cfg.DataDir, "books2")
	_ = os.MkdirAll(booksDir, 0o755)
	writeMinimalEPUB(t, filepath.Join(booksDir, "t.epub"), "T", "A")
	body := map[string]any{
		"name": "L2", "watch": false,
		"paths": []map[string]any{{"path": booksDir}}, "allowedFormats": []string{"EPUB"},
	}
	raw, _ := json.Marshal(body)
	rr = e.do(http.MethodPost, "/api/v1/libraries", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("lib %d %s", rr.Code, rr.Body)
	}
	var bookID int64
	for i := 0; i < 50; i++ {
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

	lockBody := map[string]any{"bookIds": []int64{bookID}, "lock": "LOCK"}
	raw, _ = json.Marshal(lockBody)
	rr = e.do(http.MethodPut, "/api/v1/books/metadata/toggle-all-lock", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 {
		t.Fatalf("toggle-all %d %s", rr.Code, rr.Body)
	}
	fieldBody := map[string]any{
		"bookIds":      []int64{bookID},
		"fieldActions": map[string]string{"titleLocked": "UNLOCK", "thumbnailLocked": "LOCK"},
	}
	raw, _ = json.Marshal(fieldBody)
	rr = e.do(http.MethodPut, "/api/v1/books/metadata/toggle-field-locks", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 {
		t.Fatalf("toggle-field %d %s", rr.Code, rr.Body)
	}
	rr = e.do(http.MethodPost, "/api/v1/books/metadata/recalculate-match-scores", nil, "")
	if rr.Code != 204 {
		t.Fatalf("recalculate %d %s", rr.Code, rr.Body)
	}
}

func TestLibraryWatcherImportsNewFile(t *testing.T) {
	e := setupContract(t)
	booksDir := filepath.Join(e.s.Cfg.DataDir, "watchlib")
	_ = os.MkdirAll(booksDir, 0o755)

	if err := e.s.StartFileWatcher(e.t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.s.StopFileWatcher)

	body := map[string]any{
		"name": "WatchLib", "watch": true,
		"paths":          []map[string]any{{"path": booksDir}},
		"allowedFormats": []string{"EPUB"},
	}
	raw, _ := json.Marshal(body)
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("create library: %d %s", rr.Code, rr.Body)
	}

	// Drop a new file after watcher is registered.
	writeMinimalEPUB(t, filepath.Join(booksDir, "watched.epub"), "Watched", "Author")

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rr = e.get("/api/v1/books/page?page=0&size=20")
		var page map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &page)
		if content, ok := page["content"].([]any); ok {
			for _, item := range content {
				m := item.(map[string]any)
				md, _ := m["metadata"].(map[string]any)
				if md != nil && md["title"] == "Watched" {
					return
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("watcher did not import new file; last=%s", rr.Body)
}
