package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func setupBook(t *testing.T, s *Server, tok string, libID int64) int64 {
	t.Helper()
	id, err := s.Store.InsertBook(context.Background(), store.BookInsert{
		LibraryID: libID,
		Title:     "Test Book",
		File:      store.FileInsert{FileName: "test.epub", FilePath: "/tmp/test.epub", BookType: "EPUB", Extension: "epub", IsBook: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestBulkStatusRatingContract(t *testing.T) {
	s := testServer(t)
	h := s.Handler()

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewBufferString(`{"username":"admin","email":"a@b.c","name":"Admin","password":"password1"}`)))
	if rr.Code != 200 {
		t.Fatalf("setup %d %s", rr.Code, rr.Body)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"password1"}`)))
	var tok model.AccessTokenDto
	if err := json.Unmarshal(rr.Body.Bytes(), &tok); err != nil {
		t.Fatal(err)
	}
	auth := "Bearer " + tok.AccessToken
	lib, err := s.Store.CreateLibrary(context.Background(), model.CreateLibraryRequest{Name: "Main", Paths: []model.LibraryPath{{Path: t.TempDir()}}})
	if err != nil {
		t.Fatal(err)
	}
	bookID := setupBook(t, s, auth, lib.ID)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", auth)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// PUT personal-rating: {ids, rating} -> [{bookId, personalRating}]
	rr = do(http.MethodPut, "/api/v1/books/personal-rating", `{"ids":[`+jsonInt(bookID)+`],"rating":4}`)
	if rr.Code != 200 {
		t.Fatalf("personal-rating %d %s", rr.Code, rr.Body)
	}
	var ratings []personalRatingUpdateResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &ratings); err != nil || len(ratings) != 1 || ratings[0].BookID != bookID || ratings[0].PersonalRating == nil || *ratings[0].PersonalRating != 4 {
		t.Fatalf("personal-rating body %s err=%v", rr.Body, err)
	}

	// POST reset-personal-rating: bare array -> list with null rating
	rr = do(http.MethodPost, "/api/v1/books/reset-personal-rating", `[`+jsonInt(bookID)+`]`)
	if rr.Code != 200 {
		t.Fatalf("reset-personal-rating %d %s", rr.Code, rr.Body)
	}
	var resets []personalRatingUpdateResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resets); err != nil || len(resets) != 1 || resets[0].BookID != bookID {
		t.Fatalf("reset-personal-rating body %s err=%v", rr.Body, err)
	}

	// POST reset-progress: bare array + ?type= -> [{bookId, readStatusModifiedTime}]
	rr = do(http.MethodPost, "/api/v1/books/reset-progress?type=BOOKLORE", `[`+jsonInt(bookID)+`]`)
	if rr.Code != 200 {
		t.Fatalf("reset-progress %d %s", rr.Code, rr.Body)
	}
	var rp []bookStatusUpdateResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &rp); err != nil || len(rp) != 1 || rp[0].BookID != bookID {
		t.Fatalf("reset-progress body %s err=%v", rr.Body, err)
	}

	// POST status: {bookIds, status} -> [{bookId, readStatus, readStatusModifiedTime, dateFinished}]
	rr = do(http.MethodPost, "/api/v1/books/status", `{"bookIds":[`+jsonInt(bookID)+`],"status":"READ"}`)
	if rr.Code != 200 {
		t.Fatalf("status %d %s", rr.Code, rr.Body)
	}
	var st []bookStatusUpdateResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &st); err != nil || len(st) != 1 || st[0].ReadStatus == nil || *st[0].ReadStatus != "READ" || st[0].DateFinished == nil {
		t.Fatalf("status body %s err=%v", rr.Body, err)
	}
}

func jsonInt(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
