package httpapi

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/pathpattern"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func loginUser(t *testing.T, h http.Handler, username, password string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body)))
	if rr.Code != 200 {
		t.Fatalf("login %s: %d %s", username, rr.Code, rr.Body)
	}
	var tok model.AccessTokenDto
	if err := json.Unmarshal(rr.Body.Bytes(), &tok); err != nil {
		t.Fatal(err)
	}
	return tok.AccessToken
}

func insertTestBook(t *testing.T, st *store.Store, libID, pathID int64, fp, name, title, hash string) int64 {
	t.Helper()
	id, err := st.InsertBook(context.Background(), store.BookInsert{
		LibraryID:     libID,
		LibraryPathID: &pathID,
		Title:         title,
		File: store.FileInsert{
			FileName:   name,
			FilePath:   fp,
			BookType:   "EPUB",
			Extension:  ".epub",
			FileSizeKb: 10,
			FileHash:   hash,
			IsBook:     true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMilestone1LibraryACLAndCanDownload(t *testing.T) {
	s, h, _ := setupAdmin(t)
	ctx := context.Background()

	dirA := filepath.Join(s.Cfg.DataDir, "libA")
	dirB := filepath.Join(s.Cfg.DataDir, "libB")
	_ = os.MkdirAll(dirA, 0o755)
	_ = os.MkdirAll(dirB, 0o755)

	libA, err := s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name: "Lib A", Icon: "book", Paths: []model.LibraryPath{{Path: dirA}},
	})
	if err != nil {
		t.Fatal(err)
	}
	libB, err := s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name: "Lib B", Icon: "book", Paths: []model.LibraryPath{{Path: dirB}},
	})
	if err != nil {
		t.Fatal(err)
	}

	fileA := filepath.Join(dirA, "a.epub")
	fileB := filepath.Join(dirB, "b.epub")
	writeMinimalEPUB(t, fileA, "Book A", "Author A")
	writeMinimalEPUB(t, fileB, "Book B", "Author B")

	bookA := insertTestBook(t, s.Store, libA.ID, libA.Paths[0].ID, fileA, "a.epub", "Book A", "hashA")
	bookB := insertTestBook(t, s.Store, libB.ID, libB.Paths[0].ID, fileB, "b.epub", "Book B", "hashB")

	_, err = s.Store.CreateUser(ctx, model.UserCreateRequest{
		Username: "reader1", Password: "password1", Name: "Reader One", Email: "r1@example.com",
	}, model.Permissions{CanDownload: false}, []int64{libA.ID})
	if err != nil {
		t.Fatal(err)
	}
	tok := loginUser(t, h, "reader1", "password1")

	// Allowed library A book -> 200.
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/books/%d", bookA), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("get bookA want 200 got %d: %s", rr.Code, rr.Body)
	}

	// Disallowed library B book -> 403 or 404.
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/books/%d", bookB), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 403 && rr.Code != 404 {
		t.Fatalf("get bookB want 403/404 got %d: %s", rr.Code, rr.Body)
	}

	// List books excludes bookB.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/books", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("list books: %d %s", rr.Code, rr.Body)
	}
	if strings.Contains(rr.Body.String(), "Book B") || !strings.Contains(rr.Body.String(), "Book A") {
		t.Fatalf("unexpected list books body: %s", rr.Body.String())
	}

	// Download on bookA denied because CanDownload=false -> 403.
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/books/%d/download", bookA), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 403 {
		t.Fatalf("download bookA with CanDownload=false want 403 got %d", rr.Code)
	}

	// Download on bookB also denied -> 403 or 404.
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/books/%d/download", bookB), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 403 && rr.Code != 404 {
		t.Fatalf("download bookB want 403/404 got %d", rr.Code)
	}
}

func TestMilestone1SecretsRedactionAndSettingsACL(t *testing.T) {
	s, h, _ := setupAdmin(t)
	ctx := context.Background()

	// 1. EmailProviderRow JSON omits Password.
	row := store.EmailProviderRow{
		EmailProvider: model.EmailProvider{ID: 1, Name: "SMTP", Host: "smtp.example.com"},
		Password:      "super-secret-password",
	}
	b, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "super-secret-password") {
		t.Fatalf("EmailProviderRow leaked password: %s", string(b))
	}

	// Seed OIDC client secret & provider apiKey/cookie.
	_ = s.Store.PutAppSetting(ctx, "oidcProviderClientSecret", "top-secret-oidc")
	_ = s.Store.PutAppSetting(ctx, "metadataProviderSettings", map[string]any{
		"google": map[string]any{"enabled": true, "apiKey": "secret-google-key"},
		"douban": map[string]any{"enabled": true, "cookie": "secret-douban-cookie"},
	})

	_, err = s.Store.CreateUser(ctx, model.UserCreateRequest{
		Username: "metauser", Password: "password1", Name: "Meta User", Email: "m@example.com",
	}, model.Permissions{CanEditMetadata: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tok := loginUser(t, h, "metauser", "password1")

	// Non-admin GET /api/v1/settings redacts secrets.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("get settings: %d %s", rr.Code, rr.Body)
	}
	bodyStr := rr.Body.String()
	for _, secret := range []string{"top-secret-oidc", "secret-google-key", "secret-douban-cookie"} {
		if strings.Contains(bodyStr, secret) {
			t.Fatalf("non-admin settings leaked %q: %s", secret, bodyStr)
		}
	}

	// User with only CanEditMetadata cannot modify oidcEnabled or opdsServerEnabled -> 403.
	for _, payload := range []string{`{"oidcEnabled":true}`, `{"opdsServerEnabled":true}`} {
		req = httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(payload))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		rr = httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != 403 {
			t.Fatalf("put settings %s want 403 got %d: %s", payload, rr.Code, rr.Body)
		}
	}
}

func TestMilestone1PhysicalBookAndFTSTrigger(t *testing.T) {
	s, _, _ := setupAdmin(t)
	ctx := context.Background()

	dir := filepath.Join(s.Cfg.DataDir, "lib")
	_ = os.MkdirAll(dir, 0o755)
	lib, err := s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name: "Lib", Icon: "book", Paths: []model.LibraryPath{{Path: dir}},
	})
	if err != nil {
		t.Fatal(err)
	}

	digitalFile := filepath.Join(dir, "digital.epub")
	writeMinimalEPUB(t, digitalFile, "UniqueDigitalTitle", "Author X")
	digitalID := insertTestBook(t, s.Store, lib.ID, lib.Paths[0].ID, digitalFile, "digital.epub", "UniqueDigitalTitle", "hash-dig")

	// Verify FTS finds digitalID before soft-delete.
	hits, err := s.Store.SearchFTS(ctx, "UniqueDigitalTitle")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0] != digitalID {
		t.Fatalf("expected FTS hit %d, got %v", digitalID, hits)
	}

	// Create a physical book (is_physical=1) with no files.
	res, err := s.Store.DB.ExecContext(ctx, `INSERT INTO book (library_id, is_physical) VALUES (?, 1)`, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	physID, _ := res.LastInsertId()
	_, _ = s.Store.DB.ExecContext(ctx, `INSERT INTO book_metadata (book_id, title) VALUES (?, 'Physical Tome')`, physID)

	// SoftDeleteMissingFiles with empty seen set removes digitalID but preserves physID.
	removed, err := s.Store.SoftDeleteMissingFiles(ctx, lib.ID, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if removed < 1 {
		t.Fatalf("expected removed >= 1, got %d", removed)
	}

	var physDeleted int
	if err := s.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(deleted, 0) FROM book WHERE id=?`, physID).Scan(&physDeleted); err != nil {
		t.Fatal(err)
	}
	if physDeleted != 0 {
		t.Fatalf("physical book should not be soft-deleted, got deleted=%d", physDeleted)
	}

	// FTS trigger should have removed soft-deleted digitalID from book_fts.
	hits, err = s.Store.SearchFTS(ctx, "UniqueDigitalTitle")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("soft-deleted book still in FTS: %v", hits)
	}
}

func TestMilestone1CrossUserIDOR(t *testing.T) {
	s, _, _ := setupAdmin(t)
	ctx := context.Background()

	dir := filepath.Join(s.Cfg.DataDir, "lib")
	_ = os.MkdirAll(dir, 0o755)
	lib, err := s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name: "Lib", Icon: "book", Paths: []model.LibraryPath{{Path: dir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fp := filepath.Join(dir, "book.epub")
	writeMinimalEPUB(t, fp, "Shared Book", "Author")
	bookID := insertTestBook(t, s.Store, lib.ID, lib.Paths[0].ID, fp, "book.epub", "Shared Book", "hash-s")

	u1, err := s.Store.CreateUser(ctx, model.UserCreateRequest{Username: "u1", Password: "password1", Name: "U1", Email: "u1@example.com"}, model.Permissions{}, []int64{lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := s.Store.CreateUser(ctx, model.UserCreateRequest{Username: "u2", Password: "password1", Name: "U2", Email: "u2@example.com"}, model.Permissions{}, []int64{lib.ID})
	if err != nil {
		t.Fatal(err)
	}

	sh1, err := s.Store.CreateShelf(ctx, u1, "U1 Shelf", "star", "PRIME_NG")
	if err != nil {
		t.Fatal(err)
	}
	sh2, err := s.Store.CreateShelf(ctx, u2, "U2 Shelf", "star", "PRIME_NG")
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Store.AssignShelvesForUser(ctx, u1, []int64{bookID}, []int64{sh1.ID}, true); err != nil {
		t.Fatal(err)
	}
	// u2 replacing their own shelves must NOT remove u1's mapping.
	if err := s.Store.AssignShelvesForUser(ctx, u2, []int64{bookID}, []int64{sh2.ID}, true); err != nil {
		t.Fatal(err)
	}
	var cnt int
	_ = s.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM book_shelf_mapping WHERE book_id=? AND shelf_id=?`, bookID, sh1.ID).Scan(&cnt)
	if cnt != 1 {
		t.Fatalf("u1 shelf mapping was wiped by u2 replace=true")
	}

	// ResetProgressTyped("KOBO") for u2 must NOT wipe u1's Kobo progress.
	_, err = s.Store.DB.ExecContext(ctx, `INSERT INTO user_book_progress (user_id, book_id, kobo_progress_json, progress_percent) VALUES (?, ?, '{"p":0.5}', 50)`, u1, bookID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Store.DB.ExecContext(ctx, `INSERT INTO user_book_progress (user_id, book_id, kobo_progress_json, progress_percent) VALUES (?, ?, '{"p":0.2}', 20)`, u2, bookID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.ResetProgressTyped(ctx, u2, []int64{bookID}, "KOBO"); err != nil {
		t.Fatal(err)
	}
	var u1Json string
	_ = s.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(kobo_progress_json,'') FROM user_book_progress WHERE user_id=? AND book_id=?`, u1, bookID).Scan(&u1Json)
	if u1Json == "" {
		t.Fatalf("u1 Kobo progress was wiped by u2 ResetProgressTyped")
	}
}

func TestMilestone1PathTraversalAndCoverValidation(t *testing.T) {
	s, _, _ := setupAdmin(t)
	root := t.TempDir()

	if _, err := pathpattern.SafeJoin(root, "../escape.epub"); err == nil {
		t.Fatal("expected SafeJoin to reject ../escape.epub")
	}
	okPath, err := pathpattern.SafeJoin(root, "sub/book.epub")
	if err != nil || !strings.HasPrefix(okPath, root) {
		t.Fatalf("SafeJoin valid path failed: %v %q", err, okPath)
	}

	if _, err := s.Layout.SaveCover(1, bytes.NewReader([]byte("<script>alert(1)</script>"))); err == nil {
		t.Fatal("expected SaveCover to reject non-image HTML payload")
	}
}

func TestMilestone1KoboSyncFixes(t *testing.T) {
	s, h, adminTok := setupAdmin(t)
	ctx := context.Background()

	// Get Kobo token.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/kobo-settings", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("kobo-settings: %d %s", rr.Code, rr.Body)
	}
	var koboSt model.KoboSyncSettings
	_ = json.Unmarshal(rr.Body.Bytes(), &koboSt)

	// Create library + 105 books directly for pagination test.
	dir := filepath.Join(s.Cfg.DataDir, "kobo-lib")
	_ = os.MkdirAll(dir, 0o755)
	lib, err := s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name: "KoboLib", Icon: "book", Paths: []model.LibraryPath{{Path: dir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var firstBookID int64
	for i := 1; i <= 105; i++ {
		name := fmt.Sprintf("b%03d.epub", i)
		fp := filepath.Join(dir, name)
		writeMinimalEPUB(t, fp, fmt.Sprintf("Book %03d", i), "Author")
		bid := insertTestBook(t, s.Store, lib.ID, lib.Paths[0].ID, fp, name, fmt.Sprintf("Book %03d", i), fmt.Sprintf("h-%d", i))
		if i == 1 {
			firstBookID = bid
		}
		if err := s.Store.AssignShelvesForUser(ctx, 1, []int64{bid}, []int64{*koboSt.ShelfID}, false); err != nil {
			t.Fatal(err)
		}
	}

	// Sync round 1: 100 books + sync-token for round 2.
	req = httptest.NewRequest(http.MethodGet, "/api/kobo/"+koboSt.Token+"/v1/library/sync", nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("kobo sync 1: %d %s", rr.Code, rr.Body)
	}
	var round1 []map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &round1)
	if len(round1) != 100 {
		t.Fatalf("round1 len want 100 got %d", len(round1))
	}
	// Check CoverImageId uses BL-{id}.
	ne, _ := round1[0]["NewEntitlement"].(map[string]any)
	bm, _ := ne["BookMetadata"].(map[string]any)
	if cov, _ := bm["CoverImageId"].(string); !strings.HasPrefix(cov, "BL-") {
		t.Fatalf("CoverImageId want BL-* got %q", cov)
	}
	if rr.Header().Get("x-kobo-sync") != "continue" {
		t.Fatalf("expected x-kobo-sync: continue, got %q", rr.Header().Get("x-kobo-sync"))
	}
	syncTok := rr.Header().Get("x-kobo-synctoken")

	// Create a non-Kobo shelf with firstBookID so round 2 emits ChangedTag with ProductRevisionTagItem.
	favShelf, err := s.Store.CreateShelf(ctx, 1, "Favs", "star", "PRIME_NG")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store.AssignShelvesForUser(ctx, 1, []int64{firstBookID}, []int64{favShelf.ID}, false); err != nil {
		t.Fatal(err)
	}

	// Sync round 2: remaining 5 books + ChangedTag!
	req = httptest.NewRequest(http.MethodGet, "/api/kobo/"+koboSt.Token+"/v1/library/sync", nil)
	req.Header.Set("x-kobo-synctoken", syncTok)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("kobo sync 2: %d %s", rr.Code, rr.Body)
	}
	var round2 []map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &round2)
	if len(round2) != 6 {
		t.Fatalf("round2 len want 6 (5 books + 1 ChangedTag) got %d", len(round2))
	}
	if !strings.Contains(rr.Body.String(), "ProductRevisionTagItem") {
		t.Fatalf("kobo sync 2 want ProductRevisionTagItem, got %s", rr.Body.String())
	}

	// PUT state -> RequestResult == "Success" + UpdateResults.
	statePayload := `{"ReadingStates":[{"EntitlementId":"` + strconv.FormatInt(firstBookID, 10) + `","StatusInfo":{"Status":"Reading"},"CurrentBookmark":{"ProgressPercent":42}}]}`
	req = httptest.NewRequest(http.MethodPut, "/api/kobo/"+koboSt.Token+"/v1/library/"+strconv.FormatInt(firstBookID, 10)+"/state", bytes.NewBufferString(statePayload))
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("kobo put state: %d %s", rr.Code, rr.Body)
	}
	var stateResp map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &stateResp)
	if stateResp["RequestResult"] != "Success" {
		t.Fatalf("RequestResult want Success got %v", stateResp["RequestResult"])
	}
	if ur, ok := stateResp["UpdateResults"].([]any); !ok || len(ur) != 1 {
		t.Fatalf("expected UpdateResults len 1, got %v", stateResp["UpdateResults"])
	}

	// Rating * 2.
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/kobo/%s/v1/products/%d/rating/4", koboSt.Token, firstBookID), nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("kobo rate: %d %s", rr.Code, rr.Body)
	}
	var rating int
	_ = s.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(personal_rating, 0) FROM user_book_progress WHERE user_id=1 AND book_id=?`, firstBookID).Scan(&rating)
	if rating != 8 {
		t.Fatalf("personal_rating want 8 (4*2) got %d", rating)
	}
}

func TestMilestone1KOReaderSyncFixes(t *testing.T) {
	s, h, adminTok := setupAdmin(t)
	ctx := context.Background()

	// Create a book with a known MD5 file hash so PutKoreaderProgress mirrors into user_book_progress.
	dir := filepath.Join(s.Cfg.DataDir, "ko-lib")
	_ = os.MkdirAll(dir, 0o755)
	lib, err := s.Store.CreateLibrary(ctx, model.CreateLibraryRequest{
		Name: "KOLib", Icon: "book", Paths: []model.LibraryPath{{Path: dir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fp := filepath.Join(dir, "ko.epub")
	writeMinimalEPUB(t, fp, "KO Book", "Author")
	docHash := "0123456789abcdef0123456789abcdef"
	bookID := insertTestBook(t, s.Store, lib.ID, lib.Paths[0].ID, fp, "ko.epub", "KO Book", docHash)

	// PUT /api/v1/koreader-users/me -> save username & password (MD5 stored).
	req := httptest.NewRequest(http.MethodPut, "/api/v1/koreader-users/me", bytes.NewBufferString(`{"username":"kouser","password":"kopassword"}`))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("koreader update me: %d %s", rr.Code, rr.Body)
	}

	// PATCH /sync?enabled=true and /sync-progress-with-grimmory?enabled=true.
	for _, ep := range []string{
		"/api/v1/koreader-users/me/sync?enabled=true",
		"/api/v1/koreader-users/me/sync-progress-with-grimmory?enabled=true",
	} {
		req = httptest.NewRequest(http.MethodPatch, ep, nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rr = httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != 200 && rr.Code != 204 {
			t.Fatalf("patch %s: %d %s", ep, rr.Code, rr.Body)
		}
	}

	sum := md5.Sum([]byte("kopassword"))
	md5Hex := hex.EncodeToString(sum[:])

	// GET /api/koreader/users/auth -> {"username":"kouser"}.
	req = httptest.NewRequest(http.MethodGet, "/api/koreader/users/auth", nil)
	req.Header.Set("x-auth-user", "kouser")
	req.Header.Set("x-auth-key", md5Hex)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("koreader auth: %d %s", rr.Code, rr.Body)
	}
	var authResp map[string]string
	_ = json.Unmarshal(rr.Body.Bytes(), &authResp)
	if authResp["username"] != "admin" {
		t.Fatalf("auth username want admin got %+v", authResp)
	}

	// GET missing progress -> 404.
	req = httptest.NewRequest(http.MethodGet, "/api/koreader/syncs/progress/"+docHash, nil)
	req.Header.Set("x-auth-user", "kouser")
	req.Header.Set("x-auth-key", md5Hex)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 404 {
		t.Fatalf("missing progress want 404 got %d: %s", rr.Code, rr.Body)
	}

	// PUT progress -> mirrors into user_book_progress.
	progBody := fmt.Sprintf(`{"document":%q,"progress":"/body/1","percentage":0.55,"device":"kobo","device_id":"dev1"}`, docHash)
	req = httptest.NewRequest(http.MethodPut, "/api/koreader/syncs/progress", bytes.NewBufferString(progBody))
	req.Header.Set("x-auth-user", "kouser")
	req.Header.Set("x-auth-key", md5Hex)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("koreader put progress: %d %s", rr.Code, rr.Body)
	}

	var pct float64
	var status string
	_ = s.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(progress_percent, 0), COALESCE(read_status, '') FROM user_book_progress WHERE user_id=1 AND book_id=?`, bookID).Scan(&pct, &status)
	if pct < 54.9 || pct > 55.1 || status != "READING" {
		t.Fatalf("mirrored progress want 55/READING got %.2f/%q", pct, status)
	}
}
