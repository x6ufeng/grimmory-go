package scan

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/db"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/storage"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func writeTestEPUB(t *testing.T, p, title string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name, content string) {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(content))
	}
	add("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	add("OEBPS/content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>`+title+`</dc:title><dc:creator>Author</dc:creator></metadata><manifest/><spine/></package>`)
	_ = zw.Close()
	_ = f.Close()
}

func setupScanStore(t *testing.T) (*store.Store, storage.Layout) {
	t.Helper()
	dataDir := t.TempDir()
	sqlDB, err := db.Open(filepath.Join(dataDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Migrate(sqlDB); err != nil {
		t.Fatal(err)
	}
	return store.New(sqlDB), storage.Layout{DataDir: dataDir, BookdropDir: filepath.Join(dataDir, "bookdrop")}
}

func TestIsAllowedFormatCaseInsensitive(t *testing.T) {
	if !IsAllowedFormat([]string{"epub", ".PDF"}, "/books/a.EPUB") {
		t.Fatal("expected epub to match")
	}
	if !IsAllowedFormat([]string{"CBX"}, "/books/a.cbr") {
		t.Fatal("expected cbr to match CBX")
	}
	if IsAllowedFormat([]string{"EPUB"}, "/books/a.pdf") {
		t.Fatal("did not expect pdf to match EPUB")
	}
}

func TestScanIgnoreMarkerMultiFormatAndRestore(t *testing.T) {
	ctx := context.Background()
	st, layout := setupScanStore(t)
	libDir := filepath.Join(layout.DataDir, "lib")
	_ = os.MkdirAll(libDir, 0o755)

	// Ignored directory with .ignore marker file.
	ignoredDir := filepath.Join(libDir, "skipme")
	writeTestEPUB(t, filepath.Join(ignoredDir, "hidden.epub"), "Hidden")
	_ = os.WriteFile(filepath.Join(ignoredDir, ".ignore"), []byte(""), 0o644)

	// Multi-format book in same folder with FormatPriority preferring EPUB over PDF.
	bookDir := filepath.Join(libDir, "Dune")
	writeTestEPUB(t, filepath.Join(bookDir, "Dune.epub"), "Dune")
	_ = os.MkdirAll(bookDir, 0o755)
	_ = os.WriteFile(filepath.Join(bookDir, "Dune.pdf"), []byte("%PDF-1.4\n%%EOF\n"), 0o644)

	lib, err := st.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name:             "Main",
		Paths:            []model.LibraryPath{{Path: libDir}},
		AllowedFormats:   []string{"epub", "pdf"},
		FormatPriority:   []string{"EPUB", "PDF"},
		OrganizationMode: "AUTO_DETECT",
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := Library(ctx, st, layout, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Imported != 1 {
		t.Fatalf("expected 1 new book (2 files grouped, hidden ignored), got %+v", res)
	}

	books, _, err := st.ListBooks(ctx, 0, &lib.ID, "", 0, 0, "")
	if err != nil || len(books) != 1 {
		t.Fatalf("books=%d err=%v", len(books), err)
	}
	if books[0].PrimaryFile == nil || books[0].PrimaryFile.BookType != "EPUB" {
		t.Fatalf("expected EPUB primary file, got %+v", books[0].PrimaryFile)
	}
	if len(books[0].AlternativeFormats) != 1 || books[0].AlternativeFormats[0].BookType != "PDF" {
		t.Fatalf("expected PDF alternative format, got %+v", books[0].AlternativeFormats)
	}

	// Soft delete book, then rescan -> file reappears / still present -> restored!
	if err := st.DeleteBooks(ctx, []int64{books[0].ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := Library(ctx, st, layout, lib.ID); err != nil {
		t.Fatal(err)
	}
	booksAfter, _, err := st.ListBooks(ctx, 0, &lib.ID, "", 0, 0, "")
	if err != nil || len(booksAfter) != 1 {
		t.Fatalf("expected soft-deleted book to be restored on rescan, got %d", len(booksAfter))
	}
}
