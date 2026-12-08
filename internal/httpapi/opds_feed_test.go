package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func TestOpdsPaginationAndMultiFormat(t *testing.T) {
	e := setupContract(t)
	ctx := context.Background()
	booksDir := t.TempDir()
	epubPath := filepath.Join(booksDir, "dune.epub")
	pdfPath := filepath.Join(booksDir, "dune.pdf")
	writeMinimalEPUB(t, epubPath, "Dune", "Frank Herbert")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4 dune"), 0o644); err != nil {
		t.Fatal(err)
	}

	lib, err := e.s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name:  "OPDS Lib",
		Paths: []model.LibraryPath{{Path: booksDir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	me := e.get("/api/v1/users/me")
	if me.Code != 200 {
		t.Fatalf("me: %d", me.Code)
	}
	var user model.User
	if err := json.Unmarshal(me.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	_ = e.s.Store.SetUserLibraries(ctx, user.ID, []int64{lib.ID})

	bookID, err := e.s.Store.InsertBook(ctx, store.BookInsert{
		LibraryID:  lib.ID,
		Title:      "Dune",
		Authors:    []string{"Frank Herbert"},
		SeriesName: "Dune",
		File: store.FileInsert{
			FileName: "dune.epub", FilePath: epubPath,
			BookType: "EPUB", Extension: "epub", FileSizeKb: 1, FileHash: "epub-hash-dune", IsBook: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	pdfID, err := e.s.Store.AddBookFile(ctx, bookID, store.FileInsert{
		FileName: "dune.pdf", FilePath: pdfPath,
		BookType: "PDF", Extension: "pdf", FileSizeKb: 1, FileHash: "pdf-hash-dune", IsBook: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 2; i <= 55; i++ {
		name := fmt.Sprintf("book-%03d.epub", i)
		p := filepath.Join(booksDir, name)
		writeMinimalEPUB(t, p, "Book", "Author")
		_, err := e.s.Store.InsertBook(ctx, store.BookInsert{
			LibraryID: lib.ID,
			Title:     fmt.Sprintf("Filler %03d", i),
			Authors:   []string{"Author"},
			File: store.FileInsert{
				FileName: name, FilePath: p,
				BookType: "EPUB", Extension: "epub", FileSizeKb: 1, FileHash: "hash-" + name, IsBook: true,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	_ = e.s.Store.PutAppSetting(ctx, "opdsServerEnabled", true)

	rr := e.get("/api/v1/opds/catalog?page=1&size=10")
	if rr.Code != 200 {
		t.Fatalf("catalog page1: %d %s", rr.Code, rr.Body)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<opensearch:totalResults>") {
		t.Fatalf("missing opensearch total: %s", clip(body, 400))
	}
	if !strings.Contains(body, `rel="next"`) {
		t.Fatalf("expected next link: %s", clip(body, 800))
	}
	if !strings.Contains(body, "application/epub+zip") {
		t.Fatalf("expected epub mime: %s", clip(body, 800))
	}

	rr = e.get("/api/v1/opds/catalog?page=2&size=10")
	if rr.Code != 200 {
		t.Fatalf("catalog page2: %d", rr.Code)
	}
	body = rr.Body.String()
	if !strings.Contains(body, `rel="previous"`) || !strings.Contains(body, `rel="first"`) {
		t.Fatalf("expected prev/first: %s", clip(body, 600))
	}

	rr = e.get("/api/v1/opds/catalog?q=Dune&page=1&size=10")
	if rr.Code != 200 {
		t.Fatalf("catalog q: %d %s", rr.Code, rr.Body)
	}
	body = rr.Body.String()
	if !strings.Contains(body, "application/pdf") {
		t.Fatalf("expected pdf acquisition: %s", body)
	}
	if !strings.Contains(body, "fileId=") {
		t.Fatalf("expected fileId in acquisition: %s", body)
	}

	rr = e.get("/api/v1/opds/" + strconv.FormatInt(bookID, 10) + "/download?fileId=" + strconv.FormatInt(pdfID, 10))
	if rr.Code != 200 {
		t.Fatalf("download fileId: %d %s", rr.Code, rr.Body)
	}
	if !strings.Contains(rr.Body.String(), "%PDF") {
		t.Fatalf("expected pdf bytes, got %q", rr.Body.String())
	}

	rr = e.get("/api/v1/opds/authors?page=1&size=5")
	if rr.Code != 200 {
		t.Fatalf("authors: %d %s", rr.Code, rr.Body)
	}
	if !strings.Contains(rr.Body.String(), "opensearch:totalResults") {
		t.Fatalf("authors missing pagination meta")
	}

	rr = e.get("/api/v1/opds/recent?page=1&size=5")
	if rr.Code != 200 {
		t.Fatalf("recent: %d", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "kind=acquisition") {
		t.Fatalf("content-type %q", ct)
	}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
