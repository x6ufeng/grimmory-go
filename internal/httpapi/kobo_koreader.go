package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/x6ufeng/grimmory-go/internal/audiobook"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

type koboSyncToken struct {
	OngoingSyncPointId        string `json:"ongoingSyncPointId"`
	LastSuccessfulSyncPointId string `json:"lastSuccessfulSyncPointId"`
	RawKoboSyncToken          string `json:"rawKoboSyncToken,omitempty"`
}

func encodeKoboToken(t koboSyncToken) string {
	raw, _ := json.Marshal(t)
	return "BOOKLORE." + base64.RawStdEncoding.EncodeToString(raw)
}

func decodeKoboToken(s string) koboSyncToken {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "BOOKLORE.")
	var t koboSyncToken
	if s == "" {
		return t
	}
	// accept both padded and raw
	b, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.StdEncoding.DecodeString(s)
	}
	if err != nil {
		return t
	}
	_ = json.Unmarshal(b, &t)
	return t
}

func (s *Server) koboLibrarySync(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, 401, "Unauthorized")
		return
	}
	incoming := decodeKoboToken(firstNonEmpty(r.Header.Get("x-kobo-synctoken"), r.Header.Get("X-Kobo-SyncToken")))
	snap, err := s.Store.GetKoboSnapshot(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, nil, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	revs, _ := s.Store.BookRevisions(r.Context(), u.ID)
	first := incoming.LastSuccessfulSyncPointId == "" && incoming.OngoingSyncPointId == ""
	seen := snap.Books
	if first {
		seen = map[int64]string{}
	}
	present := map[int64]bool{}
	var items []map[string]any
	for _, b := range books {
		present[b.ID] = true
		rev := revs[b.ID]
		old, ok := seen[b.ID]
		ent := s.koboEntitlement(r, b.ID, b.Title, false)
		if !ok {
			items = append(items, map[string]any{"NewEntitlement": ent})
		} else if old != rev {
			items = append(items, map[string]any{"ChangedEntitlement": ent})
		}
	}
	if !first {
		for id := range seen {
			if !present[id] {
				ent := s.koboEntitlement(r, id, "", true)
				items = append(items, map[string]any{"ChangedEntitlement": ent})
			}
		}
	}
	if items == nil {
		items = []map[string]any{}
	}
	newID := uuid.NewString()
	newSnap := store.KoboSyncSnapshot{
		UserID:           u.ID,
		LastSuccessfulID: newID,
		OngoingID:        newID,
		Books:            revs,
	}
	_ = s.Store.SaveKoboSnapshot(r.Context(), newSnap)
	tok := encodeKoboToken(koboSyncToken{OngoingSyncPointId: newID, LastSuccessfulSyncPointId: newID, RawKoboSyncToken: incoming.RawKoboSyncToken})
	w.Header().Set("X-Kobo-SyncToken", tok)
	writeJSON(w, 200, items)
}

func (s *Server) koboEntitlement(r *http.Request, bookID int64, title string, removed bool) map[string]any {
	id := fmt.Sprintf("%d", bookID)
	now := time.Now().UTC().Format(time.RFC3339)
	cover := publicBase(r) + fmt.Sprintf("/api/v1/media/book/%d/cover.jpg", bookID)
	return map[string]any{
		"BookEntitlement": map[string]any{
			"Created":         now,
			"CrossRevisionId": id,
			"Id":              id,
			"ActivePeriod":    map[string]any{"From": now},
			"IsRemoved":       removed,
			"Status":          "Active",
			"Accessibility":   "Full",
		},
		"BookMetadata": map[string]any{
			"CrossRevisionId": id,
			"RevisionId":      id,
			"Title":           title,
			"CoverImageId":    cover,
			"DownloadUrls": []map[string]any{{
				"Format": "KEPUB",
				"Url":    publicBase(r) + fmt.Sprintf("/api/kobo/%s/v1/library/%d/download", pathParam(r, "token"), bookID),
				"Size":   0,
			}},
		},
	}
}

func (s *Server) koreaderUserInfo(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	dto, err := s.Store.KoreaderMe(r.Context(), u.ID, u.Username)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, dto)
}

func (s *Server) koreaderAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := r.Header.Get("x-auth-user")
		key := r.Header.Get("x-auth-key")
		if user == "" || key == "" {
			writeErr(w, 401, "Unauthorized")
			return
		}
		u, kid, err := s.Store.AuthenticateKoreader(r.Context(), user, key)
		if err != nil {
			writeErr(w, 401, "Unauthorized")
			return
		}
		ctx := withUser(r.Context(), AuthUser{ID: u.ID, Username: u.Username, Permissions: u.Permissions, Row: u})
		ctx = contextWithKoreader(ctx, kid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type koreaderCtxKey struct{}

func contextWithKoreader(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, koreaderCtxKey{}, id)
}

func koreaderUserID(r *http.Request) int64 {
	v, _ := r.Context().Value(koreaderCtxKey{}).(int64)
	return v
}

func (s *Server) koreaderAuthCheck(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *Server) koreaderCreateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	_ = readJSON(r, &body)
	if body.Username == "" {
		writeErr(w, 400, "username is required")
		return
	}
	// KOReader plugin may send the already-hashed password in "password".
	writeJSON(w, 201, map[string]any{"username": body.Username})
}

func (s *Server) koreaderPutProgress(w http.ResponseWriter, r *http.Request) {
	var body store.KoreaderProgress
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	kid := koreaderUserID(r)
	if kid == 0 {
		writeErr(w, 401, "Unauthorized")
		return
	}
	if err := s.Store.PutKoreaderProgress(r.Context(), kid, body); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"timestamp": time.Now().Unix()})
}

func (s *Server) koreaderGetProgress(w http.ResponseWriter, r *http.Request) {
	kid := koreaderUserID(r)
	hash := pathParam(r, "bookHash")
	p, err := s.Store.GetKoreaderProgress(r.Context(), kid, hash)
	if err != nil {
		writeJSON(w, 200, map[string]any{"document": hash, "progress": "0", "percentage": 0})
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) audiobookChapters(w http.ResponseWriter, r *http.Request) {
	id, _ := pathInt64(r, "bookId")
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	chs, err := audiobook.FileChapters(f.FilePath)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, chs)
}

func (s *Server) streamAudiobook(w http.ResponseWriter, r *http.Request) {
	id, _ := pathInt64(r, "bookId")
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if f.FilePath == "" {
		http.NotFound(w, r)
		return
	}
	name := filepath.Base(f.FileName)
	w.Header().Set("Content-Disposition", `inline; filename="`+name+`"`)
	http.ServeFile(w, r, f.FilePath)
}
