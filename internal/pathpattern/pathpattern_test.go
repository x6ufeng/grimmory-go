package pathpattern

import "testing"

func TestResolveBasic(t *testing.T) {
	got := Resolve("{authors}/{title}", Input{
		Title: "Dune", Authors: []string{"Frank Herbert"}, CurrentFilename: "dune.epub",
	})
	if got != "Frank Herbert/Dune.epub" {
		t.Fatalf("got %q", got)
	}
}

func TestResolveOptionalSeries(t *testing.T) {
	sn := 1.0
	got := Resolve("{authors}/<{series}/><{seriesIndex} - >{title}/{title}", Input{
		Title: "Dune", Authors: []string{"Frank Herbert"}, SeriesName: "Dune", SeriesNumber: &sn,
		CurrentFilename: "x.epub",
	})
	if got != "Frank Herbert/Dune/01 - Dune/Dune.epub" {
		t.Fatalf("got %q", got)
	}
	got2 := Resolve("{authors}/<{series}/><{seriesIndex} - >{title}/{title}", Input{
		Title: "Standalone", Authors: []string{"A"}, CurrentFilename: "y.epub",
	})
	if got2 != "A/Standalone/Standalone.epub" {
		t.Fatalf("got %q", got2)
	}
}
