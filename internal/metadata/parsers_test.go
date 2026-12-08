package metadata

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/pdfwrite"
)

func makeJPEGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 10, 14))
	img.Set(1, 1, color.RGBA{R: 42, G: 74, B: 107, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeMinimalPDF(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	off1 := buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	off2 := buf.Len()
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	off3 := buf.Len()
	buf.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>\nendobj\n")
	xrefOff := buf.Len()
	buf.WriteString("xref\n0 4\n0000000000 65535 f \n")
	buf.WriteString(pad10(off1) + " 00000 n \n")
	buf.WriteString(pad10(off2) + " 00000 n \n")
	buf.WriteString(pad10(off3) + " 00000 n \n")
	buf.WriteString("trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n")
	buf.WriteString(padInt(xrefOff) + "\n%%EOF\n")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pad10(n int) string {
	s := padInt(n)
	for len(s) < 10 {
		s = "0" + s
	}
	return s
}

func padInt(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

func TestParsePDFWithXMP(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sample.pdf")
	writeMinimalPDF(t, p)

	sn := 2.0
	if err := pdfwrite.UpdateFile(p, pdfwrite.Metadata{
		Title:        "Deep PDF",
		Authors:      []string{"Alice", "Bob"},
		Publisher:    "Press",
		Description:  "PDF summary",
		Language:     "en",
		SeriesName:   "Saga",
		SeriesNumber: &sn,
		ISBN13:       "9780123456789",
	}); err != nil {
		t.Fatalf("pdfwrite: %v", err)
	}

	info, err := ParseFile(p)
	if err != nil {
		t.Fatalf("ParseFile pdf: %v", err)
	}
	if info.Title != "Deep PDF" {
		t.Fatalf("title=%q", info.Title)
	}
	if info.PageCount == nil || *info.PageCount != 1 {
		t.Fatalf("pageCount=%v", info.PageCount)
	}
	if len(info.Authors) != 2 || info.Authors[0] != "Alice" {
		t.Fatalf("authors=%v", info.Authors)
	}
	if info.SeriesName != "Saga" || info.SeriesNumber == nil || *info.SeriesNumber != 2 {
		t.Fatalf("series=%q num=%v", info.SeriesName, info.SeriesNumber)
	}
	if info.ISBN13 != "9780123456789" {
		t.Fatalf("isbn13=%q", info.ISBN13)
	}
}

func TestParseMOBIAndCover(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "book.azw3")
	coverJPG := makeJPEGBytes(t)

	// Build EXTH records.
	var exth bytes.Buffer
	addEXTH := func(recType uint32, val []byte) {
		var hdr [8]byte
		binary.BigEndian.PutUint32(hdr[0:4], recType)
		binary.BigEndian.PutUint32(hdr[4:8], uint32(8+len(val)))
		exth.Write(hdr[:])
		exth.Write(val)
	}
	addEXTH(100, []byte("Frank Herbert"))
	addEXTH(101, []byte("Chilton"))
	addEXTH(103, []byte("Spice must flow"))
	addEXTH(104, []byte("9780441172719"))
	addEXTH(105, []byte("Sci-Fi"))
	addEXTH(106, []byte("1965-08-01"))
	addEXTH(113, []byte("B00B7NPRY8"))
	var covOff [4]byte
	binary.BigEndian.PutUint32(covOff[:], 0)
	addEXTH(201, covOff[:])
	addEXTH(503, []byte("Dune"))
	addEXTH(524, []byte("en"))

	var exthBlock bytes.Buffer
	exthBlock.WriteString("EXTH")
	var exthHdr [8]byte
	binary.BigEndian.PutUint32(exthHdr[0:4], uint32(12+exth.Len()))
	binary.BigEndian.PutUint32(exthHdr[4:8], 10)
	exthBlock.Write(exthHdr[:])
	exthBlock.Write(exth.Bytes())

	const mobiHdrLen = 232
	rec0 := make([]byte, 16+mobiHdrLen+exthBlock.Len()+32)
	copy(rec0[16:20], "MOBI")
	binary.BigEndian.PutUint32(rec0[20:24], mobiHdrLen)
	binary.BigEndian.PutUint32(rec0[28:32], 65001)
	binary.BigEndian.PutUint32(rec0[108:112], 1) // firstImageIndex = record 1
	binary.BigEndian.PutUint32(rec0[128:132], 0x40)
	copy(rec0[16+mobiHdrLen:], exthBlock.Bytes())

	// PalmDB header with 2 records (rec0, rec1=cover).
	numRecs := 2
	hdrLen := 78 + numRecs*8
	out := make([]byte, hdrLen)
	copy(out[:32], "DuneFallback")
	binary.BigEndian.PutUint16(out[76:78], uint16(numRecs))
	off0 := uint32(hdrLen)
	off1 := off0 + uint32(len(rec0))
	binary.BigEndian.PutUint32(out[78:82], off0)
	binary.BigEndian.PutUint32(out[86:90], off1)
	out = append(out, rec0...)
	out = append(out, coverJPG...)

	if err := os.WriteFile(p, out, 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := ParseFile(p)
	if err != nil {
		t.Fatalf("ParseFile mobi: %v", err)
	}
	if info.Title != "Dune" || info.Publisher != "Chilton" || info.ISBN13 != "9780441172719" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if len(info.Authors) != 1 || info.Authors[0] != "Frank Herbert" {
		t.Fatalf("authors=%v", info.Authors)
	}
	if info.Asin != "B00B7NPRY8" || info.Language != "en" || info.PublishedDate != "1965-08-01" {
		t.Fatalf("extra=%+v", info)
	}
	if !bytes.Equal(info.Cover, coverJPG) {
		t.Fatalf("cover mismatch len=%d want=%d", len(info.Cover), len(coverJPG))
	}
}

func TestParseCBXNaturalSortAndSubdirComicInfo(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "comic.cbz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	addEntry := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	addEntry("__MACOSX/._page1.jpg", []byte("junk"))
	addEntry("page10.jpg", []byte("TEN"))
	addEntry("page2.jpg", []byte("TWO"))
	addEntry("sub/ComicInfo.xml", []byte(`<ComicInfo><Title>Issue Two</Title><Series>Hero</Series><Number>2</Number><Count>12</Count><Writer>Jane</Writer><Tags>Action, Sci-Fi</Tags></ComicInfo>`))
	_ = zw.Close()
	_ = f.Close()

	info, err := ParseFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "Issue Two" || info.SeriesName != "Hero" || info.SeriesNumber == nil || *info.SeriesNumber != 2 {
		t.Fatalf("info=%+v", info)
	}
	if info.SeriesTotal == nil || *info.SeriesTotal != 12 {
		t.Fatalf("seriesTotal=%v", info.SeriesTotal)
	}
	if info.PageCount == nil || *info.PageCount != 2 {
		t.Fatalf("pageCount=%v", info.PageCount)
	}
	if string(info.Cover) != "TWO" {
		t.Fatalf("expected natural-sorted page2.jpg as cover, got %q", string(info.Cover))
	}
}

func TestParseFB2AndFBZ(t *testing.T) {
	coverJPG := makeJPEGBytes(t)
	b64 := base64.StdEncoding.EncodeToString(coverJPG)
	fb2XML := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
  <description>
    <title-info>
      <genre>sf</genre>
      <author><first-name>Isaac</first-name><last-name>Asimov</last-name></author>
      <book-title>Foundation</book-title>
      <annotation><p>Psychohistory <b>wins</b>.</p></annotation>
      <date value="1951-06-01">1951</date>
      <coverpage><image l:href="#cover.jpg"/></coverpage>
      <lang>en</lang>
      <sequence name="Foundation" number="1"/>
    </title-info>
    <publish-info>
      <publisher>Gnome Press</publisher>
      <isbn>9780553293357</isbn>
    </publish-info>
  </description>
  <binary id="cover.jpg" content-type="image/jpeg">` + b64 + `</binary>
</FictionBook>`

	dir := t.TempDir()
	fb2Path := filepath.Join(dir, "foundation.fb2")
	if err := os.WriteFile(fb2Path, []byte(fb2XML), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := ParseFile(fb2Path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "Foundation" || info.Publisher != "Gnome Press" || info.ISBN13 != "9780553293357" {
		t.Fatalf("info=%+v", info)
	}
	if info.SeriesName != "Foundation" || info.SeriesNumber == nil || *info.SeriesNumber != 1 {
		t.Fatalf("series=%+v", info)
	}
	if !bytes.Equal(info.Cover, coverJPG) {
		t.Fatal("fb2 cover mismatch")
	}

	fbzPath := filepath.Join(dir, "foundation.fbz")
	zf, err := os.Create(fbzPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("book.fb2")
	_, _ = w.Write([]byte(fb2XML))
	_ = zw.Close()
	_ = zf.Close()

	info2, err := ParseFile(fbzPath)
	if err != nil {
		t.Fatal(err)
	}
	if info2.Title != "Foundation" || !bytes.Equal(info2.Cover, coverJPG) {
		t.Fatalf("fbz info=%+v", info2)
	}
}

func TestParseEPUB3CollectionAndSubtitle(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "epub3.epub")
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
	add("OEBPS/content.opf", `<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title id="t1">Main Title</dc:title>
    <dc:title id="t2">Sub Part</dc:title>
    <meta refines="#t2" property="title-type">subtitle</meta>
    <meta property="belongs-to-collection" id="c1">Cosmere</meta>
    <meta refines="#c1" property="group-position">3.5</meta>
  </metadata>
  <manifest/>
  <spine/>
</package>`)
	_ = zw.Close()
	_ = f.Close()

	info, err := ParseFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "Main Title" || info.Subtitle != "Sub Part" {
		t.Fatalf("title=%q subtitle=%q", info.Title, info.Subtitle)
	}
	if info.SeriesName != "Cosmere" || info.SeriesNumber == nil || *info.SeriesNumber != 3.5 {
		t.Fatalf("series=%q num=%v", info.SeriesName, info.SeriesNumber)
	}
}

func TestCutProvidersDoNotFakeGoogle(t *testing.T) {
	for _, prov := range []string{"Hardcover", "Comicvine", "Lubimyczytac", "Ranobedb", "Audible", "AppleBooks", "Amazon"} {
		items, err := SearchWithOptions(context.Background(), "Dune", "Frank Herbert", "", prov, SearchOptions{})
		if err != nil {
			t.Fatalf("%s returned error: %v", prov, err)
		}
		if len(items) != 0 {
			t.Fatalf("%s returned unexpected %d items", prov, len(items))
		}
	}
}
