package metadata

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestParseEPUB(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.epub")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("mimetype")
	_, _ = w.Write([]byte("application/epub+zip"))
	w, _ = zw.Create("META-INF/container.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	w, _ = zw.Create("OEBPS/content.opf")
	_, _ = w.Write([]byte(`<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>The Go Programming Language</dc:title>
    <dc:creator>Alan A. A. Donovan</dc:creator>
    <dc:creator>Brian W. Kernighan</dc:creator>
    <dc:publisher>Addison-Wesley</dc:publisher>
    <dc:language>en</dc:language>
    <dc:identifier opf:scheme="ISBN">9780134190440</dc:identifier>
    <dc:description>A book about Go.</dc:description>
  </metadata>
  <manifest></manifest>
  <spine></spine>
</package>`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	info, err := ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "The Go Programming Language" {
		t.Errorf("title %q", info.Title)
	}
	if info.Publisher != "Addison-Wesley" {
		t.Errorf("publisher %q", info.Publisher)
	}
	if info.ISBN13 != "9780134190440" {
		t.Errorf("isbn %q", info.ISBN13)
	}
	if len(info.Authors) != 2 {
		t.Errorf("authors %+v", info.Authors)
	}
}

func TestParseEPUBCoverEncodedHref(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "encoded.epub")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("META-INF/container.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	w, _ = zw.Create("OEBPS/content.opf")
	_, _ = w.Write([]byte(`<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Encoded Cover</dc:title>
    <meta name="cover" content="cover-img"/>
  </metadata>
  <manifest>
    <item id="cover-img" href="Images/cover%20image.jpg" media-type="image/jpeg"/>
    <item id="css" href="style.css" media-type="text/css"/>
  </manifest>
  <spine/>
</package>`))
	w, _ = zw.Create("OEBPS/Images/cover image.jpg")
	_, _ = w.Write([]byte("fake-jpeg-bytes"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	info, err := ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(info.Cover) != "fake-jpeg-bytes" {
		t.Errorf("cover not extracted, got %d bytes", len(info.Cover))
	}
}

func TestParseEPUBCoverGuideReference(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "guide.epub")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("META-INF/container.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	w, _ = zw.Create("content.opf")
	_, _ = w.Write([]byte(`<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Guide Cover</dc:title>
  </metadata>
  <manifest>
    <item id="img1" href="cover.jpg" media-type="image/jpeg"/>
  </manifest>
  <spine/>
  <guide>
    <reference type="cover" title="Cover" href="cover.jpg"/>
  </guide>
</package>`))
	w, _ = zw.Create("cover.jpg")
	_, _ = w.Write([]byte("guide-cover"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	info, err := ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(info.Cover) != "guide-cover" {
		t.Errorf("cover not extracted via guide, got %d bytes", len(info.Cover))
	}
}

func TestTitleFromUnknownFormat(t *testing.T) {
	info, err := ParseFile("/books/Some File Name.djvu")
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "Some File Name" {
		t.Errorf("got %q", info.Title)
	}
}
