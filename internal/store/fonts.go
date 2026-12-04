package store

import (
	"context"
	"database/sql"
	"os"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

func (s *Store) ListCustomFonts(ctx context.Context, userID int64) ([]model.CustomFont, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, font_name, original_file_name, format, file_size, uploaded_at
		FROM custom_font WHERE user_id=? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.CustomFont{}
	for rows.Next() {
		var f model.CustomFont
		var uploaded string
		if err := rows.Scan(&f.ID, &f.FontName, &f.OriginalFileName, &f.Format, &f.FileSize, &uploaded); err != nil {
			return nil, err
		}
		f.UploadedAt = formatFontTime(uploaded)
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) CreateCustomFont(ctx context.Context, userID int64, font model.CustomFont, filePath string) (model.CustomFont, error) {
	uploaded := time.Now().UTC().Format(time.RFC3339)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO custom_font
		(user_id, font_name, original_file_name, format, file_size, file_path, uploaded_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		userID, font.FontName, font.OriginalFileName, font.Format, font.FileSize, filePath, uploaded)
	if err != nil {
		return model.CustomFont{}, err
	}
	id, _ := res.LastInsertId()
	font.ID = id
	font.UploadedAt = uploaded
	return font, nil
}

func (s *Store) GetCustomFont(ctx context.Context, userID, fontID int64) (model.CustomFont, string, error) {
	var f model.CustomFont
	var path, uploaded string
	err := s.DB.QueryRowContext(ctx, `SELECT id, font_name, original_file_name, format, file_size, file_path, uploaded_at
		FROM custom_font WHERE id=? AND user_id=?`, fontID, userID).
		Scan(&f.ID, &f.FontName, &f.OriginalFileName, &f.Format, &f.FileSize, &path, &uploaded)
	if err == sql.ErrNoRows {
		return model.CustomFont{}, "", ErrNotFound
	}
	if err != nil {
		return model.CustomFont{}, "", err
	}
	f.UploadedAt = formatFontTime(uploaded)
	return f, path, nil
}

func (s *Store) DeleteCustomFont(ctx context.Context, userID, fontID int64) (string, error) {
	_, path, err := s.GetCustomFont(ctx, userID, fontID)
	if err != nil {
		return "", err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM custom_font WHERE id=? AND user_id=?`, fontID, userID); err != nil {
		return "", err
	}
	return path, nil
}

func formatFontTime(raw string) string {
	if raw == "" {
		return raw
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	if t, err := time.Parse("2006-01-02 15:04:05", raw); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return raw
}

// RemoveFontFile deletes the stored font bytes. Missing files are ignored.
func RemoveFontFile(path string) {
	if path != "" {
		_ = os.Remove(path)
	}
}
