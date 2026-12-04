package epubwrite

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/metadata"
)

func writeMinimalEPUB(t *testing.T, path, title, author string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	mw, _ := w.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	_, _ = mw.Write([]byte("application/epub+zip"))
	cw, _ := w.Create("META-INF/container.xml")
	_, _ = cw.Write([]byte(`<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`))
	ow, _ := w.Create("OEBPS/content.opf")
	_, _ = ow.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" xmlns:dc="http://purl.org/dc/elements/1.1/" version="3.0" unique-identifier="uid">
  <metadata>
    <dc:identifier id="uid">urn:uuid:test-1</dc:identifier>
    <dc:title>` + title + `</dc:title>
    <dc:creator>` + author + `</dc:creator>
    <dc:language>en</dc:language>
  </metadata>
  <manifest>
    <item id="ch1" href="chap.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref idref="ch1"/>
  </spine>
</package>`))
	xw, _ := w.Create("OEBPS/chap.xhtml")
	_, _ = xw.Write([]byte(`<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><body><p>hi</p></body></html>`))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestShouldWrite(t *testing.T) {
	if ShouldWrite(false, 250, 1024) {
		t.Fatal("disabled should not write")
	}
	if !ShouldWrite(true, 250, 10*1024*1024) {
		t.Fatal("10MB under 250 should write")
	}
	if ShouldWrite(true, 5, 6*1024*1024) {
		t.Fatal("over max should skip")
	}
}

func TestUpdateFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.epub")
	writeMinimalEPUB(t, path, "Old Title", "Old Author")

	sn := 2.0
	err := UpdateFile(path, Metadata{
		Title: "Dune", Subtitle: "Complete", Authors: []string{"Frank Herbert"},
		Publisher: "Chilton", PublishedDate: "1965-08-01", Language: "en",
		Description: "Sandworms", Categories: []string{"Science Fiction"},
		SeriesName: "Dune", SeriesNumber: &sn, ISBN13: "9780441172719",
		GoogleID: "abc123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("backup should be removed after success: %v", err)
	}
	info, err := metadata.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(info.Title, "Dune") {
		t.Fatalf("title=%q", info.Title)
	}
	if len(info.Authors) == 0 || info.Authors[0] != "Frank Herbert" {
		t.Fatalf("authors=%v", info.Authors)
	}
	if info.Publisher != "Chilton" {
		t.Fatalf("publisher=%q", info.Publisher)
	}
	if info.ISBN13 != "9780441172719" {
		t.Fatalf("isbn=%q", info.ISBN13)
	}
	if info.SeriesName != "Dune" {
		t.Fatalf("series=%q", info.SeriesName)
	}
	opf, err := OPFBytes(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(opf), "urn:uuid:test-1") {
		t.Fatal("uuid identifier should be preserved")
	}
	if !strings.Contains(string(opf), "Science Fiction") {
		t.Fatal("subject missing")
	}
}

func TestUpdateFileRestoresOnFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.epub")
	// Not a zip.
	if err := os.WriteFile(path, []byte("not-an-epub"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := UpdateFile(path, Metadata{Title: "X"})
	if err == nil {
		t.Fatal("expected error")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "not-an-epub" {
		t.Fatalf("original should be restored/kept, got %q", data)
	}
}

func TestUpdateFileEmbedsCover(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.epub")
	writeMinimalEPUB(t, path, "Old", "Auth")
	// Minimal JPEG
	jpeg := []byte{0xff, 0xd8, 0xff, 0xd9}
	err := UpdateFile(path, Metadata{Title: "Covered", Authors: []string{"A"}, CoverJPEG: jpeg})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	foundCover := false
	opfHasMeta := false
	for _, f := range zr.File {
		if strings.HasSuffix(strings.ToLower(f.Name), "cover.jpg") {
			foundCover = true
		}
		if strings.HasSuffix(strings.ToLower(f.Name), ".opf") {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			if strings.Contains(string(b), `name="cover"`) || strings.Contains(string(b), "cover-image") {
				opfHasMeta = true
			}
		}
	}
	if !foundCover {
		t.Fatal("cover.jpg not embedded")
	}
	if !opfHasMeta {
		t.Fatal("opf missing cover meta/manifest")
	}
}
