package rules

import (
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

func book(title string, authors []string, lang string) model.Book {
	return model.Book{
		ID:        1,
		LibraryID: 2,
		Title:     title,
		Metadata: &model.BookMetadata{
			Title: title, Authors: authors, Language: lang,
		},
	}
}

func TestTitleContains(t *testing.T) {
	raw := `{"type":"group","join":"and","rules":[{"type":"rule","field":"title","operator":"contains","value":"三體"}]}`
	if !Matches(book("三體 I", nil, "zh"), raw) {
		t.Fatal("expected match")
	}
	if Matches(book("Dune", nil, "en"), raw) {
		t.Fatal("unexpected match")
	}
}

func TestAuthorsAndLanguage(t *testing.T) {
	raw := `{"type":"group","join":"and","rules":[
		{"type":"rule","field":"authors","operator":"includes_any","value":["劉慈欣","Cixin"]},
		{"type":"rule","field":"language","operator":"equals","value":"zh"}
	]}`
	if !Matches(book("三體", []string{"劉慈欣"}, "zh"), raw) {
		t.Fatal("expected match")
	}
	if Matches(book("三體", []string{"劉慈欣"}, "en"), raw) {
		t.Fatal("language should fail")
	}
}

func TestOrGroup(t *testing.T) {
	raw := `{"type":"group","join":"or","rules":[
		{"type":"rule","field":"title","operator":"equals","value":"Dune"},
		{"type":"rule","field":"isbn13","operator":"equals","value":"9780000000000"}
	]}`
	if !Matches(book("Dune", nil, "en"), raw) {
		t.Fatal("expected or-match")
	}
}

func TestEmptyFilterMatchesAll(t *testing.T) {
	if !Matches(book("x", nil, ""), "") {
		t.Fatal("empty should match")
	}
}

func TestFilterJSONStringRoundTrip(t *testing.T) {
	books := []model.Book{book("Dune", nil, "en"), book("三體", nil, "zh")}
	got := Filter(books, `{"type":"group","join":"and","rules":[{"type":"rule","field":"title","operator":"contains","value":"Dune"}]}`)
	if len(got) != 1 || got[0].Title != "Dune" {
		t.Fatalf("%v", got)
	}
}

func TestPageCountGreaterThan(t *testing.T) {
	pages := 400
	b := book("x", nil, "")
	b.Metadata.PageCount = &pages
	raw := `{"type":"rule","field":"pageCount","operator":"greater_than","value":300}`
	if !Matches(b, raw) {
		t.Fatal("expected >300")
	}
	raw = `{"type":"rule","field":"pageCount","operator":"less_than","value":100}`
	if Matches(b, raw) {
		t.Fatal("should not be <100")
	}
}
