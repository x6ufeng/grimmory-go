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
	"github.com/x6ufeng/grimmory-go/internal/rules"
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

// koboSyncPageSize matches upstream's per-round entitlement cap.
const koboSyncPageSize = 100

func (s *Server) koboLibrarySync(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, 401, "Unauthorized")
		return
	}
	incoming := decodeKoboToken(firstNonEmpty(r.Header.Get("x-kobo-synctoken"), r.Header.Get("X-Kobo-SyncToken")))
	snap, err := s.Store.GetKoboSnapshot(r.Context(), u.ID)
	if err != nil && err != store.ErrNotFound {
		storeErr(w, err)
		return
	}
	books, err := s.Store.ListKoboShelfBooks(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	first := incoming.LastSuccessfulSyncPointId == "" && incoming.OngoingSyncPointId == ""
	seen := snap.Books
	if first || seen == nil {
		seen = map[int64]string{}
	}

	// Build the full delta first, then emit at most koboSyncPageSize entries;
	// when truncated, keep the ongoing snapshot and tell the device to continue.
	type delta struct {
		kind string // "new", "changed", "removed"
		id   int64
		rev  string
	}
	var queue []delta
	present := map[int64]string{}
	for _, b := range books {
		present[b.ID] = b.Rev
		old, ok := seen[b.ID]
		switch {
		case !ok:
			queue = append(queue, delta{"new", b.ID, b.Rev})
		case old != b.Rev:
			queue = append(queue, delta{"changed", b.ID, b.Rev})
		}
	}
	if !first {
		for id := range seen {
			if _, ok := present[id]; !ok {
				queue = append(queue, delta{"removed", id, ""})
			}
		}
	}

	truncated := len(queue) > koboSyncPageSize
	page := queue
	if truncated {
		page = queue[:koboSyncPageSize]
	}
	// Advance the seen-map ONLY for deltas emitted in this page so books 101+ are
	// delivered on subsequent sync rounds.
	nextSeen := map[int64]string{}
	for k, v := range seen {
		nextSeen[k] = v
	}
	for _, d := range page {
		switch d.kind {
		case "new", "changed":
			nextSeen[d.id] = d.rev
		case "removed":
			delete(nextSeen, d.id)
		}
	}

	items := make([]map[string]any, 0, len(page))
	for _, d := range page {
		switch d.kind {
		case "new":
			items = append(items, map[string]any{"NewEntitlement": s.koboEntitlement(r, d.id, false, true)})
		case "changed":
			items = append(items, map[string]any{"ChangedProductMetadata": s.koboEntitlement(r, d.id, false, false)})
		case "removed":
			items = append(items, map[string]any{"ChangedEntitlement": s.koboEntitlement(r, d.id, true, false)})
		}
	}
	if !truncated {
		// Final round: push pending reading states and shelf tags.
		items = append(items, s.koboChangedReadingStates(r, u.ID)...)
		items = append(items, s.koboTags(r, u.ID)...)
	}

	newID := uuid.NewString()
	if truncated {
		// Ongoing snapshot persists; last successful stays as-is.
		_ = s.Store.SaveKoboSnapshot(r.Context(), store.KoboSyncSnapshot{
			UserID:           u.ID,
			LastSuccessfulID: snap.LastSuccessfulID,
			OngoingID:        newID,
			Books:            nextSeen,
		})
		tok := encodeKoboToken(koboSyncToken{OngoingSyncPointId: newID, LastSuccessfulSyncPointId: snap.LastSuccessfulID, RawKoboSyncToken: incoming.RawKoboSyncToken})
		w.Header().Set("X-Kobo-Sync", "continue")
		w.Header().Set("X-Kobo-SyncToken", tok)
		writeJSON(w, 200, items)
		return
	}
	_ = s.Store.SaveKoboSnapshot(r.Context(), store.KoboSyncSnapshot{
		UserID:           u.ID,
		LastSuccessfulID: newID,
		OngoingID:        newID,
		Books:            nextSeen,
	})
	tok := encodeKoboToken(koboSyncToken{OngoingSyncPointId: newID, LastSuccessfulSyncPointId: newID, RawKoboSyncToken: incoming.RawKoboSyncToken})
	w.Header().Set("X-Kobo-Sync", "")
	w.Header().Set("X-Kobo-SyncToken", tok)
	writeJSON(w, 200, items)
}

// koboChangedReadingStates emits ChangedReadingState entries for books whose
// stored Kobo state or web progress exists.
func (s *Server) koboChangedReadingStates(r *http.Request, userID int64) []map[string]any {
	states, err := s.Store.ListKoboStates(r.Context(), userID)
	if err != nil {
		return nil
	}
	out := make([]map[string]any, 0, len(states))
	for bookID, st := range states {
		out = append(out, map[string]any{
			"ChangedReadingState": map[string]any{"ReadingState": s.normalizeKoboReadingState(bookID, st)},
		})
	}
	return out
}

func (s *Server) normalizeKoboReadingState(bookID int64, st map[string]any) map[string]any {
	if st == nil {
		return nil
	}
	if _, ok := st["EntitlementId"]; !ok {
		st["EntitlementId"] = fmt.Sprintf("%d", bookID)
	}
	return st
}

// koboTags emits shelf / magic-shelf tags like upstream's generateTags.
func (s *Server) koboTags(r *http.Request, userID int64) []map[string]any {
	shelves, err := s.Store.ListShelves(r.Context(), userID)
	if err != nil {
		return nil
	}
	koboShelfIDs := map[int64]bool{}
	for _, sh := range shelves {
		if sh.Name == "Kobo" {
			koboShelfIDs[sh.ID] = true
		}
	}
	koboBookSet := map[int64]bool{}
	for sid := range koboShelfIDs {
		ids, err := s.Store.ShelfBookIDs(r.Context(), sid)
		if err == nil {
			for _, id := range ids {
				koboBookSet[id] = true
			}
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var out []map[string]any
	for _, sh := range shelves {
		if koboShelfIDs[sh.ID] {
			continue
		}
		ids, err := s.Store.ShelfBookIDs(r.Context(), sh.ID)
		if err != nil {
			continue
		}
		items := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			if !koboBookSet[id] {
				continue
			}
			sid := fmt.Sprintf("%d", id)
			items = append(items, map[string]any{"RevisionId": sid, "Type": "ProductRevisionTagItem"})
		}
		tagID := fmt.Sprintf("BL-S-%d", sh.ID)
		out = append(out, map[string]any{
			"ChangedTag": map[string]any{
				"Tag": map[string]any{
					"Id":           tagID,
					"Name":         sh.Name,
					"Created":      now,
					"LastModified": now,
					"Type":         "UserTag",
					"Items":        items,
				},
			},
		})
	}
	for _, ms := range mustListMagicShelves(s, r, userID) {
		ids := s.magicShelfBookIDs(r, userID, ms.ID)
		items := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			if !koboBookSet[id] {
				continue
			}
			sid := fmt.Sprintf("%d", id)
			items = append(items, map[string]any{"RevisionId": sid, "Type": "ProductRevisionTagItem"})
			if len(items) >= 250 {
				break
			}
		}
		out = append(out, map[string]any{
			"ChangedTag": map[string]any{
				"Tag": map[string]any{
					"Id":           fmt.Sprintf("BL-MS-%d", ms.ID),
					"Name":         ms.Name,
					"Created":      now,
					"LastModified": now,
					"Type":         "UserTag",
					"Items":        items,
				},
			},
		})
	}
	return out
}

func mustListMagicShelves(s *Server, r *http.Request, userID int64) []modelMagicShelf {
	ms, err := s.Store.ListMagicShelves(r.Context(), userID)
	if err != nil {
		return nil
	}
	out := make([]modelMagicShelf, 0, len(ms))
	for _, m := range ms {
		out = append(out, modelMagicShelf{ID: m.ID, Name: m.Name})
	}
	return out
}

type modelMagicShelf struct {
	ID   int64
	Name string
}

func (s *Server) magicShelfBookIDs(r *http.Request, userID, shelfID int64) []int64 {
	ms, err := s.Store.GetMagicShelf(r.Context(), shelfID, userID)
	if err != nil || ms == nil {
		return nil
	}
	books, _, err := s.Store.ListBooks(r.Context(), userID, nil, "", 0, 0, "title")
	if err != nil {
		return nil
	}
	filtered := rules.Filter(books, string(ms.FilterJson))
	ids := make([]int64, 0, len(filtered))
	for _, b := range filtered {
		ids = append(ids, b.ID)
	}
	return ids
}

// koboEntitlement builds the BookEntitlementContainer payload. When includeState
// is true (new entitlements) a ReadingState is attached like upstream.
func (s *Server) koboEntitlement(r *http.Request, bookID int64, removed bool, includeState bool) map[string]any {
	id := fmt.Sprintf("%d", bookID)
	now := time.Now().UTC().Format(time.RFC3339)
	title := id
	var meta map[string]any
	if removed {
		meta = map[string]any{
			"CrossRevisionId": id,
			"RevisionId":      id,
			"WorkId":          id,
			"EntitlementId":   id,
			"Title":           id,
		}
	} else if b, err := s.Store.GetBook(r.Context(), bookID, 0); err == nil && b != nil {
		title = b.Title
		meta = s.koboBookMetadata(r, b)
	} else {
		meta = map[string]any{
			"CrossRevisionId": id, "RevisionId": id, "WorkId": id, "EntitlementId": id, "Title": title,
		}
	}
	ent := map[string]any{
		"BookEntitlement": map[string]any{
			"Created":         now,
			"CrossRevisionId": id,
			"Id":              id,
			"ActivePeriod":    map[string]any{"From": now},
			"IsRemoved":       removed,
			"Status":          "Active",
			"Accessibility":   "Full",
		},
		"BookMetadata": meta,
	}
	if includeState && !removed {
		if u, ok := currentUser(r); ok {
			ent["ReadingState"] = s.buildReadingStateFromProgress(r, u.ID, bookID)
		}
	}
	return ent
}

func (s *Server) koreaderUserInfo(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanSyncKoReader {
		writeErr(w, 403, "Forbidden")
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
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, 401, "Unauthorized")
		return
	}
	writeJSON(w, 200, map[string]string{"username": u.Username})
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
	// Upstream always rejects registration through this endpoint.
	_ = body
	writeErr(w, http.StatusForbidden, "User registration via Koreader is disabled")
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
		if err == store.ErrNotFound {
			writeErr(w, 404, "Progress not found")
			return
		}
		storeErr(w, err)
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
