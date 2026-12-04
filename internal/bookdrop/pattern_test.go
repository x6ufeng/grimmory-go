package bookdrop

import "testing"

func TestExtractAuthorsTitle(t *testing.T) {
	md, err := ExtractFromFilename("Herbert, Frank - Dune.epub", "{Authors} - {Title}")
	if err != nil {
		t.Fatal(err)
	}
	if md == nil {
		t.Fatal("expected match")
	}
	if md.Title != "Dune" {
		t.Fatalf("title=%q", md.Title)
	}
	if len(md.Authors) != 2 || md.Authors[0] != "Herbert" || md.Authors[1] != "Frank" {
		t.Fatalf("authors=%v", md.Authors)
	}
}

func TestExtractSeries(t *testing.T) {
	md, err := ExtractFromFilename("Dune - 01 - Dune.epub", "{SeriesName} - {SeriesNumber} - {Title}")
	if err != nil || md == nil {
		t.Fatalf("err=%v md=%v", err, md)
	}
	if md.SeriesName != "Dune" || md.Title != "Dune" || md.SeriesNumber == nil || *md.SeriesNumber != 1 {
		t.Fatalf("%+v", md)
	}
}

func TestExtractNoMatch(t *testing.T) {
	md, err := ExtractFromFilename("plain.epub", "{Authors} - {Title}")
	if err != nil {
		t.Fatal(err)
	}
	if md != nil {
		t.Fatalf("want nil, got %+v", md)
	}
}
