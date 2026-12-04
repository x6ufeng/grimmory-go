package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func (s *Server) listContentRestrictions(w http.ResponseWriter, r *http.Request) {
	cur, ok := requireUser(w, r)
	if !ok {
		return
	}
	userID, err := pathInt64(r, "userId")
	if err != nil || userID == 0 {
		writeErr(w, 400, "invalid userId")
		return
	}
	if cur.ID != userID && !cur.Permissions.Admin {
		writeErr(w, 403, "Forbidden")
		return
	}
	items, err := s.Store.ListContentRestrictions(r.Context(), userID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) addContentRestriction(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	userID, err := pathInt64(r, "userId")
	if err != nil || userID == 0 {
		writeErr(w, 400, "invalid userId")
		return
	}
	var body store.ContentRestriction
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if body.RestrictionType == "" || body.Mode == "" || body.Value == "" {
		writeErr(w, 400, "restrictionType, mode and value are required")
		return
	}
	item, err := s.Store.AddContentRestriction(r.Context(), userID, body)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeErr(w, 400, "Restriction already exists")
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, 201, item)
}

func (s *Server) replaceContentRestrictions(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	userID, err := pathInt64(r, "userId")
	if err != nil || userID == 0 {
		writeErr(w, 400, "invalid userId")
		return
	}
	var body []store.ContentRestriction
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	items, err := s.Store.ReplaceContentRestrictions(r.Context(), userID, body)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) deleteContentRestriction(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	userID, _ := pathInt64(r, "userId")
	restrictionID, err := pathInt64(r, "restrictionId")
	if err != nil || restrictionID == 0 {
		writeErr(w, 400, "invalid restrictionId")
		return
	}
	if err := s.Store.DeleteContentRestriction(r.Context(), userID, restrictionID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteAllContentRestrictions(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	userID, err := pathInt64(r, "userId")
	if err != nil || userID == 0 {
		writeErr(w, 400, "invalid userId")
		return
	}
	if err := s.Store.DeleteAllContentRestrictions(r.Context(), userID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) filterBooksForUser(ctx context.Context, userID int64, books []model.Book) ([]model.Book, error) {
	restrictions, err := s.Store.ListContentRestrictions(ctx, userID)
	if err != nil {
		return books, err
	}
	if len(restrictions) == 0 {
		return books, nil
	}
	return store.FilterBooksByRestrictions(books, restrictions), nil
}

func (s *Server) bookAllowedForUser(ctx context.Context, userID int64, book *model.Book) (bool, error) {
	if book == nil {
		return false, nil
	}
	filtered, err := s.filterBooksForUser(ctx, userID, []model.Book{*book})
	if err != nil {
		return false, err
	}
	return len(filtered) > 0, nil
}
