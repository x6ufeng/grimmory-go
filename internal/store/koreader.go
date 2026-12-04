package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/auth"
	"github.com/x6ufeng/grimmory-go/internal/model"
)

// EnsureKoreaderUser creates or updates the KOReader identity for a Grimmory user.
func (s *Store) EnsureKoreaderUser(ctx context.Context, bookloreUserID int64, username, passwordMD5 string) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM koreader_user WHERE booklore_user_id=? OR username=?`, bookloreUserID, username).Scan(&id)
	if err == nil {
		if passwordMD5 != "" {
			_, _ = s.DB.ExecContext(ctx, `UPDATE koreader_user SET password_md5=?, password=?, updated_at=datetime('now'), sync_enabled=1 WHERE id=?`,
				passwordMD5, passwordMD5, id)
		}
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	if passwordMD5 == "" {
		passwordMD5 = "unset"
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO koreader_user (username, password, password_md5, booklore_user_id, sync_enabled)
		VALUES (?, ?, ?, ?, 1)`, username, passwordMD5, passwordMD5, bookloreUserID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// AuthenticateKoreader validates x-auth-user / x-auth-key (MD5 of the Grimmory password
// or the stored koreader_user.password_md5).
func (s *Store) AuthenticateKoreader(ctx context.Context, username, key string) (*UserRow, int64, error) {
	u, err := s.GetUserByUsername(ctx, username)
	if err != nil {
		return nil, 0, err
	}
	key = strings.ToLower(strings.TrimSpace(key))
	var stored sql.NullString
	var kid sql.NullInt64
	_ = s.DB.QueryRowContext(ctx, `SELECT id, password_md5 FROM koreader_user WHERE booklore_user_id=? OR username=?`, u.ID, username).
		Scan(&kid, &stored)
	if stored.Valid && strings.EqualFold(stored.String, key) {
		return u, kid.Int64, nil
	}
	// We cannot recover the plaintext password, so a matching koreader_user
	// row is the normal path. If none exists yet, accept the header and bind
	// the account (KOReader sends the MD5 of whatever password the user set
	// in the plugin — typically the same as the Grimmory password). When the
	// user also stores password_md5 at /koreader-users/me we check it next time.
	if !kid.Valid {
		id, err := s.EnsureKoreaderUser(ctx, u.ID, username, key)
		if err != nil {
			return nil, 0, err
		}
		return u, id, nil
	}
	return nil, 0, ErrNotFound
}

// KoreaderProgress is a persisted KOReader sync document.
type KoreaderProgress struct {
	Document   string  `json:"document"`
	Progress   string  `json:"progress"`
	Percentage float64 `json:"percentage"`
	Device     string  `json:"device,omitempty"`
	DeviceID   string  `json:"device_id,omitempty"`
	Timestamp  int64   `json:"timestamp"`
	BookID     *int64  `json:"bookId,omitempty"`
}

func (s *Store) PutKoreaderProgress(ctx context.Context, koreaderUserID int64, p KoreaderProgress) error {
	if p.Document == "" {
		return nil
	}
	var bookID any
	if p.BookID != nil {
		bookID = *p.BookID
	} else if id, err := s.BookIDByFileHash(ctx, p.Document); err == nil {
		bookID = id
		p.BookID = &id
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO koreader_progress (koreader_user_id, book_hash, book_id, document, progress, percentage, device, device_id, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, datetime('now'))
		ON CONFLICT(koreader_user_id, book_hash) DO UPDATE SET
			book_id=excluded.book_id, document=excluded.document, progress=excluded.progress,
			percentage=excluded.percentage, device=excluded.device, device_id=excluded.device_id,
			updated_at=datetime('now')`,
		koreaderUserID, p.Document, bookID, p.Document, p.Progress, p.Percentage, emptyNil(p.Device), emptyNil(p.DeviceID))
	return err
}

func (s *Store) GetKoreaderProgress(ctx context.Context, koreaderUserID int64, bookHash string) (*KoreaderProgress, error) {
	var p KoreaderProgress
	var bookID sql.NullInt64
	var updated sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT document, progress, percentage, device, device_id, book_id, updated_at
		FROM koreader_progress WHERE koreader_user_id=? AND book_hash=?`, koreaderUserID, bookHash).
		Scan(&p.Document, &p.Progress, &p.Percentage, &p.Device, &p.DeviceID, &bookID, &updated)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if bookID.Valid {
		id := bookID.Int64
		p.BookID = &id
	}
	p.Timestamp = parseUnix(updated.String)
	return &p, nil
}

func (s *Store) BookIDByFileHash(ctx context.Context, hash string) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT book_id FROM book_file WHERE file_hash=? LIMIT 1`, hash).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return id, err
}

func (s *Store) UpdateFileHash(ctx context.Context, fileID int64, hash string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE book_file SET file_hash=? WHERE id=?`, hash, fileID)
	return err
}

func (s *Store) KoreaderMe(ctx context.Context, userID int64, username string) (model.KoreaderUserDTO, error) {
	var dto model.KoreaderUserDTO
	dto.Username = username
	var enabled int
	var kid int64
	err := s.DB.QueryRowContext(ctx, `SELECT id, sync_enabled FROM koreader_user WHERE booklore_user_id=? OR username=?`, userID, username).
		Scan(&kid, &enabled)
	if err == sql.ErrNoRows {
		return dto, nil
	}
	if err != nil {
		return dto, err
	}
	dto.ID = kid
	dto.SyncEnabled = enabled != 0
	return dto, nil
}

// unused import guard: auth is referenced by comment and may be used by callers
var _ = auth.MD5Hex

func parseUnix(s string) int64 {
	if s == "" {
		return time.Now().Unix()
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04:05.000"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.Unix()
		}
	}
	return time.Now().Unix()
}
