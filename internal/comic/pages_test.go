package comic

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func makePNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeVP8XWebP(w, h int) []byte {
	// 30-byte minimal RIFF/WEBP/VP8X header
	b := make([]byte, 30)
	copy(b[0:4], "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], 22)
	copy(b[8:12], "WEBP")
	copy(b[12:16], "VP8X")
	binary.LittleEndian.PutUint32(b[16:20], 10)
	w1 := uint32(w - 1)
	h1 := uint32(h - 1)
	b[24] = byte(w1)
	b[25] = byte(w1 >> 8)
	b[26] = byte(w1 >> 16)
	b[27] = byte(h1)
	b[28] = byte(h1 >> 8)
	b[29] = byte(h1 >> 16)
	return b
}

func TestNaturalSortExclusionsAndDimensions(t *testing.T) {
	dir := t.TempDir()
	cbzPath := filepath.Join(dir, "comic.cbz")

	f, err := os.Create(cbzPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	add("ch1/page10.png", makePNGBytes(t, 200, 100)) // wide=true
	add("ch1/page2.png", makePNGBytes(t, 100, 300))  // wide=false
	add("ch1/page1.webp", makeVP8XWebP(1200, 800))    // wide=true
	add("__MACOSX/ch1/._page1.png", []byte("junk"))
	add("ch1/desktop.ini", []byte("junk"))
	add("ch1/.hidden.png", makePNGBytes(t, 10, 10))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	pages, err := ListPages(cbzPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 {
		t.Fatalf("expected 3 pages, got %d: %+v", len(pages), pages)
	}
	wantNames := []string{"page1.webp", "page2.png", "page10.png"}
	for i, w := range wantNames {
		if pages[i].PageNumber != i+1 || pages[i].DisplayName != w {
			t.Fatalf("page[%d] = %+v, want pageNumber=%d displayName=%s", i, pages[i], i+1, w)
		}
	}

	dims, err := Dimensions(cbzPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(dims) != 3 {
		t.Fatalf("expected 3 dims, got %d", len(dims))
	}
	if dims[0].Width != 1200 || dims[0].Height != 800 || !dims[0].Wide {
		t.Fatalf("unexpected webp dims[0]: %+v", dims[0])
	}
	if dims[1].Width != 100 || dims[1].Height != 300 || dims[1].Wide {
		t.Fatalf("unexpected png dims[1]: %+v", dims[1])
	}
	if dims[2].Width != 200 || dims[2].Height != 100 || !dims[2].Wide {
		t.Fatalf("unexpected png dims[2]: %+v", dims[2])
	}
}
