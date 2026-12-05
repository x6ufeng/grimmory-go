package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func setupAdmin(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	s := testServer(t)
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
	return s, h, tok.AccessToken
}

func TestKoboSettingsContract(t *testing.T) {
	_, h, token := setupAdmin(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/kobo-settings", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("get settings %d %s", rr.Code, rr.Body)
	}
	var st model.KoboSyncSettings
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Token == "" {
		t.Fatal("expected token on get")
	}
	first := st.Token

	req = httptest.NewRequest(http.MethodPut, "/api/v1/kobo-settings/token", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("put token %d %s", rr.Code, rr.Body)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Token == "" || st.Token == first {
		t.Fatalf("expected regenerated token, got %q (was %q)", st.Token, first)
	}

	body := `{"token":"` + st.Token + `","syncEnabled":true,"progressMarkAsReadingThreshold":5,"progressMarkAsFinishedThreshold":95,"autoAddToShelf":true}`
	req = httptest.NewRequest(http.MethodPut, "/api/v1/kobo-settings", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("put settings %d %s", rr.Code, rr.Body)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.SyncEnabled || !st.AutoAddToShelf {
		t.Fatalf("settings not saved: %+v", st)
	}
	if st.ProgressMarkAsReadingThreshold == nil || *st.ProgressMarkAsReadingThreshold != 5 {
		t.Fatalf("reading threshold %+v", st.ProgressMarkAsReadingThreshold)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("me %d %s", rr.Code, rr.Body)
	}
	var me model.User
	if err := json.Unmarshal(rr.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if !me.Permissions.CanSyncKobo {
		t.Fatal("admin should have canSyncKobo")
	}
}

func TestProspectiveMetadataSSE(t *testing.T) {
	s, h, token := setupAdmin(t)
	ctx := context.Background()

	libDir := t.TempDir()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/libraries", bytes.NewBufferString(`{"name":"Main","paths":[{"path":"`+filepath.ToSlash(libDir)+`"}],"fileNamingPattern":"{authors}/{title}"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("create library %d %s", rr.Code, rr.Body)
	}
	var lib model.Library
	if err := json.Unmarshal(rr.Body.Bytes(), &lib); err != nil {
		t.Fatal(err)
	}

	bookID, err := s.Store.InsertBook(ctx, store.BookInsert{
		LibraryID: lib.ID,
		Title:     "Im Off Then",
		Authors:   []string{"Shelley Frisch"},
		ISBN13:    "9781416553878",
		File: store.FileInsert{
			FileName: "book.epub", FilePath: filepath.Join(libDir, "book.epub"),
			BookType: "EPUB", Extension: "epub", FileSizeKb: 1, FileHash: "hash-im-off", IsBook: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	body := `{"bookId":` + strconv.FormatInt(bookID, 10) + `,"providers":["OpenLibrary"],"title":"Im Off Then","author":"Shelley Frisch","isbn":"9781416553878"}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/books/"+strconv.FormatInt(bookID, 10)+"/metadata/prospective", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("prospective %d %s", rr.Code, rr.Body)
	}
	ct := rr.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type %q", ct)
	}

	saw := 0
	sc := bufio.NewScanner(bytes.NewReader(rr.Body.Bytes()))
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		var meta model.BookMetadata
		if err := json.Unmarshal([]byte(payload), &meta); err != nil {
			t.Fatalf("bad sse json %q: %v", payload, err)
		}
		if meta.Provider != "OpenLibrary" {
			t.Fatalf("provider %q", meta.Provider)
		}
		if meta.Title == "" {
			t.Fatalf("empty title in %+v", meta)
		}
		saw++
	}
	if saw == 0 {
		t.Fatal("expected at least one OpenLibrary SSE event")
	}
}

func TestFrontendProviderID(t *testing.T) {
	cases := map[string]string{
		"OpenLibrary": "OpenLibrary",
		"GoodReads":   "GoodReads",
		"Google":      "Google",
		"Kobo":        "Kobo",
		"goodreads":   "GoodReads",
	}
	for in, want := range cases {
		if got := frontendProviderID(in, ""); got != want {
			t.Fatalf("%q -> %q want %q", in, got, want)
		}
	}
}
