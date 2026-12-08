package store

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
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
		if username != "" && passwordMD5 != "" {
			_, _ = s.DB.ExecContext(ctx, `UPDATE koreader_user SET username=?, password_md5=?, password=?, updated_at=datetime('now'), sync_enabled=1 WHERE id=?`,
				username, passwordMD5, passwordMD5, id)
		} else if passwordMD5 != "" {
			_, _ = s.DB.ExecContext(ctx, `UPDATE koreader_user SET password_md5=?, password=?, updated_at=datetime('now'), sync_enabled=1 WHERE id=?`,
				passwordMD5, passwordMD5, id)
		} else if username != "" {
			_, _ = s.DB.ExecContext(ctx, `UPDATE koreader_user SET username=?, updated_at=datetime('now') WHERE id=?`,
				username, id)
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
	var u *UserRow
	var kid sql.NullInt64
	var stored sql.NullString
	var syncEnabled bool
	var blUserID sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id, booklore_user_id, password_md5, sync_enabled FROM koreader_user WHERE username=?`, username).
		Scan(&kid, &blUserID, &stored, &syncEnabled)
	if err != nil || !kid.Valid || !blUserID.Valid {
		// Fall back to looking up by Grimmory username.
		gu, gerr := s.GetUserByUsername(ctx, username)
		if gerr != nil {
			return nil, 0, ErrNotFound
		}
		u = gu
		err = s.DB.QueryRowContext(ctx, `SELECT id, password_md5, sync_enabled FROM koreader_user WHERE booklore_user_id=?`, u.ID).
			Scan(&kid, &stored, &syncEnabled)
		if err != nil || !kid.Valid {
			return nil, 0, ErrNotFound
		}
	} else {
		gu, gerr := s.GetUserByID(ctx, blUserID.Int64)
		if gerr != nil {
			return nil, 0, ErrNotFound
		}
		u = gu
	}
	if !u.Permissions.Admin && !u.Permissions.CanSyncKoReader {
		return nil, 0, ErrNotFound
	}
	if !syncEnabled || !stored.Valid {
		return nil, 0, ErrNotFound
	}
	key = strings.ToLower(strings.TrimSpace(key))
	storedHex := strings.ToLower(strings.TrimSpace(stored.String))
	if len(storedHex) == 0 || len(storedHex) != len(key) || subtle.ConstantTimeCompare([]byte(storedHex), []byte(key)) != 1 {
		return nil, 0, ErrNotFound
	}
	return u, kid.Int64, nil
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
	if err != nil {
		return err
	}
	if p.BookID != nil {
		var userID int64
		var syncWithGrimmory int
		if qerr := s.DB.QueryRowContext(ctx, `SELECT booklore_user_id, COALESCE(sync_progress_with_grimmory, 1) FROM koreader_user WHERE id=?`, koreaderUserID).Scan(&userID, &syncWithGrimmory); qerr == nil && userID > 0 && syncWithGrimmory != 0 {
			pct := p.Percentage
			if pct > 0 && pct <= 1.0 {
				pct *= 100.0
			}
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			krJSON, _ := json.Marshal(map[string]any{
				"progress":   p.Progress,
				"percentage": pct,
				"device":     p.Device,
				"timestamp":  time.Now().Unix(),
			})
			var curStatus sql.NullString
			_ = s.DB.QueryRowContext(ctx, `SELECT read_status FROM user_book_progress WHERE user_id=? AND book_id=?`, userID, *p.BookID).Scan(&curStatus)
			nextStatus := curStatus.String
			if pct >= 99.5 {
				nextStatus = "READ"
			} else if pct > 0 && nextStatus != "READ" {
				nextStatus = "READING"
			} else if nextStatus == "" {
				nextStatus = "UNREAD"
			}
			var dateFin any
			if nextStatus == "READ" && curStatus.String != "READ" {
				dateFin = time.Now().UTC().Format(time.RFC3339)
			}
			_, _ = s.DB.ExecContext(ctx, `INSERT INTO user_book_progress (user_id, book_id, koreader_progress_json, progress_percent, read_status, last_read_time, date_finished)
				VALUES (?, ?, ?, ?, ?, datetime('now'), ?)
				ON CONFLICT(user_id, book_id) DO UPDATE SET
					koreader_progress_json=excluded.koreader_progress_json,
					progress_percent=excluded.progress_percent,
					read_status=CASE WHEN user_book_progress.read_status='READ' THEN 'READ' ELSE excluded.read_status END,
					last_read_time=datetime('now'),
					date_finished=COALESCE(user_book_progress.date_finished, excluded.date_finished)`,
				userID, *p.BookID, string(krJSON), pct, nextStatus, dateFin)
		}
	}
	return nil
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
	dto.SyncProgressWithGrimmory = true
	var enabled, syncGrimmory int
	var kid int64
	var storedUser string
	err := s.DB.QueryRowContext(ctx, `SELECT id, username, sync_enabled, COALESCE(sync_progress_with_grimmory, 1) FROM koreader_user WHERE booklore_user_id=? OR username=?`, userID, username).
		Scan(&kid, &storedUser, &enabled, &syncGrimmory)
	if err == sql.ErrNoRows {
		return dto, nil
	}
	if err != nil {
		return dto, err
	}
	dto.ID = kid
	if storedUser != "" {
		dto.Username = storedUser
	}
	dto.SyncEnabled = enabled != 0
	dto.SyncProgressWithGrimmory = syncGrimmory != 0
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
