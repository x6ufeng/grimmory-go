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

func (s *Server) userCanAccessLibrary(ctx context.Context, u AuthUser, libID int64) bool {
	if u.Permissions.Admin {
		return true
	}
	return s.Store.UserCanAccessLibrary(ctx, u.ID, libID, false)
}

func (s *Server) allowedLibraryIDs(ctx context.Context, u AuthUser) (map[int64]bool, bool) {
	if u.Permissions.Admin {
		return nil, true
	}
	libs, err := s.Store.UserLibraries(ctx, u.ID, false)
	if err != nil {
		return map[int64]bool{}, false
	}
	allowed := make(map[int64]bool, len(libs))
	for _, l := range libs {
		allowed[l.ID] = true
	}
	return allowed, false
}

func (s *Server) filterBooksByLibrary(ctx context.Context, u AuthUser, books []model.Book) []model.Book {
	allowed, unrestricted := s.allowedLibraryIDs(ctx, u)
	if unrestricted {
		return books
	}
	out := make([]model.Book, 0, len(books))
	for _, b := range books {
		if allowed[b.LibraryID] {
			out = append(out, b)
		}
	}
	return out
}

func (s *Server) requireBookAccess(w http.ResponseWriter, r *http.Request, u AuthUser, bookID int64) (*model.Book, bool) {
	b, err := s.Store.GetBook(r.Context(), bookID, u.ID)
	if err != nil {
		storeErr(w, err)
		return nil, false
	}
	if !s.userCanAccessLibrary(r.Context(), u, b.LibraryID) {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return nil, false
	}
	allowed, err := s.bookAllowedForUser(r.Context(), u.ID, b)
	if err != nil {
		storeErr(w, err)
		return nil, false
	}
	if !allowed {
		writeErr(w, http.StatusForbidden, "Book is restricted for your account")
		return nil, false
	}
	return b, true
}

func (s *Server) appSettingBool(ctx context.Context, key string, def bool) bool {
	settings, err := s.loadAppSettings(ctx)
	if err != nil {
		return def
	}
	v, ok := settings[key]
	if !ok || v == nil {
		return def
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

func (s *Server) resolveBookFile(ctx context.Context, bookID int64, bookType string, fileID int64) (*model.BookFile, error) {
	if fileID > 0 {
		return s.Store.GetBookFile(ctx, bookID, fileID)
	}
	want := strings.ToUpper(strings.TrimSpace(bookType))
	if want != "" {
		files, err := s.Store.ListBookFiles(ctx, bookID, boolPtr(true))
		if err != nil {
			return nil, err
		}
		var best *model.BookFile
		for i := range files {
			f := &files[i]
			bt := strings.ToUpper(strings.TrimSpace(f.BookType))
			ext := strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(f.Extension, ".")))
			match := bt == want || ext == want
			if !match && want == "CBX" {
				match = bt == "CBX" || bt == "CBZ" || bt == "CBR" || bt == "CB7" ||
					ext == "CBZ" || ext == "CBR" || ext == "CB7"
			}
			if match && (best == nil || f.ID < best.ID) {
				best = f
			}
		}
		if best == nil {
			return nil, store.ErrNotFound
		}
		return best, nil
	}
	return s.Store.GetPrimaryFile(ctx, bookID)
}
