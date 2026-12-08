package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/metaapply"
	"github.com/x6ufeng/grimmory-go/internal/model"
)

func TestMilestone3DynamicProvidersAndExclusions(t *testing.T) {
	e := setupContract(t)

	// Toggle Douban on and GoodReads off.
	settings := []map[string]any{{
		"name": "METADATA_PROVIDER_SETTINGS",
		"value": map[string]any{
			"google":      map[string]any{"enabled": true},
			"openLibrary": map[string]any{"enabled": true},
			"goodReads":   map[string]any{"enabled": false},
			"douban":      map[string]any{"enabled": true},
			"kobo":        map[string]any{"enabled": false, "store": "tw/zh"},
		},
	}}
	raw, _ := json.Marshal(settings)
	rr := e.do(http.MethodPut, "/api/v1/settings", bytes.NewReader(raw), "application/json")
	if rr.Code != 204 {
		t.Fatalf("put settings %d %s", rr.Code, rr.Body)
	}

	rr = e.get("/api/v1/metadata/providers")
	if rr.Code != 200 {
		t.Fatalf("providers %d %s", rr.Code, rr.Body)
	}
	var provs []map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &provs); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, p := range provs {
		name, _ := p["name"].(string)
		seen[name] = p["enabled"].(bool)
	}
	if len(provs) != 5 {
		t.Fatalf("expected 5 active providers, got %d (%v)", len(provs), provs)
	}
	if !seen["Douban"] || seen["GoodReads"] {
		t.Fatalf("unexpected provider flags: %v", seen)
	}
	for _, cut := range []string{"Hardcover", "Comicvine", "Lubimyczytac", "Ranobedb", "Audible", "AppleBooks", "Amazon"} {
		if _, ok := seen[cut]; ok {
			t.Fatalf("cut provider %s should not be listed", cut)
		}
	}
}

func TestMilestone3WatcherPendingDeletionRenameAndMultiFile(t *testing.T) {
	e := setupContract(t)
	e.s.deleteGraceDelay = 300 * time.Millisecond

	libDir := filepath.Join(e.s.Cfg.DataDir, "watchm3")
	bookDir := filepath.Join(libDir, "Dune")
	_ = os.MkdirAll(bookDir, 0o755)
	epubPath := filepath.Join(bookDir, "Dune.epub")
	pdfPath := filepath.Join(bookDir, "Dune.pdf")
	writeMinimalEPUB(t, epubPath, "Dune", "Frank Herbert")
	_ = os.WriteFile(pdfPath, []byte("%PDF-1.4\n%%EOF\n"), 0o644)

	if err := e.s.StartFileWatcher(e.t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.s.StopFileWatcher)

	body := map[string]any{
		"name":             "WatchM3",
		"watch":            true,
		"paths":            []map[string]any{{"path": libDir}},
		"allowedFormats":   []string{"epub", "pdf"},
		"formatPriority":   []string{"EPUB", "PDF"},
		"organizationMode": "AUTO_DETECT",
	}
	raw, _ := json.Marshal(body)
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("create library: %d %s", rr.Code, rr.Body)
	}

	// Wait for initial scan.
	var bookID int64
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rr = e.get("/api/v1/books/page?page=0&size=20")
		var page map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &page)
		if content, ok := page["content"].([]any); ok && len(content) == 1 {
			bookID = int64(content[0].(map[string]any)["id"].(float64))
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if bookID == 0 {
		t.Fatalf("book not scanned; last=%s", rr.Body)
	}

	// Rename EPUB file -> PendingDeletionPool must preserve the same bookID!
	renamedEPUB := filepath.Join(bookDir, "Dune-Renamed.epub")
	if err := os.Rename(epubPath, renamedEPUB); err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)

	rr = e.get("/api/v1/books/" + strconv.FormatInt(bookID, 10))
	if rr.Code != 200 {
		t.Fatalf("expected book %d to survive rename via PendingDeletionPool, got %d %s", bookID, rr.Code, rr.Body)
	}

	// Remove PDF alternative format -> book must remain alive with only EPUB!
	if err := os.Remove(pdfPath); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rr = e.get("/api/v1/books/" + strconv.FormatInt(bookID, 10))
		if rr.Code == 200 {
			var b map[string]any
			_ = json.Unmarshal(rr.Body.Bytes(), &b)
			alts, _ := b["alternativeFormats"].([]any)
			if len(alts) == 0 {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("expected alternative format to be removed while keeping book %d alive; last=%s", bookID, rr.Body)
}

func TestMilestone3BookdropFB2CoverAndFinalize(t *testing.T) {
	e := setupContract(t)
	_ = os.MkdirAll(e.s.Layout.BookdropDir, 0o755)

	img := image.NewRGBA(image.Rect(0, 0, 8, 12))
	var jpgBuf bytes.Buffer
	_ = jpeg.Encode(&jpgBuf, img, nil)
	b64 := base64.StdEncoding.EncodeToString(jpgBuf.Bytes())
	fb2 := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
  <description><title-info>
    <author><first-name>Stanislaw</first-name><last-name>Lem</last-name></author>
    <book-title>Solaris</book-title>
    <coverpage><image l:href="#cov.jpg"/></coverpage>
    <lang>en</lang>
  </title-info></description>
  <binary id="cov.jpg" content-type="image/jpeg">` + b64 + `</binary>
</FictionBook>`
	dropPath := filepath.Join(e.s.Layout.BookdropDir, "solaris.fb2")
	if err := os.WriteFile(dropPath, []byte(fb2), 0o644); err != nil {
		t.Fatal(err)
	}

	rr := e.do(http.MethodPost, "/api/v1/bookdrop/rescan", nil, "")
	if rr.Code != 200 {
		t.Fatalf("rescan %d %s", rr.Code, rr.Body)
	}
	rr = e.get("/api/v1/bookdrop/files?page=0&size=20")
	if rr.Code != 200 {
		t.Fatalf("list %d %s", rr.Code, rr.Body)
	}
	var page struct {
		Content []struct {
			ID               int64          `json:"id"`
			OriginalMetadata map[string]any `json:"originalMetadata"`
		} `json:"content"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &page); err != nil || len(page.Content) != 1 {
		t.Fatalf("unexpected page %s", rr.Body)
	}
	if page.Content[0].OriginalMetadata["title"] != "Solaris" {
		t.Fatalf("expected Solaris metadata, got %+v", page.Content[0].OriginalMetadata)
	}

	rr = e.get("/api/v1/media/bookdrop/" + strconv.FormatInt(page.Content[0].ID, 10) + "/cover")
	if rr.Code != 200 || len(rr.Body.Bytes()) == 0 {
		t.Fatalf("bookdropCover %d len=%d", rr.Code, len(rr.Body.Bytes()))
	}
}

func TestMilestone3DoubanMetadataRoundTripAndLocks(t *testing.T) {
	e := setupContract(t)
	ctx := e.t.Context()

	libDir := filepath.Join(e.s.Cfg.DataDir, "doubanlib")
	_ = os.MkdirAll(libDir, 0o755)
	writeMinimalEPUB(t, filepath.Join(libDir, "santi.epub"), "三体", "刘慈欣")

	body, _ := json.Marshal(map[string]any{
		"name":           "DoubanLib",
		"watch":          false,
		"paths":          []map[string]any{{"path": libDir}},
		"allowedFormats": []string{"EPUB"},
	})
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewReader(body), "application/json")
	if rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("create lib: %d %s", rr.Code, rr.Body)
	}

	var bookID int64
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rr = e.get("/api/v1/books/page?page=0&size=10")
		var page map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &page)
		if content, ok := page["content"].([]any); ok && len(content) > 0 {
			bookID = int64(content[0].(map[string]any)["id"].(float64))
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if bookID == 0 {
		t.Fatal("book not scanned")
	}

	if err := e.s.Store.SetMetadataFieldLocks(ctx, []int64{bookID}, map[string]string{"titleLocked": "LOCK"}); err != nil {
		t.Fatal(err)
	}
	cur, err := e.s.Store.GetBook(ctx, bookID, 0)
	if err != nil || cur.Metadata == nil {
		t.Fatalf("GetBook: %v", err)
	}
	tL, aL, cL, tgL, cvL, langL, pcL, snL, snumL, subL, pubL, pdL, descL, err := e.s.Store.MetadataLocks(ctx, bookID)
	if err != nil || !tL {
		t.Fatalf("expected titleLocked=true, got %v err=%v", tL, err)
	}
	rating := 4.45
	reviews := 520000
	incoming := model.BookMetadata{
		Title:         "Wrong Overwrite Title",
		Publisher:     "重庆出版社",
		DoubanID:      "2567698",
		DoubanRating:  &rating,
		DoubanReviews: &reviews,
	}
	merged := metaapply.Apply(*cur.Metadata, incoming, metaapply.Locks{
		Title: tL, Authors: aL, Categories: cL, Tags: tgL, Cover: cvL,
		Language: langL, PageCount: pcL, SeriesName: snL, SeriesNumber: snumL,
		Subtitle: subL, Publisher: pubL, PublishedDate: pdL, Description: descL,
	}, metaapply.Options{})
	if err := e.s.Store.ReplaceMetadata(ctx, bookID, merged, true); err != nil {
		t.Fatal(err)
	}

	got, err := e.s.Store.GetBook(ctx, bookID, 0)
	if err != nil || got.Metadata == nil {
		t.Fatalf("GetBook after: %v", err)
	}
	if got.Metadata.Title != "三体" {
		t.Fatalf("locked title overwritten: %q", got.Metadata.Title)
	}
	if got.Metadata.DoubanID != "2567698" || got.Metadata.Publisher != "重庆出版社" {
		t.Fatalf("douban fields not persisted: %+v", got.Metadata)
	}
	if got.Metadata.DoubanRating == nil || *got.Metadata.DoubanRating != 4.45 || got.Metadata.DoubanReviews == nil || *got.Metadata.DoubanReviews != 520000 {
		t.Fatalf("douban rating/reviews mismatch: %+v", got.Metadata)
	}
}
