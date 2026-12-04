package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/auth"
	"github.com/x6ufeng/grimmory-go/internal/db"
	"github.com/x6ufeng/grimmory-go/internal/model"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	sqlDB, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return New(sqlDB)
}

func TestSetupLoginAndBooks(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)

	n, err := s.UserCount(ctx)
	if err != nil || n != 0 {
		t.Fatalf("empty db count=%d err=%v", n, err)
	}

	id, err := s.CreateInitialAdmin(ctx, model.InitialUserRequest{
		Username: "admin", Email: "a@example.com", Name: "Admin", Password: "password1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if id == 0 {
		t.Fatal("expected user id")
	}
	if _, err := s.CreateInitialAdmin(ctx, model.InitialUserRequest{
		Username: "x", Email: "x@e.com", Name: "X", Password: "password1",
	}); err != ErrSetupComplete {
		t.Fatalf("expected setup complete, got %v", err)
	}

	u, err := s.GetUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if !u.Permissions.Admin || !auth.CheckPassword(u.PasswordHash, "password1") {
		t.Fatalf("admin user: %+v", u)
	}

	secret, err := s.EnsureJWTSecret(ctx)
	if err != nil || len(secret) < auth.MinSecretBytes {
		t.Fatalf("secret %q err=%v", secret, err)
	}
	secret2, err := s.EnsureJWTSecret(ctx)
	if err != nil || secret2 != secret {
		t.Fatal("jwt secret should be stable")
	}

	lib, err := s.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name:  "Main",
		Paths: []model.LibraryPath{{Path: "/tmp/books"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	bookID, err := s.InsertBook(ctx, BookInsert{
		LibraryID: lib.ID,
		Title:     "The Go Programming Language",
		Authors:   []string{"Donovan", "Kernighan"},
		ISBN13:    "9780134190440",
		Tags:      []string{"programming"},
		File: FileInsert{
			FileName: "go.epub", FilePath: "/tmp/books/go.epub",
			BookType: "EPUB", Extension: "epub", FileSizeKb: 12, FileHash: "abc", IsBook: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ids, err := s.SearchFTS(ctx, "Go Programming")
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != bookID {
		t.Fatalf("fts ids=%v want [%d]", ids, bookID)
	}

	books, total, err := s.ListBooks(ctx, u.ID, &lib.ID, "Donovan", 0, 20, "title")
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(books) != 1 || books[0].Title != "The Go Programming Language" {
		t.Fatalf("list: total=%d books=%+v", total, books)
	}
	if len(books[0].Metadata.Authors) != 2 {
		t.Fatalf("authors %+v", books[0].Metadata.Authors)
	}

	if err := s.UpsertProgress(ctx, u.ID, model.ReadProgressRequest{
		BookID:       bookID,
		EpubProgress: map[string]any{"cfi": "epubcfi(/6/2)", "percentage": 12.5},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBook(ctx, bookID, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.EpubProgress == nil {
		t.Fatalf("expected epub progress, got %+v", got)
	}
}

func TestRefreshTokenRotation(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	id, err := s.CreateInitialAdmin(ctx, model.InitialUserRequest{
		Username: "admin", Email: "a@example.com", Name: "Admin", Password: "password1",
	})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.CreateRefreshToken(ctx, id)
	if err != nil || tok == "" {
		t.Fatal(err)
	}
	uid, next, err := s.RotateRefreshToken(ctx, tok)
	if err != nil || uid != id || next == "" || next == tok {
		t.Fatalf("rotate uid=%d next=%q err=%v", uid, next, err)
	}
	if _, _, err := s.RotateRefreshToken(ctx, tok); err != ErrNotFound {
		t.Fatalf("old token should be revoked, got %v", err)
	}
}
