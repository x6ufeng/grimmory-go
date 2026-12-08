package rules

import (
	"testing"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

func strp(s string) *string   { return &s }
func f64p(v float64) *float64 { return &v }
func intp(v int) *int         { return &v }
func boolp(v bool) *bool      { return &v }

func TestRelativeDateAndThisPeriod(t *testing.T) {
	now := time.Now()
	twoMonthsAgo := now.AddDate(0, -2, 0).Format("2006-01-02")
	twoYearsAgo := now.AddDate(-2, 0, 0).Format("2006-01-02")
	today := now.Format("2006-01-02")

	bRecent := model.Book{ID: 1, AddedOn: &twoMonthsAgo}
	bOld := model.Book{ID: 2, AddedOn: &twoYearsAgo}
	bToday := model.Book{ID: 3, AddedOn: &today}

	within3Months := `{"type":"group","join":"and","rules":[{"field":"addedOn","operator":"within_last","value":3,"valueEnd":"months"}]}`
	got := Filter([]model.Book{bRecent, bOld}, within3Months)
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("within_last 3 months expected [1], got %+v", got)
	}

	olderThan1Year := `{"type":"group","join":"and","rules":[{"field":"addedOn","operator":"older_than","value":1,"valueEnd":"years"}]}`
	got = Filter([]model.Book{bRecent, bOld}, olderThan1Year)
	if len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("older_than 1 year expected [2], got %+v", got)
	}

	// Empty value for this_period defaults to "year".
	thisYear := `{"type":"group","join":"and","rules":[{"field":"addedOn","operator":"this_period","value":""}]}`
	got = Filter([]model.Book{bOld, bToday}, thisYear)
	if len(got) != 1 || got[0].ID != 3 {
		t.Fatalf("this_period default year expected [3], got %+v", got)
	}
}

func TestExactMultiValueMatching(t *testing.T) {
	b1 := model.Book{ID: 1, Metadata: &model.BookMetadata{Tags: []string{"scifi"}}}
	b2 := model.Book{ID: 2, Metadata: &model.BookMetadata{Tags: []string{"sci"}}}

	// includes_any must NOT treat "sci" as matching "scifi" via substring.
	q := `{"type":"group","join":"and","rules":[{"field":"tags","operator":"includes_any","value":["sci"]}]}`
	got := Filter([]model.Book{b1, b2}, q)
	if len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("includes_any exact match expected [2], got %+v", got)
	}

	qExcl := `{"type":"group","join":"and","rules":[{"field":"tags","operator":"excludes_all","value":["sci"]}]}`
	got = Filter([]model.Book{b1, b2}, qExcl)
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("excludes_all exact match expected [1], got %+v", got)
	}
}

func TestNewFieldsAndSeriesMetrics(t *testing.T) {
	books := []model.Book{
		{
			ID:           1,
			IsPhysical:   boolp(true),
			ReadStatus:   strp("READ"),
			EpubProgress: map[string]any{"percentage": 100.0},
			Metadata: &model.BookMetadata{
				Title:        "Book 1",
				SeriesName:   "Dune",
				SeriesNumber: f64p(1),
				SeriesTotal:  intp(3),
				GoodreadsID:  "gr-1",
			},
		},
		{
			ID:           2,
			IsPhysical:   boolp(false),
			ReadStatus:   strp("UNREAD"),
			EpubProgress: map[string]any{"percentage": 25.0},
			Metadata: &model.BookMetadata{
				Title:        "Book 3",
				SeriesName:   "Dune",
				SeriesNumber: f64p(3),
				SeriesTotal:  intp(3),
			},
		},
	}

	if got := Filter(books, `{"type":"rule","field":"isPhysical","operator":"equals","value":"true"}`); len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("isPhysical failed: %+v", got)
	}
	if got := Filter(books, `{"type":"rule","field":"readingProgress","operator":"less_than","value":50}`); len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("readingProgress failed: %+v", got)
	}
	if got := Filter(books, `{"type":"rule","field":"metadataPresence","operator":"includes_any","value":["goodreadsId"]}`); len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("metadataPresence failed: %+v", got)
	}
	if got := Filter(books, `{"type":"rule","field":"seriesGaps","operator":"includes_any","value":["any_gap"]}`); len(got) != 2 {
		t.Fatalf("seriesGaps expected 2 books, got %d", len(got))
	}
	if got := Filter(books, `{"type":"rule","field":"seriesStatus","operator":"equals","value":"reading"}`); len(got) != 2 {
		t.Fatalf("seriesStatus expected 2 books, got %d", len(got))
	}
	if got := Filter(books, `{"type":"rule","field":"seriesPosition","operator":"includes_any","value":["next_unread"]}`); len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("seriesPosition next_unread expected [2], got %+v", got)
	}
}
