package goodreads

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func testdata(t *testing.T, name string) []byte {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	// internal/metadata/goodreads -> repo testdata/goodreads
	p := filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "goodreads", name)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseAutocomplete(t *testing.T) {
	ids := ParseAutocomplete(testdata(t, "search.json"))
	if len(ids) < 2 {
		t.Fatalf("ids=%v", ids)
	}
	if ids[0] != "41817486" || ids[1] != "8809" {
		t.Fatalf("ids=%v", ids)
	}
}

func TestParseGraphQL(t *testing.T) {
	r, err := ParseGraphQL(testdata(t, "graphql.json"), "41817486")
	if err != nil || r == nil {
		t.Fatalf("err=%v r=%v", err, r)
	}
	if r.Provider != "Goodreads" || r.Title != "A Clockwork Orange" || r.GoodreadsID != "41817486" {
		t.Fatalf("identity %+v", r)
	}
	if len(r.Authors) != 1 || r.Authors[0] != "Anthony Burgess" {
		t.Fatalf("authors %v", r.Authors)
	}
	if r.ISBN13 != "9780393341768" || r.ISBN10 != "0393341763" || r.Publisher != "W. W. Norton & Company" {
		t.Fatalf("ids %+v", r)
	}
	if r.PageCount == nil || *r.PageCount != 240 {
		t.Fatalf("pages %v", r.PageCount)
	}
	if r.Language != "en" {
		t.Fatalf("lang %s", r.Language)
	}
	if r.PublishedDate != "2015-03-21" {
		t.Fatalf("published %s", r.PublishedDate)
	}
	if r.Rating == nil || *r.Rating != 4.00 {
		t.Fatalf("rating %v", r.Rating)
	}
	if r.ReviewCount == nil || *r.ReviewCount != 782433 {
		t.Fatalf("count %v", r.ReviewCount)
	}
	if len(r.Categories) < 3 || r.Categories[0] != "Classics" {
		t.Fatalf("cats %v", r.Categories)
	}
	if r.ExternalURL != "https://www.goodreads.com/book/show/41817486" {
		t.Fatalf("url %s", r.ExternalURL)
	}
}

func TestParseGraphQLErrors(t *testing.T) {
	r, err := ParseGraphQL([]byte(`{"errors":[{"message":"nope"}]}`), "1")
	if err == nil || r != nil {
		t.Fatalf("expected error, got %v %v", r, err)
	}
}

func TestNumericID(t *testing.T) {
	if numericID("41817486-a-clockwork-orange") != "41817486" {
		t.Fatal(numericID("41817486-a-clockwork-orange"))
	}
	if numericID("abc") != "" {
		t.Fatal("junk id")
	}
}

func TestSplitTitle(t *testing.T) {
	a, b := splitTitle("Dune: Book One")
	if a != "Dune" || b != "Book One" {
		t.Fatalf("%q %q", a, b)
	}
}
