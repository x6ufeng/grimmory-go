package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

// ContentRestriction mirrors the Angular / Java ContentRestriction DTO.
type ContentRestriction struct {
	ID              int64  `json:"id,omitempty"`
	UserID          int64  `json:"userId"`
	RestrictionType string `json:"restrictionType"`
	Mode            string `json:"mode"`
	Value           string `json:"value"`
	CreatedAt       string `json:"createdAt,omitempty"`
}

func (s *Store) ListContentRestrictions(ctx context.Context, userID int64) ([]ContentRestriction, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, restriction_type, mode, value, created_at
		FROM user_content_restriction WHERE user_id=? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ContentRestriction
	for rows.Next() {
		var r ContentRestriction
		var created sql.NullString
		if err := rows.Scan(&r.ID, &r.UserID, &r.RestrictionType, &r.Mode, &r.Value, &created); err != nil {
			return nil, err
		}
		if created.Valid {
			r.CreatedAt = created.String
		}
		out = append(out, r)
	}
	if out == nil {
		out = []ContentRestriction{}
	}
	return out, rows.Err()
}

func (s *Store) AddContentRestriction(ctx context.Context, userID int64, r ContentRestriction) (ContentRestriction, error) {
	if _, err := s.GetUserByID(ctx, userID); err != nil {
		return ContentRestriction{}, err
	}
	r.RestrictionType = strings.ToUpper(strings.TrimSpace(r.RestrictionType))
	r.Mode = strings.ToUpper(strings.TrimSpace(r.Mode))
	r.Value = strings.TrimSpace(r.Value)
	if r.RestrictionType == "" || r.Mode == "" || r.Value == "" {
		return ContentRestriction{}, fmt.Errorf("%w: restrictionType, mode and value are required", ErrConflict)
	}
	var exists int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM user_content_restriction WHERE user_id=? AND restriction_type=? AND value=?`,
		userID, r.RestrictionType, r.Value).Scan(&exists)
	if exists > 0 {
		return ContentRestriction{}, ErrConflict
	}
	created := time.Now().UTC().Format("2006-01-02T15:04:05")
	res, err := s.DB.ExecContext(ctx, `INSERT INTO user_content_restriction (user_id, restriction_type, mode, value, created_at)
		VALUES (?, ?, ?, ?, ?)`, userID, r.RestrictionType, r.Mode, r.Value, created)
	if err != nil {
		return ContentRestriction{}, err
	}
	id, _ := res.LastInsertId()
	return ContentRestriction{
		ID: id, UserID: userID, RestrictionType: r.RestrictionType,
		Mode: r.Mode, Value: r.Value, CreatedAt: created,
	}, nil
}

func (s *Store) ReplaceContentRestrictions(ctx context.Context, userID int64, items []ContentRestriction) ([]ContentRestriction, error) {
	if _, err := s.GetUserByID(ctx, userID); err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_content_restriction WHERE user_id=?`, userID); err != nil {
		return nil, err
	}
	out := make([]ContentRestriction, 0, len(items))
	for _, r := range items {
		r.RestrictionType = strings.ToUpper(strings.TrimSpace(r.RestrictionType))
		r.Mode = strings.ToUpper(strings.TrimSpace(r.Mode))
		r.Value = strings.TrimSpace(r.Value)
		if r.RestrictionType == "" || r.Mode == "" || r.Value == "" {
			continue
		}
		created := time.Now().UTC().Format("2006-01-02T15:04:05")
		res, err := tx.ExecContext(ctx, `INSERT INTO user_content_restriction (user_id, restriction_type, mode, value, created_at)
			VALUES (?, ?, ?, ?, ?)`, userID, r.RestrictionType, r.Mode, r.Value, created)
		if err != nil {
			return nil, err
		}
		id, _ := res.LastInsertId()
		out = append(out, ContentRestriction{
			ID: id, UserID: userID, RestrictionType: r.RestrictionType,
			Mode: r.Mode, Value: r.Value, CreatedAt: created,
		})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) DeleteContentRestriction(ctx context.Context, userID, restrictionID int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM user_content_restriction WHERE id=? AND user_id=?`, restrictionID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteAllContentRestrictions(ctx context.Context, userID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM user_content_restriction WHERE user_id=?`, userID)
	return err
}

// FilterBooksByRestrictions applies Grimmory content-restriction rules in memory.
func FilterBooksByRestrictions(books []model.Book, restrictions []ContentRestriction) []model.Book {
	if len(restrictions) == 0 {
		return books
	}
	excludedCategories := valuesFor(restrictions, "CATEGORY", "EXCLUDE")
	excludedTags := valuesFor(restrictions, "TAG", "EXCLUDE")
	excludedMoods := valuesFor(restrictions, "MOOD", "EXCLUDE")
	excludedContentRatings := valuesFor(restrictions, "CONTENT_RATING", "EXCLUDE")
	allowedCategories := valuesFor(restrictions, "CATEGORY", "ALLOW_ONLY")
	allowedTags := valuesFor(restrictions, "TAG", "ALLOW_ONLY")
	allowedMoods := valuesFor(restrictions, "MOOD", "ALLOW_ONLY")
	allowedContentRatings := valuesFor(restrictions, "CONTENT_RATING", "ALLOW_ONLY")
	maxAge := maxAgeExclude(restrictions)

	out := make([]model.Book, 0, len(books))
	for _, b := range books {
		if hasExcludedContent(b, excludedCategories, excludedTags, excludedMoods, excludedContentRatings) {
			continue
		}
		if !matchesAllowList(b, allowedCategories, allowedTags, allowedMoods, allowedContentRatings) {
			continue
		}
		if !withinAgeRating(b, maxAge) {
			continue
		}
		out = append(out, b)
	}
	return out
}

func valuesFor(restrictions []ContentRestriction, typ, mode string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, r := range restrictions {
		if strings.EqualFold(r.RestrictionType, typ) && strings.EqualFold(r.Mode, mode) {
			out[strings.ToLower(r.Value)] = struct{}{}
		}
	}
	return out
}

func maxAgeExclude(restrictions []ContentRestriction) *int {
	var min *int
	for _, r := range restrictions {
		if !strings.EqualFold(r.RestrictionType, "AGE_RATING") || !strings.EqualFold(r.Mode, "EXCLUDE") {
			continue
		}
		v, err := strconv.Atoi(strings.TrimSpace(r.Value))
		if err != nil {
			continue
		}
		if min == nil || v < *min {
			vv := v
			min = &vv
		}
	}
	return min
}

func hasExcludedContent(b model.Book, cats, tags, moods, ratings map[string]struct{}) bool {
	md := b.Metadata
	if md == nil {
		return false
	}
	if len(cats) > 0 {
		for _, c := range md.Categories {
			if _, ok := cats[strings.ToLower(c)]; ok {
				return true
			}
		}
	}
	if len(tags) > 0 {
		for _, t := range md.Tags {
			if _, ok := tags[strings.ToLower(t)]; ok {
				return true
			}
		}
	}
	if len(moods) > 0 {
		for _, m := range md.Moods {
			if _, ok := moods[strings.ToLower(m)]; ok {
				return true
			}
		}
	}
	if len(ratings) > 0 && md.ContentRating != "" {
		if _, ok := ratings[strings.ToLower(md.ContentRating)]; ok {
			return true
		}
	}
	return false
}

func matchesAllowList(b model.Book, cats, tags, moods, ratings map[string]struct{}) bool {
	if len(cats) == 0 && len(tags) == 0 && len(moods) == 0 && len(ratings) == 0 {
		return true
	}
	md := b.Metadata
	if md == nil {
		return false
	}
	if len(cats) > 0 {
		ok := false
		for _, c := range md.Categories {
			if _, hit := cats[strings.ToLower(c)]; hit {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(tags) > 0 {
		ok := false
		for _, t := range md.Tags {
			if _, hit := tags[strings.ToLower(t)]; hit {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(moods) > 0 {
		ok := false
		for _, m := range md.Moods {
			if _, hit := moods[strings.ToLower(m)]; hit {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(ratings) > 0 {
		if md.ContentRating == "" {
			return false
		}
		if _, hit := ratings[strings.ToLower(md.ContentRating)]; !hit {
			return false
		}
	}
	return true
}

func withinAgeRating(b model.Book, maxAge *int) bool {
	if maxAge == nil {
		return true
	}
	md := b.Metadata
	if md == nil || md.AgeRating == nil {
		return true
	}
	return *md.AgeRating < *maxAge
}
