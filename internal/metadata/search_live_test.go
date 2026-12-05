package metadata

import (
	"context"
	"testing"
)

func TestSearchOpenLibraryISBN(t *testing.T) {
	items, err := SearchCtx(context.Background(), "Im Off Then", "Shelley Frisch", "9781416553878", "OpenLibrary", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("expected open library hits for ISBN 9781416553878")
	}
	if items[0].Provider != "OpenLibrary" {
		t.Fatalf("provider %q", items[0].Provider)
	}
}
