package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/x6ufeng/grimmory-go/internal/config"
	"github.com/x6ufeng/grimmory-go/internal/db"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/storage"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	sqlDB, err := db.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	st := store.New(sqlDB)
	secret, err := st.EnsureJWTSecret(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return &Server{
		Cfg:    config.Config{Version: "test", DataDir: dir, BookdropDir: filepath.Join(dir, "drop"), WebDir: filepath.Join(dir, "missing-web")},
		Store:  st,
		Layout: storage.Layout{DataDir: dir, BookdropDir: filepath.Join(dir, "drop")},
		Secret: secret,
	}
}

func TestHealthAndSetupLogin(t *testing.T) {
	s := testServer(t)
	h := s.Handler()

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/healthcheck", nil))
	if rr.Code != 200 {
		t.Fatalf("health %d %s", rr.Code, rr.Body)
	}
	var health model.SuccessResponse[model.HealthcheckResponse]
	if err := json.Unmarshal(rr.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health.Status != 200 || health.Data.Status != "UP" || health.Message != "Pong" {
		t.Fatalf("health body %+v", health)
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil))
	if rr.Code != 200 {
		t.Fatalf("status %d %s", rr.Code, rr.Body)
	}
	var status model.SuccessResponse[bool]
	if err := json.Unmarshal(rr.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Data {
		t.Fatal("setup should be pending")
	}

	body := `{"username":"admin","email":"a@example.com","name":"Admin","password":"password1"}`
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewBufferString(body)))
	if rr.Code != 200 {
		t.Fatalf("setup %d %s", rr.Code, rr.Body)
	}

	// Second setup is rejected.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewBufferString(body)))
	if rr.Code != 403 {
		t.Fatalf("second setup %d %s", rr.Code, rr.Body)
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
	if tok.AccessToken == "" || tok.RefreshToken == "" || tok.Expires != 7200 {
		t.Fatalf("token %+v", tok)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("me %d %s", rr.Code, rr.Body)
	}
	var me model.User
	if err := json.Unmarshal(rr.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if me.Username != "admin" || !me.Permissions.Admin {
		t.Fatalf("me %+v", me)
	}

	// Libraries + books
	req = httptest.NewRequest(http.MethodPost, "/api/v1/libraries", bytes.NewBufferString(`{"name":"Main","paths":[{"path":"`+filepath.ToSlash(t.TempDir())+`"}]}`))
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("create lib %d %s", rr.Code, rr.Body)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/libraries", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("list lib %d %s", rr.Code, rr.Body)
	}
	var libs []model.Library
	if err := json.Unmarshal(rr.Body.Bytes(), &libs); err != nil || len(libs) != 1 {
		t.Fatalf("libs %s err=%v", rr.Body, err)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/books", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("books %d %s", rr.Code, rr.Body)
	}
}

func TestUnauthorized(t *testing.T) {
	s := testServer(t)
	h := s.Handler()
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil))
	if rr.Code != 401 {
		t.Fatalf("want 401, got %d", rr.Code)
	}
}

func TestAccessTokenJSONShape(t *testing.T) {
	def := true
	b, err := json.Marshal(model.AccessTokenDto{AccessToken: "a", RefreshToken: "r", Expires: 7200, IsDefaultPassword: &def})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	for _, k := range []string{"accessToken", "refreshToken", "expires", "isDefaultPassword"} {
		if _, ok := raw[k]; !ok {
			t.Fatalf("missing %s in %s", k, b)
		}
	}
}

func TestPermissionsJSONShape(t *testing.T) {
	b, _ := json.Marshal(model.AdminPermissions())
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	for _, k := range []string{"admin", "canUpload", "canDownload", "canEditMetadata"} {
		if raw[k] != true {
			t.Fatalf("%s=%v in %s", k, raw[k], b)
		}
	}
}

func TestEmbeddedChineseFrontend(t *testing.T) {
	s := testServer(t)
	h := s.Handler()

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != 200 {
		t.Fatalf("index %d %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !bytes.Contains(rr.Body.Bytes(), []byte("书库")) && !bytes.Contains(rr.Body.Bytes(), []byte("/js/app.js")) {
		t.Fatalf("expected embedded UI, got %s", body[:min(200, len(body))])
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/js/i18n.js", nil))
	if rr.Code != 200 {
		t.Fatalf("i18n %d", rr.Code)
	}
	if !bytes.Contains(rr.Body.Bytes(), []byte("zh-CN")) || !bytes.Contains(rr.Body.Bytes(), []byte("zh-TW")) {
		t.Fatal("i18n missing language packs")
	}
	if !bytes.Contains(rr.Body.Bytes(), []byte("简体中文")) || !bytes.Contains(rr.Body.Bytes(), []byte("繁體中文")) {
		t.Fatal("i18n missing Chinese labels")
	}
}

func TestListFolders(t *testing.T) {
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

	root := t.TempDir()
	child := filepath.Join(root, "books")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/path?path="+filepath.ToSlash(root), nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("path %d %s", rr.Code, rr.Body)
	}
	var folders []string
	if err := json.Unmarshal(rr.Body.Bytes(), &folders); err != nil {
		t.Fatal(err)
	}
	if len(folders) != 1 || folders[0] != child {
		t.Fatalf("folders %v want %s", folders, child)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/path?path="+filepath.ToSlash(root), nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 401 {
		t.Fatalf("unauth want 401, got %d", rr.Code)
	}
}
