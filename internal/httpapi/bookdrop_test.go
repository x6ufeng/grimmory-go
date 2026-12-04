package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

func setupBookdropAuth(t *testing.T, s *Server) (http.Handler, string) {
	t.Helper()
	h := s.Handler()
	body := `{"username":"admin","email":"a@example.com","name":"Admin","password":"password1"}`
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewBufferString(body)))
	if rr.Code != 200 {
		t.Fatalf("setup %d %s", rr.Code, rr.Body)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"password1"}`)))
	if rr.Code != 200 {
		t.Fatalf("login %d %s", rr.Code, rr.Body)
	}
	var tok model.AccessTokenDto
	if err := json.Unmarshal(rr.Body.Bytes(), &tok); err != nil {
		t.Fatal(err)
	}
	return h, tok.AccessToken
}

func TestBookdropNotificationAndFilesPage(t *testing.T) {
	s := testServer(t)
	_ = os.MkdirAll(s.Layout.BookdropDir, 0o755)
	drop := filepath.Join(s.Layout.BookdropDir, "Herbert, Frank - Dune.epub")
	if err := os.WriteFile(drop, []byte("epub-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := s.Store.UpsertBookdrop(t.Context(), drop, filepath.Base(drop), "epub", 10, map[string]any{"title": "Dune"})
	if err != nil {
		t.Fatal(err)
	}

	h, token := setupBookdropAuth(t, s)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/bookdrop/notification", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("notification %d %s", rr.Code, rr.Body)
	}
	var summary map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	if int(summary["pendingCount"].(float64)) != 1 || int(summary["totalCount"].(float64)) != 1 {
		t.Fatalf("summary %+v", summary)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/bookdrop/files?status=pending&page=0&size=50", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("files %d %s", rr.Code, rr.Body)
	}
	var page model.NestedPage[model.BookdropFile]
	if err := json.Unmarshal(rr.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Page.TotalElements != 1 || len(page.Content) != 1 {
		t.Fatalf("page %+v", page)
	}
	if page.Content[0].FileName != "Herbert, Frank - Dune.epub" {
		t.Fatalf("file %+v", page.Content[0])
	}
}

func TestBookdropExtractDiscardFinalize(t *testing.T) {
	s := testServer(t)
	_ = os.MkdirAll(s.Layout.BookdropDir, 0o755)
	libDir := t.TempDir()
	h, token := setupBookdropAuth(t, s)

	// create library
	req := httptest.NewRequest(http.MethodPost, "/api/v1/libraries", bytes.NewBufferString(`{"name":"Main","paths":[{"path":"`+filepath.ToSlash(libDir)+`"}],"fileNamingPattern":"{authors}/{title}"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("lib %d %s", rr.Code, rr.Body)
	}
	var lib model.Library
	if err := json.Unmarshal(rr.Body.Bytes(), &lib); err != nil {
		t.Fatal(err)
	}
	if len(lib.Paths) == 0 {
		t.Fatal("no paths")
	}

	drop := filepath.Join(s.Layout.BookdropDir, "Herbert, Frank - Dune.epub")
	if err := os.WriteFile(drop, []byte("PK\x03\x04fake-epub"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := s.Store.UpsertBookdrop(t.Context(), drop, filepath.Base(drop), "epub", 12, map[string]any{"title": "Raw"})
	if err != nil {
		t.Fatal(err)
	}

	// extract pattern
	body := `{"pattern":"{Authors} - {Title}","selectAll":false,"selectedIds":[` + itoa64(id) + `],"preview":false}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/bookdrop/files/extract-pattern", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("extract %d %s", rr.Code, rr.Body)
	}
	var extract map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &extract); err != nil {
		t.Fatal(err)
	}
	if int(extract["successfullyExtracted"].(float64)) != 1 {
		t.Fatalf("extract %+v", extract)
	}

	// bulk edit moods
	body = `{"fields":{"moods":["Epic"]},"enabledFields":["moods"],"mergeArrays":false,"selectAll":false,"selectedIds":[` + itoa64(id) + `]}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/bookdrop/files/bulk-edit", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("bulk %d %s", rr.Code, rr.Body)
	}

	// finalize
	fin := `{"selectAll":false,"files":[{"fileId":` + itoa64(id) + `,"libraryId":` + itoa64(lib.ID) + `,"pathId":` + itoa64(lib.Paths[0].ID) + `,"metadata":{"title":"Dune","authors":["Frank Herbert"],"moods":["Epic"]}}]}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/bookdrop/imports/finalize", bytes.NewBufferString(fin))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("finalize %d %s", rr.Code, rr.Body)
	}
	var result bookdropFinalizeResult
	if err := json.Unmarshal(rr.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.SuccessfullyImported != 1 || result.Failed != 0 {
		t.Fatalf("finalize %+v", result)
	}
	if _, err := os.Stat(drop); !os.IsNotExist(err) {
		t.Fatalf("source should be removed, err=%v", err)
	}

	// discard empty selection shape still 200
	req = httptest.NewRequest(http.MethodPost, "/api/v1/bookdrop/files/discard", bytes.NewBufferString(`{"selectAll":false,"selectedIds":[]}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("discard %d %s", rr.Code, rr.Body)
	}

	// rescan
	req = httptest.NewRequest(http.MethodPost, "/api/v1/bookdrop/rescan", bytes.NewBufferString(`{}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("rescan %d %s", rr.Code, rr.Body)
	}
}

func itoa64(n int64) string {
	return strconv.FormatInt(n, 10)
}
