package kepub

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransformHTML(t *testing.T) {
	src := []byte(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><body>
<p>Hello world. Next sentence!</p>
</body></html>`)
	out, err := TransformHTML(src)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, `class="koboSpan"`) {
		t.Fatalf("missing koboSpan: %s", s)
	}
	if !strings.Contains(s, `id="kobo.`) {
		t.Fatalf("missing id: %s", s)
	}
	if !strings.Contains(s, "Hello world.") || !strings.Contains(s, "Next sentence!") {
		t.Fatalf("lost text: %s", s)
	}
	// idempotent
	out2, err := TransformHTML(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(out2), "koboSpan") != strings.Count(s, "koboSpan") {
		t.Fatal("double wrapped")
	}
}

func TestConvertWritesKepub(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "book.epub")
	if err := writeMiniEPUB(src, "A short chapter. Another line."); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "book.kepub.epub")
	if err := Convert(src, dst); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	foundMime, foundSpan := false, false
	for i, f := range zr.File {
		if f.Name == "mimetype" {
			foundMime = true
			if i != 0 {
				t.Errorf("mimetype should be first, is at %d", i)
			}
			if f.Method != zip.Store {
				t.Errorf("mimetype should be stored, method=%d", f.Method)
			}
		}
		if strings.HasSuffix(f.Name, ".xhtml") {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(rc)
			rc.Close()
			if strings.Contains(buf.String(), "koboSpan") && strings.Contains(buf.String(), "A short chapter.") {
				foundSpan = true
			}
		}
	}
	if !foundMime || !foundSpan {
		t.Fatalf("mime=%v span=%v", foundMime, foundSpan)
	}
}

func writeMiniEPUB(path, chapter string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	mw, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return err
	}
	if _, err := mw.Write([]byte("application/epub+zip")); err != nil {
		return err
	}
	cw, err := zw.Create("META-INF/container.xml")
	if err != nil {
		return err
	}
	_, _ = cw.Write([]byte(`<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	ow, err := zw.Create("OEBPS/content.opf")
	if err != nil {
		return err
	}
	_, _ = ow.Write([]byte(`<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" unique-identifier="id" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">test</dc:identifier><dc:title>Test</dc:title><dc:language>en</dc:language></metadata><manifest><item id="ch" href="ch.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="ch"/></spine></package>`))
	hw, err := zw.Create("OEBPS/ch.xhtml")
	if err != nil {
		return err
	}
	_, _ = hw.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>Test</title></head><body><p>` + chapter + `</p></body></html>`))
	return zw.Close()
}
