package metaapply

import (
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

func TestClearAndReplace(t *testing.T) {
	cur := model.BookMetadata{Title: "Old", Authors: []string{"A"}, Categories: []string{"X"}}
	in := model.BookMetadata{Title: "New", Authors: []string{"B"}, Categories: []string{"Y"}}
	out := Apply(cur, in, Locks{}, Options{ReplaceMode: ReplaceAll})
	if out.Title != "New" || len(out.Authors) != 1 || out.Authors[0] != "B" {
		t.Fatalf("%+v", out)
	}
	out = Apply(cur, model.BookMetadata{}, Locks{}, Options{Clear: ClearFlags{Title: true, Authors: true}})
	if out.Title != "" || len(out.Authors) != 0 {
		t.Fatalf("clear failed: %+v", out)
	}
}

func TestLockedSkipped(t *testing.T) {
	cur := model.BookMetadata{Title: "Locked"}
	in := model.BookMetadata{Title: "Nope"}
	out := Apply(cur, in, Locks{Title: true}, Options{ReplaceMode: ReplaceAll})
	if out.Title != "Locked" {
		t.Fatalf("%+v", out)
	}
}

func TestMergeCategories(t *testing.T) {
	cur := model.BookMetadata{Categories: []string{"A"}}
	in := model.BookMetadata{Categories: []string{"B"}}
	out := Apply(cur, in, Locks{}, Options{ReplaceMode: ReplaceWhenProvided, MergeCategories: true})
	if len(out.Categories) != 2 {
		t.Fatalf("%v", out.Categories)
	}
}

func TestReplaceMissing(t *testing.T) {
	cur := model.BookMetadata{Title: "Keep", Publisher: ""}
	in := model.BookMetadata{Title: "Ignore", Publisher: "Pub"}
	out := Apply(cur, in, Locks{}, Options{ReplaceMode: ReplaceMissing})
	if out.Title != "Keep" || out.Publisher != "Pub" {
		t.Fatalf("%+v", out)
	}
}
