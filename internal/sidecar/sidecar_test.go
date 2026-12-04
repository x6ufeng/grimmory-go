package sidecar

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

func TestWriteReadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	book := filepath.Join(dir, "Dune.epub")
	if err := os.WriteFile(book, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sn := 1.0
	m := model.BookMetadata{
		Title: "Dune", Authors: []string{"Frank Herbert"}, Isbn13: "9780441172719",
		SeriesName: "Dune", SeriesNumber: &sn, Publisher: "Chilton",
	}
	path, err := Write(book, m, "")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "Dune.metadata.json" {
		t.Fatalf("path=%s", path)
	}
	doc, err := Read(book)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Metadata.Title != "Dune" || doc.Metadata.Isbn13 != "9780441172719" {
		t.Fatalf("%+v", doc.Metadata)
	}
	if doc.Metadata.Series == nil || doc.Metadata.Series.Name != "Dune" {
		t.Fatalf("series=%+v", doc.Metadata.Series)
	}
}

func TestWriteOnUpdateEnabled(t *testing.T) {
	if WriteOnUpdateEnabled(Settings{Enabled: true}) {
		t.Fatal("need writeOnUpdate")
	}
	if !WriteOnUpdateEnabled(Settings{Enabled: true, WriteOnUpdate: true}) {
		t.Fatal("expected true")
	}
}

func TestToModel(t *testing.T) {
	dir := t.TempDir()
	book := filepath.Join(dir, "X.epub")
	if err := os.WriteFile(book, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	age := 16
	m := model.BookMetadata{
		Title: "X", Authors: []string{"A"}, ContentRating: "TEEN", AgeRating: &age,
		Categories: []string{"Fantasy"}, SeriesName: "S",
	}
	if _, err := Write(book, m, ""); err != nil {
		t.Fatal(err)
	}
	doc, err := Read(book)
	if err != nil {
		t.Fatal(err)
	}
	out := ToModel(doc)
	if out.Title != "X" || out.ContentRating != "TEEN" || out.AgeRating == nil || *out.AgeRating != 16 {
		t.Fatalf("%+v", out)
	}
	if out.SeriesName != "S" || len(out.Authors) != 1 {
		t.Fatalf("%+v", out)
	}
}
