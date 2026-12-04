package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

type ctxKey int

const userKey ctxKey = 1

type AuthUser struct {
	ID          int64
	Username    string
	Permissions model.Permissions
	Row         *store.UserRow
}

func withUser(ctx context.Context, u AuthUser) context.Context {
	return context.WithValue(ctx, userKey, u)
}

func currentUser(r *http.Request) (AuthUser, bool) {
	u, ok := r.Context().Value(userKey).(AuthUser)
	return u, ok
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, model.NewError(status, message))
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(v)
}

func pathInt64(r *http.Request, key string) (int64, error) {
	s := chi.URLParam(r, key)
	if s == "" {
		s = r.PathValue(key)
	}
	if s == "" {
		return 0, errors.New("missing " + key)
	}
	return strconv.ParseInt(s, 10, 64)
}

func pathParam(r *http.Request, key string) string {
	s := chi.URLParam(r, key)
	if s == "" {
		s = r.PathValue(key)
	}
	return s
}

func queryInt(r *http.Request, key string, def int) int {
	s := r.URL.Query().Get(key)
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

func queryInt64(r *http.Request, key string) *int64 {
	s := r.URL.Query().Get(key)
	if s == "" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(strings.ToLower(h), "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	if t := r.URL.Query().Get("token"); t != "" {
		return t
	}
	if t := r.URL.Query().Get("accessToken"); t != "" {
		return t
	}
	return ""
}

func storeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "Not found")
	case errors.Is(err, store.ErrConflict):
		writeErr(w, http.StatusConflict, "Already exists")
	case errors.Is(err, store.ErrSetupComplete):
		writeErr(w, http.StatusForbidden, "Setup is disabled after the first user is created.")
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func requireAdmin(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "Unauthorized")
		return AuthUser{}, false
	}
	if !u.Permissions.Admin {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return AuthUser{}, false
	}
	return u, true
}

func requireUser(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "Unauthorized")
		return AuthUser{}, false
	}
	return u, true
}
