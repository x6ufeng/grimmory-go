package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func TestAssignShelvesToAssignUnassignReturnsBooks(t *testing.T) {
	s, h, token := setupAdmin(t)
	ctx := context.Background()

	libDir := t.TempDir()
	lib, err := s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name:  "Lib",
		Paths: []model.LibraryPath{{Path: libDir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	bookID, err := s.Store.InsertBook(ctx, store.BookInsert{
		LibraryID: lib.ID, Title: "Shelved Book", Authors: []string{"A"},
		File: store.FileInsert{FileName: "a.epub", FilePath: filepath.Join(libDir, "a.epub"), BookType: "EPUB", Extension: "epub", FileSizeKb: 1, FileHash: "sa1", IsBook: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	shelf, err := s.Store.CreateShelf(ctx, 1, "Kobo", "pi pi-tablet", "lucide")
	if err != nil {
		t.Fatal(err)
	}

	body := fmt.Sprintf(`{"bookIds":[%d],"shelvesToAssign":[%d],"shelvesToUnassign":[]}`, bookID, shelf.ID)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/books/shelves", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("assign %d %s", rr.Code, rr.Body)
	}
	var books []model.Book
	if err := json.Unmarshal(rr.Body.Bytes(), &books); err != nil {
		t.Fatalf("body must be a JSON array: %v %s", err, rr.Body)
	}
	if len(books) != 1 || books[0].ID != bookID {
		t.Fatalf("expected updated book, got %+v", books)
	}
	found := false
	for _, sh := range books[0].Shelves {
		if sh.ID == shelf.ID && sh.Name == "Kobo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("book should list Kobo shelf: %+v", books[0].Shelves)
	}

	body = fmt.Sprintf(`{"bookIds":[%d],"shelvesToAssign":[],"shelvesToUnassign":[%d]}`, bookID, shelf.ID)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/books/shelves", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("unassign %d %s", rr.Code, rr.Body)
	}
	books = nil
	if err := json.Unmarshal(rr.Body.Bytes(), &books); err != nil {
		t.Fatalf("unassign body: %v %s", err, rr.Body)
	}
	if len(books) != 1 {
		t.Fatalf("expected 1 book, got %+v", books)
	}
	for _, sh := range books[0].Shelves {
		if sh.ID == shelf.ID {
			t.Fatalf("shelf should be unassigned: %+v", books[0].Shelves)
		}
	}

	// Empty book list still returns [] not null / 204.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/books/shelves", bytes.NewBufferString(`{"bookIds":[],"shelvesToAssign":[],"shelvesToUnassign":[]}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("empty %d %s", rr.Code, rr.Body)
	}
	if rr.Body.String() == "null\n" || rr.Code == http.StatusNoContent {
		t.Fatalf("must return 200 [], got %d %q", rr.Code, rr.Body)
	}
	var empty []model.Book
	if err := json.Unmarshal(rr.Body.Bytes(), &empty); err != nil {
		t.Fatal(err)
	}
	if empty == nil {
		t.Fatal("empty body decoded as null")
	}
}
