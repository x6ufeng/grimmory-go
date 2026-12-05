package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func TestKoboShelfCreatedWhenSyncEnabled(t *testing.T) {
	s, h, token := setupAdmin(t)

	// GET while sync defaults on must create the system Kobo shelf.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/kobo-settings", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("kobo-settings %d %s", rr.Code, rr.Body)
	}
	var st model.KoboSyncSettings
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.SyncEnabled {
		t.Fatal("expected sync enabled by default")
	}
	if st.ShelfID == nil {
		t.Fatal("expected shelf_id after GET")
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/shelves", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("shelves %d %s", rr.Code, rr.Body)
	}
	var shelves []model.Shelf
	if err := json.Unmarshal(rr.Body.Bytes(), &shelves); err != nil {
		t.Fatal(err)
	}
	var kobo *model.Shelf
	for i := range shelves {
		if shelves[i].Name == "Kobo" {
			kobo = &shelves[i]
			break
		}
	}
	if kobo == nil {
		t.Fatalf("Kobo shelf missing from list: %+v", shelves)
	}
	if kobo.Icon != "pi pi-tablet" {
		t.Fatalf("icon %q", kobo.Icon)
	}

	// Disable sync deletes the shelf.
	body := `{"token":"` + st.Token + `","syncEnabled":false,"autoAddToShelf":false}`
	req = httptest.NewRequest(http.MethodPut, "/api/v1/kobo-settings", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("disable %d %s", rr.Code, rr.Body)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/shelves", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	_ = json.Unmarshal(rr.Body.Bytes(), &shelves)
	for _, sh := range shelves {
		if sh.Name == "Kobo" {
			t.Fatal("Kobo shelf should be deleted when sync is off")
		}
	}

	// Re-enable recreates it.
	body = `{"token":"` + st.Token + `","syncEnabled":true,"autoAddToShelf":false}`
	req = httptest.NewRequest(http.MethodPut, "/api/v1/kobo-settings", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("enable %d %s", rr.Code, rr.Body)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/shelves", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	_ = json.Unmarshal(rr.Body.Bytes(), &shelves)
	found := false
	for _, sh := range shelves {
		if sh.Name == "Kobo" && sh.Icon == "pi pi-tablet" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Kobo shelf not recreated: %+v", shelves)
	}

	_ = s // keep server for clarity
}

func TestKoboLibrarySyncOnlyShelfBooks(t *testing.T) {
	s, h, token := setupAdmin(t)
	ctx := context.Background()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/kobo-settings", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	var st model.KoboSyncSettings
	_ = json.Unmarshal(rr.Body.Bytes(), &st)
	if st.ShelfID == nil || st.Token == "" {
		t.Fatalf("settings %+v", st)
	}

	libDir := t.TempDir()
	lib, err := s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name:  "Lib",
		Paths: []model.LibraryPath{{Path: libDir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	onShelf, err := s.Store.InsertBook(ctx, store.BookInsert{
		LibraryID: lib.ID, Title: "On Shelf", Authors: []string{"A"},
		File: store.FileInsert{FileName: "a.epub", FilePath: filepath.Join(libDir, "a.epub"), BookType: "EPUB", Extension: "epub", FileSizeKb: 1, FileHash: "a", IsBook: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	offShelf, err := s.Store.InsertBook(ctx, store.BookInsert{
		LibraryID: lib.ID, Title: "Off Shelf", Authors: []string{"B"},
		File: store.FileInsert{FileName: "b.epub", FilePath: filepath.Join(libDir, "b.epub"), BookType: "EPUB", Extension: "epub", FileSizeKb: 1, FileHash: "b", IsBook: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.AssignShelves(ctx, []int64{onShelf}, []int64{*st.ShelfID}, false); err != nil {
		t.Fatal(err)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/kobo/"+st.Token+"/v1/library/sync", nil)
	req.Header.Set("Authorization", "Bearer "+token) // may be unused; kobo auth is token path
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("sync %d %s", rr.Code, rr.Body)
	}
	var items []map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 entitlement, got %d: %s", len(items), rr.Body)
	}
	raw, _ := json.Marshal(items)
	if !bytes.Contains(raw, []byte(`"On Shelf"`)) {
		t.Fatalf("missing on-shelf book: %s", raw)
	}
	if bytes.Contains(raw, []byte(`"Off Shelf"`)) {
		t.Fatalf("off-shelf book should not sync: %s", raw)
	}
	_ = offShelf
}
