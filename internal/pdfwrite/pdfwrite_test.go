package pdfwrite

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func writeMinimalPDF(t *testing.T, path string) {
	t.Helper()
	imgPath := filepath.Join(t.TempDir(), "p.jpg")
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 200, B: 200, A: 255})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := api.ImportImagesFile([]string{imgPath}, path, nil, nil); err != nil {
		t.Fatalf("create pdf: %v", err)
	}
}

func TestUpdateFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.pdf")
	writeMinimalPDF(t, path)
	sn := 1.0
	err := UpdateFile(path, Metadata{
		Title: "Dune", Authors: []string{"Frank Herbert"},
		Publisher: "Chilton", Categories: []string{"SciFi"},
		Description: "Desert", Tags: []string{"classic"}, Moods: []string{"epic"},
		SeriesName: "Dune", SeriesNumber: &sn, ISBN13: "9780441172719",
		PublishedDate: "1965-08-01", Language: "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := api.PDFInfo(f, path, nil, false, conf)
	if err != nil {
		t.Fatal(err)
	}
	if info == nil || !strings.Contains(info.Title, "Dune") {
		t.Fatalf("title not written: %+v", info)
	}
	if info.Author == "" || !strings.Contains(info.Author, "Herbert") {
		t.Fatalf("author not written: %+v", info)
	}
	xmp, err := ReadCatalogXMP(path)
	if err != nil {
		t.Fatalf("xmp: %v", err)
	}
	s := string(xmp)
	if !strings.Contains(s, "Dune") || !strings.Contains(s, "Frank Herbert") {
		t.Fatalf("xmp missing core fields: %s", s[:min(400, len(s))])
	}
	if !strings.Contains(s, "booklore:seriesName") || !strings.Contains(s, "booklore:isbn13") {
		t.Fatalf("xmp missing booklore fields: %s", s[:min(600, len(s))])
	}
	if !strings.Contains(s, "booklore:tags") || !strings.Contains(s, "classic") {
		t.Fatalf("xmp missing tags bag: %s", s[:min(800, len(s))])
	}
}

func TestShouldWrite(t *testing.T) {
	if ShouldWrite(false, 10, 100) {
		t.Fatal("disabled")
	}
	if !ShouldWrite(true, 250, 1024) {
		t.Fatal("enabled small file")
	}
}
