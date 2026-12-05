package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func TestLibraryStatsDistributionAndTop(t *testing.T) {
	s, h, token := setupAdmin(t)
	ctx := context.Background()

	libDir := t.TempDir()
	lib, err := s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name:  "StatsLib",
		Paths: []model.LibraryPath{{Path: libDir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	b1, err := s.Store.InsertBook(ctx, store.BookInsert{
		LibraryID: lib.ID, Title: "Alpha", Authors: []string{"Ada"}, Categories: []string{"SciFi"},
		Language: "en", PageCount: intPtr(150),
		File: store.FileInsert{FileName: "a.epub", FilePath: filepath.Join(libDir, "a.epub"), BookType: "EPUB", Extension: "epub", FileSizeKb: 1, FileHash: "sa", IsBook: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Store.InsertBook(ctx, store.BookInsert{
		LibraryID: lib.ID, Title: "Beta", Authors: []string{"Ada", "Bob"}, Categories: []string{"Fantasy"},
		Language: "zh", PageCount: intPtr(50),
		File: store.FileInsert{FileName: "b.pdf", FilePath: filepath.Join(libDir, "b.pdf"), BookType: "PDF", Extension: "pdf", FileSizeKb: 1, FileHash: "sb", IsBook: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.Store.DB.ExecContext(ctx, `UPDATE book SET metadata_match_score=? WHERE id=?`, 95.0, b1)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats/library/distribution/format?tz=UTC", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("format %d %s", rr.Code, rr.Body)
	}
	var dist store.StatsDistribution
	if err := json.Unmarshal(rr.Body.Bytes(), &dist); err != nil {
		t.Fatal(err)
	}
	if len(dist.Rows) == 0 {
		t.Fatalf("expected format rows: %s", rr.Body)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/stats/library/distribution/language?tz=UTC", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("language %d %s", rr.Code, rr.Body)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/stats/library/distribution/metadata_score?tz=UTC", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("metadata_score %d %s", rr.Code, rr.Body)
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &dist)
	foundExcellent := false
	for _, row := range dist.Rows {
		if row.Value == "excellent" {
			foundExcellent = true
		}
	}
	if !foundExcellent {
		t.Fatalf("expected excellent band: %s", rr.Body)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/stats/library/distribution/page_band?tz=UTC", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("page_band %d %s", rr.Code, rr.Body)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/stats/library/top/author?by=books&tz=UTC", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("top author %d %s", rr.Code, rr.Body)
	}
	var top store.StatsRows[store.StatsTopName]
	if err := json.Unmarshal(rr.Body.Bytes(), &top); err != nil {
		t.Fatal(err)
	}
	if len(top.Rows) == 0 || top.Rows[0].Name != "Ada" {
		t.Fatalf("expected Ada first: %s", rr.Body)
	}

	// Reading empty shapes must not 404.
	paths := []string{
		"/api/v1/stats/reading/distribution/status?tz=UTC",
		"/api/v1/stats/reading/flow?tz=UTC",
		"/api/v1/stats/reading/slots?period=all&tz=UTC",
		"/api/v1/stats/reading/days?year=2026&tz=UTC",
		"/api/v1/stats/reading/series/summary?tz=UTC",
		"/api/v1/stats/reading/series?tz=UTC",
		"/api/v1/stats/reading/profile?tz=UTC",
		"/api/v1/stats/reading/days-to-finish?year=2026&tz=UTC",
	}
	for _, p := range paths {
		req = httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rr = httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != 200 {
			t.Fatalf("%s -> %d %s", p, rr.Code, rr.Body)
		}
	}
}

func intPtr(v int) *int { return &v }
