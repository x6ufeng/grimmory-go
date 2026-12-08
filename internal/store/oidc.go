package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/auth"
	"golang.org/x/crypto/bcrypt"
)

type OIDCSession struct {
	State        string
	Nonce        string
	CodeVerifier string
	ExpiresAt    string
}

func (s *Store) SaveOIDCSession(ctx context.Context, sess OIDCSession) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO oidc_session (state, nonce, code_verifier, expires_at) VALUES (?, ?, ?, ?)`,
		sess.State, sess.Nonce, sess.CodeVerifier, sess.ExpiresAt)
	return err
}

func (s *Store) TakeOIDCSession(ctx context.Context, state string) (*OIDCSession, error) {
	var sess OIDCSession
	err := s.DB.QueryRowContext(ctx, `SELECT state, nonce, code_verifier, expires_at FROM oidc_session WHERE state=?`, state).
		Scan(&sess.State, &sess.Nonce, &sess.CodeVerifier, &sess.ExpiresAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM oidc_session WHERE state=?`, state)
	if sess.ExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339, sess.ExpiresAt); err == nil && time.Now().After(t) {
			return nil, ErrNotFound
		}
	}
	return &sess, nil
}

// FindOrCreateOIDCUser locates a user by issuer+subject or verified email, or provisions one.
func (s *Store) FindOrCreateOIDCUser(ctx context.Context, issuer, subject, email, name, username string, emailVerified bool) (*UserRow, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM users WHERE oidc_issuer=? AND oidc_subject=?`, issuer, subject).Scan(&id)
	if err == nil {
		return s.GetUserByID(ctx, id)
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	if emailVerified && email != "" {
		if u, err := s.GetUserByEmail(ctx, email); err == nil {
			_, _ = s.DB.ExecContext(ctx, `UPDATE users SET oidc_issuer=?, oidc_subject=?, provisioning_method=COALESCE(NULLIF(provisioning_method,''),'OIDC') WHERE id=?`,
				issuer, subject, u.ID)
			return s.GetUserByID(ctx, u.ID)
		}
	}
	if username == "" {
		if email != "" {
			username = email
		} else {
			username = "oidc-" + subject
		}
	}
	if name == "" {
		name = username
	}
	// Unique username: append a short suffix on collision.
	base := username
	for i := 0; i < 8; i++ {
		var exists int
		_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM users WHERE username=?`, username).Scan(&exists)
		if exists == 0 {
			break
		}
		username = fmt.Sprintf("%s-%d", base, i+1)
	}
	randPw := make([]byte, 16)
	_, _ = rand.Read(randPw)
	hash, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(randPw)), 10)
	if err != nil {
		return nil, err
	}
	_ = auth.MD5Hex
	res, err := s.DB.ExecContext(ctx, `INSERT INTO users (username, password_hash, is_default_password, name, email, locale, provisioning_method, oidc_subject, oidc_issuer)
		VALUES (?, ?, 0, ?, ?, 'zh', 'OIDC', ?, ?)`, username, string(hash), name, emptyNil(email), subject, issuer)
	if err != nil {
		return nil, err
	}
	uid, _ := res.LastInsertId()
	// Non-admin default permissions (can download / sync).
	_, err = s.DB.ExecContext(ctx, `INSERT INTO user_permissions (
		user_id, permission_admin, permission_upload, permission_download, permission_edit_metadata,
		permission_manipulate_library, permission_email_book, permission_delete_book,
		permission_sync_koreader, permission_sync_kobo, permission_access_opds)
		VALUES (?, 0, 0, 1, 0, 0, 0, 0, 1, 1, 1)`, uid)
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(ctx, uid)
}

func (s *Store) FindUserIDsByOIDCSubject(ctx context.Context, issuer, subject string) ([]int64, error) {
	q := `SELECT id FROM users WHERE oidc_subject=?`
	args := []any{subject}
	if issuer != "" {
		q += ` AND (oidc_issuer=? OR oidc_issuer IS NULL OR oidc_issuer='')`
		args = append(args, issuer)
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) RevokeRefreshTokensForUser(ctx context.Context, userID int64) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE refresh_token SET revoked=1 WHERE user_id=? AND revoked=0`, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
