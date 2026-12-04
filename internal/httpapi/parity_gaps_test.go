package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/sidecar"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func TestSidecarImportExportBulk(t *testing.T) {
	e := setupContract(t)
	booksDir := filepath.Join(e.s.Cfg.DataDir, "books")
	_ = os.MkdirAll(booksDir, 0o755)
	epubPath := filepath.Join(booksDir, "bulk.epub")
	writeMinimalEPUB(t, epubPath, "Old Title", "Old Author")

	body := map[string]any{
		"name": "Lib", "icon": "library", "watch": false,
		"paths":          []map[string]any{{"path": booksDir}},
		"allowedFormats": []string{"EPUB"},
	}
	raw, _ := json.Marshal(body)
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("create library: %d %s", rr.Code, rr.Body)
	}
	var lib map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &lib)
	libID := int64(lib["id"].(float64))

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

	md := model.BookMetadata{
		Title: "Bulk Book", Authors: []string{"Ada"}, Categories: []string{"SciFi"},
		Tags: []string{"space"}, ContentRating: "TEEN",
	}
	age := 13
	md.AgeRating = &age
	if err := e.s.Store.ReplaceMetadata(context.Background(), bookID, md, true); err != nil {
		t.Fatal(err)
	}

	rr = e.do(http.MethodPost, "/api/v1/libraries/"+strconv.FormatInt(libID, 10)+"/sidecar/export-all", bytes.NewReader([]byte("{}")), "application/json")
	if rr.Code != 200 {
		t.Fatalf("export-all: %d %s", rr.Code, rr.Body)
	}
	var exp map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &exp)
	if int(exp["exported"].(float64)) < 1 {
		t.Fatalf("exported=%v", exp)
	}
	doc, err := sidecar.Read(epubPath)
	if err != nil || doc.Metadata == nil || doc.Metadata.Title != "Bulk Book" {
		t.Fatalf("sidecar after export: %v %+v", err, doc)
	}

	// Mutate DB, then import from sidecar.
	if err := e.s.Store.ReplaceMetadata(context.Background(), bookID, model.BookMetadata{Title: "Changed"}, true); err != nil {
		t.Fatal(err)
	}
	rr = e.do(http.MethodPost, "/api/v1/books/"+strconv.FormatInt(bookID, 10)+"/sidecar/import", bytes.NewReader([]byte("{}")), "application/json")
	if rr.Code != 200 {
		t.Fatalf("import: %d %s", rr.Code, rr.Body)
	}
	b, err := e.s.Store.GetBook(context.Background(), bookID, 1)
	if err != nil || b.Metadata == nil || b.Metadata.Title != "Bulk Book" {
		t.Fatalf("after import: %v %+v", err, b)
	}

	// Change sidecar next to the current primary file (path may have moved).
	md2 := md
	md2.Title = "From Bulk Import"
	f, err := e.s.Store.GetPrimaryFile(context.Background(), bookID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sidecar.Write(f.FilePath, md2, ""); err != nil {
		t.Fatal(err)
	}
	rr = e.do(http.MethodPost, "/api/v1/libraries/"+strconv.FormatInt(libID, 10)+"/sidecar/import-all", bytes.NewReader([]byte("{}")), "application/json")
	if rr.Code != 200 {
		t.Fatalf("import-all: %d %s", rr.Code, rr.Body)
	}
	var imp map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &imp)
	if int(imp["imported"].(float64)) < 1 {
		t.Fatalf("imported=%v", imp)
	}
	b, err = e.s.Store.GetBook(context.Background(), bookID, 1)
	if err != nil || b.Metadata == nil || b.Metadata.Title != "From Bulk Import" {
		t.Fatalf("after bulk import: %v %+v", err, b)
	}
}

func TestContentRestrictionsCRUDAndFilter(t *testing.T) {
	e := setupContract(t)
	booksDir := filepath.Join(e.s.Cfg.DataDir, "books")
	_ = os.MkdirAll(booksDir, 0o755)
	writeMinimalEPUB(t, filepath.Join(booksDir, "a.epub"), "Adult Book", "A")
	writeMinimalEPUB(t, filepath.Join(booksDir, "k.epub"), "Kids Book", "K")

	body := map[string]any{
		"name": "Lib", "icon": "library", "watch": false,
		"paths":          []map[string]any{{"path": booksDir}},
		"allowedFormats": []string{"EPUB"},
	}
	raw, _ := json.Marshal(body)
	rr := e.do(http.MethodPost, "/api/v1/libraries", bytes.NewReader(raw), "application/json")
	if rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("library: %d %s", rr.Code, rr.Body)
	}

	var books []model.Book
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		books, _, _ = e.s.Store.ListBooks(context.Background(), 1, nil, "", 0, 0, "title")
		if len(books) >= 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(books) < 2 {
		t.Fatalf("expected 2 books, got %d", len(books))
	}
	var adultID, kidsID int64
	for _, b := range books {
		if strings.Contains(b.Title, "Adult") {
			adultID = b.ID
		} else {
			kidsID = b.ID
		}
	}
	_ = e.s.Store.ReplaceMetadata(context.Background(), adultID, model.BookMetadata{
		Title: "Adult Book", Categories: []string{"Erotica"}, ContentRating: "ADULT", Tags: []string{"nsfw"},
	}, true)
	_ = e.s.Store.ReplaceMetadata(context.Background(), kidsID, model.BookMetadata{
		Title: "Kids Book", Categories: []string{"Children"}, ContentRating: "EVERYONE",
	}, true)

	create := map[string]any{
		"username": "reader", "password": "password1", "name": "Reader", "email": "r@example.com",
		"permissionDownload": true, "permissionAccessOpds": true,
		"selectedLibraries": []int64{books[0].LibraryID},
	}
	raw, _ = json.Marshal(create)
	rr = e.do(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(raw), "application/json")
	if rr.Code != 204 && rr.Code != 200 && rr.Code != 201 {
		t.Fatalf("create user: %d %s", rr.Code, rr.Body)
	}
	reader, err := e.s.Store.GetUserByUsername(context.Background(), "reader")
	if err != nil {
		t.Fatal(err)
	}
	userID := reader.ID

	restr := store.ContentRestriction{
		RestrictionType: "CONTENT_RATING", Mode: "EXCLUDE", Value: "ADULT",
	}
	raw, _ = json.Marshal(restr)
	rr = e.do(http.MethodPost, "/api/v1/users/"+strconv.FormatInt(userID, 10)+"/content-restrictions", bytes.NewReader(raw), "application/json")
	if rr.Code != 201 {
		t.Fatalf("add restriction: %d %s", rr.Code, rr.Body)
	}

	rr = e.get("/api/v1/users/" + strconv.FormatInt(userID, 10) + "/content-restrictions")
	if rr.Code != 200 {
		t.Fatalf("list: %d %s", rr.Code, rr.Body)
	}
	var listed []store.ContentRestriction
	_ = json.Unmarshal(rr.Body.Bytes(), &listed)
	if len(listed) != 1 || listed[0].Value != "ADULT" {
		t.Fatalf("listed=%+v", listed)
	}

	filtered, err := e.s.filterBooksForUser(context.Background(), userID, []model.Book{
		mustBook(e, adultID), mustBook(e, kidsID),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].ID != kidsID {
		t.Fatalf("filtered=%+v", filtered)
	}

	rr = e.do(http.MethodDelete, "/api/v1/users/"+strconv.FormatInt(userID, 10)+"/content-restrictions/"+strconv.FormatInt(listed[0].ID, 10), nil, "")
	if rr.Code != 204 {
		t.Fatalf("delete one: %d %s", rr.Code, rr.Body)
	}
}

func mustBook(e *contractEnv, id int64) model.Book {
	b, err := e.s.Store.GetBook(context.Background(), id, 1)
	if err != nil {
		e.t.Fatal(err)
	}
	return *b
}

func TestOIDCBackchannelLogout(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	n := base64.RawURLEncoding.EncodeToString(key.N.Bytes())
	eBytes := big.NewInt(int64(key.PublicKey.E)).Bytes()
	eb64 := base64.RawURLEncoding.EncodeToString(eBytes)

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":                 "http://" + r.Host,
			"authorization_endpoint": "http://" + r.Host + "/auth",
			"token_endpoint":         "http://" + r.Host + "/token",
			"jwks_uri":               "http://" + r.Host + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{{
				"kty": "RSA", "kid": "test", "use": "sig", "alg": "RS256", "n": n, "e": eb64,
			}},
		})
	})
	idp := httptest.NewServer(mux)
	t.Cleanup(idp.Close)

	e := setupContract(t)
	e.s.Cfg.OIDC.Issuer = idp.URL
	e.s.Cfg.OIDC.ClientID = "grimmory-client"
	_ = e.s.Store.PutAppSetting(context.Background(), "OIDC_ENABLED", true)
	_ = e.s.Store.PutAppSetting(context.Background(), "OIDC_PROVIDER_DETAILS", map[string]any{
		"issuerUri": idp.URL, "clientId": "grimmory-client",
	})

	_, err = e.s.Store.DB.Exec(`UPDATE users SET oidc_issuer=?, oidc_subject=? WHERE username='admin'`, idp.URL, "sub-admin")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := e.s.Store.GetUserByUsername(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Store.CreateRefreshToken(context.Background(), admin.ID); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	claims := jwt.MapClaims{
		"iss": idp.URL,
		"aud": "grimmory-client",
		"iat": now.Unix(),
		"exp": now.Add(time.Hour).Unix(),
		"jti": "logout-jti-1",
		"sub": "sub-admin",
		"events": map[string]any{
			"http://schemas.openid.net/event/backchannel-logout": map[string]any{},
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = "test"
	signed, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}

	form := url.Values{}
	form.Set("logout_token", signed)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oidc/backchannel-logout", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("backchannel logout: %d %s", rr.Code, rr.Body)
	}
	var revoked int
	_ = e.s.Store.DB.QueryRow(`SELECT COUNT(1) FROM refresh_token WHERE user_id=? AND revoked=1`, admin.ID).Scan(&revoked)
	if revoked < 1 {
		t.Fatalf("expected refresh tokens revoked, got %d", revoked)
	}

	// Replay should 400.
	rr = httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oidc/backchannel-logout", strings.NewReader(form.Encode()))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	e.h.ServeHTTP(rr, req2)
	if rr.Code != 400 {
		t.Fatalf("replay want 400 got %d", rr.Code)
	}
}
