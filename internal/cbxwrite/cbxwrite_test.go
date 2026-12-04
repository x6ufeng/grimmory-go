package cbxwrite

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMinimalCBZ(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	pw, _ := w.Create("page1.jpg")
	_, _ = pw.Write([]byte{0xff, 0xd8, 0xff, 0xd9}) // tiny jpeg-ish
	ci, _ := w.Create("ComicInfo.xml")
	_, _ = ci.Write([]byte(`<?xml version="1.0"?><ComicInfo><Title>Old</Title></ComicInfo>`))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "comic.cbz")
	writeMinimalCBZ(t, path)
	sn := 3.0
	pc := 12
	err := UpdateFile(path, Metadata{
		Title: "Sandman", SeriesName: "Sandman", SeriesNumber: &sn,
		Authors: []string{"Neil Gaiman"}, Categories: []string{"Fantasy"},
		Publisher: "Vertigo", Language: "en", PageCount: &pc,
		ISBN13: "9781401225759", Description: "Dreams",
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := ReadComicInfo(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, "<Title>Sandman</Title>") {
		t.Fatalf("title missing: %s", s)
	}
	if !strings.Contains(s, "Neil Gaiman") {
		t.Fatalf("writer missing: %s", s)
	}
	if !strings.Contains(s, "<Number>3</Number>") {
		t.Fatalf("number missing: %s", s)
	}
	// Ensure page still present
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	foundPage := false
	for _, f := range zr.File {
		if f.Name == "page1.jpg" {
			foundPage = true
		}
	}
	if !foundPage {
		t.Fatal("page1.jpg lost")
	}
}

func TestShouldWrite(t *testing.T) {
	if ShouldWrite(false, 250, 100) {
		t.Fatal("disabled")
	}
	if !ShouldWrite(true, 250, 10*1024*1024) {
		t.Fatal("under limit")
	}
}

func TestSkipCBR(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.cbr")
	_ = os.WriteFile(path, []byte("Rar!"), 0o644)
	err := UpdateFile(path, Metadata{Title: "X"})
	if err == nil || !strings.Contains(err.Error(), "CBZ only") {
		t.Fatalf("expected CBZ-only error, got %v", err)
	}
}

func TestUpdateFileMaybeConvertCBZ(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "comic.cbz")
	writeMinimalCBZ(t, path)
	out, err := UpdateFileMaybeConvert(path, Metadata{Title: "X"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if out != path {
		t.Fatalf("path changed unexpectedly: %s", out)
	}
}

func TestConvertCBRSkippedWithoutFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "comic.cbr")
	if err := os.WriteFile(path, []byte("not-a-real-rar"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := UpdateFileMaybeConvert(path, Metadata{Title: "X"}, false)
	if err == nil || !strings.Contains(err.Error(), "convert first") {
		t.Fatalf("expected convert-first skip, got %v", err)
	}
}
