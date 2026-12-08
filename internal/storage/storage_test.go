package storage

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"testing"
)

func TestSaveCoverResizeAndBackup(t *testing.T) {
	l := Layout{DataDir: t.TempDir()}

	// First cover: oversized 2000x3000 -> resized to <= 1000x1500, thumb <= 250x350.
	big := image.NewRGBA(image.Rect(0, 0, 2000, 3000))
	big.Set(10, 10, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, big, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := l.SaveCover(1, bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatalf("SaveCover 1: %v", err)
	}

	covF, err := os.Open(l.CoverPath(1))
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(covF)
	_ = covF.Close()
	if err != nil || cfg.Width > 1000 || cfg.Height > 1500 {
		t.Fatalf("cover dims=%dx%d err=%v", cfg.Width, cfg.Height, err)
	}

	thF, err := os.Open(l.ThumbnailPath(1))
	if err != nil {
		t.Fatal(err)
	}
	tcfg, _, err := image.DecodeConfig(thF)
	_ = thF.Close()
	if err != nil || tcfg.Width > 250 || tcfg.Height > 350 {
		t.Fatalf("thumb dims=%dx%d err=%v", tcfg.Width, tcfg.Height, err)
	}

	// Second save creates backup.jpg.
	small := image.NewRGBA(image.Rect(0, 0, 100, 150))
	var buf2 bytes.Buffer
	_ = jpeg.Encode(&buf2, small, nil)
	if _, err := l.SaveCover(1, bytes.NewReader(buf2.Bytes())); err != nil {
		t.Fatalf("SaveCover 2: %v", err)
	}
	if _, err := os.Stat(l.BackupCoverPath(1)); err != nil {
		t.Fatalf("expected backup.jpg: %v", err)
	}

	// Invalid image is rejected.
	if _, err := l.SaveCover(2, bytes.NewBufferString("not-an-image")); err == nil {
		t.Fatal("expected error for invalid image")
	}
}
