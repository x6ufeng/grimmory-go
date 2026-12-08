package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

type EmailProviderRow struct {
	model.EmailProvider
	Password string `json:"-"`
}

func parseAuthType(authType string) bool {
	s := strings.TrimSpace(authType)
	return s != "" && !strings.EqualFold(s, "NONE") && !strings.EqualFold(s, "false")
}

func (s *Store) ListEmailProviders(ctx context.Context, userID int64) ([]model.EmailProvider, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, name, host, port, username, from_address, auth_type, starttls, shared, is_default
		FROM email_provider_v2 WHERE user_id=? OR shared=1 ORDER BY is_default DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.EmailProvider
	for rows.Next() {
		var p model.EmailProvider
		var user, from, auth sql.NullString
		var start, shared, def int
		if err := rows.Scan(&p.ID, &p.UserID, &p.Name, &p.Host, &p.Port, &user, &from, &auth, &start, &shared, &def); err != nil {
			return nil, err
		}
		p.Username, p.FromAddress = user.String, from.String
		p.Auth = parseAuthType(auth.String)
		p.StartTLS, p.Shared, p.DefaultProvider = start != 0, shared != 0, def != 0
		out = append(out, p)
	}
	if out == nil {
		out = []model.EmailProvider{}
	}
	return out, rows.Err()
}

func (s *Store) GetEmailProvider(ctx context.Context, userID, id int64) (*EmailProviderRow, error) {
	var p EmailProviderRow
	var user, from, auth, pass sql.NullString
	var start, shared, def int
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, name, host, port, username, password, from_address, auth_type, starttls, shared, is_default
		FROM email_provider_v2 WHERE id=? AND (user_id=? OR shared=1)`, id, userID).
		Scan(&p.ID, &p.UserID, &p.Name, &p.Host, &p.Port, &user, &pass, &from, &auth, &start, &shared, &def)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Username, p.Password, p.FromAddress = user.String, pass.String, from.String
	p.Auth = parseAuthType(auth.String)
	p.StartTLS, p.Shared, p.DefaultProvider = start != 0, shared != 0, def != 0
	return &p, nil
}

func (s *Store) DefaultEmailProvider(ctx context.Context, userID int64) (*EmailProviderRow, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM email_provider_v2 WHERE (user_id=? OR shared=1) ORDER BY (user_id=? AND is_default=1) DESC, is_default DESC, (user_id=?) DESC, id LIMIT 1`, userID, userID, userID).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetEmailProvider(ctx, userID, id)
}

func (s *Store) SaveEmailProvider(ctx context.Context, userID int64, p EmailProviderRow) (*model.EmailProvider, error) {
	if p.DefaultProvider {
		_, _ = s.DB.ExecContext(ctx, `UPDATE email_provider_v2 SET is_default=0 WHERE user_id=?`, userID)
	}
	authType := ""
	if p.Auth {
		authType = "PLAIN"
	}
	if p.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO email_provider_v2 (user_id, name, host, port, username, password, from_address, auth_type, starttls, shared, is_default)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			userID, p.Name, p.Host, p.Port, emptyNil(p.Username), emptyNil(p.Password), emptyNil(p.FromAddress), emptyNil(authType),
			boolInt(p.StartTLS), boolInt(p.Shared), boolInt(p.DefaultProvider))
		if err != nil {
			return nil, err
		}
		p.ID, _ = res.LastInsertId()
	} else {
		_, err := s.DB.ExecContext(ctx, `UPDATE email_provider_v2 SET name=?, host=?, port=?, username=?,
			password=CASE WHEN ? != '' THEN ? ELSE password END,
			from_address=?, auth_type=?, starttls=?, shared=?, is_default=?
			WHERE id=? AND user_id=?`,
			p.Name, p.Host, p.Port, emptyNil(p.Username), p.Password, p.Password,
			emptyNil(p.FromAddress), emptyNil(authType), boolInt(p.StartTLS), boolInt(p.Shared), boolInt(p.DefaultProvider),
			p.ID, userID)
		if err != nil {
			return nil, err
		}
	}
	got, err := s.GetEmailProvider(ctx, userID, p.ID)
	if err != nil {
		return nil, err
	}
	return &got.EmailProvider, nil
}

func (s *Store) DeleteEmailProvider(ctx context.Context, userID, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM email_provider_v2 WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListEmailRecipients(ctx context.Context, userID int64) ([]model.EmailRecipient, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, email, is_default FROM email_recipient_v2 WHERE user_id=? ORDER BY is_default DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.EmailRecipient
	for rows.Next() {
		var r model.EmailRecipient
		var def int
		if err := rows.Scan(&r.ID, &r.Name, &r.Email, &def); err != nil {
			return nil, err
		}
		r.DefaultRecipient = def != 0
		out = append(out, r)
	}
	if out == nil {
		out = []model.EmailRecipient{}
	}
	return out, rows.Err()
}

func (s *Store) GetEmailRecipient(ctx context.Context, userID, id int64) (*model.EmailRecipient, error) {
	var r model.EmailRecipient
	var def int
	err := s.DB.QueryRowContext(ctx, `SELECT id, name, email, is_default FROM email_recipient_v2 WHERE id=? AND user_id=?`, id, userID).
		Scan(&r.ID, &r.Name, &r.Email, &def)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.DefaultRecipient = def != 0
	return &r, nil
}

func (s *Store) SaveEmailRecipient(ctx context.Context, userID int64, r model.EmailRecipient) (*model.EmailRecipient, error) {
	if r.DefaultRecipient {
		_, _ = s.DB.ExecContext(ctx, `UPDATE email_recipient_v2 SET is_default=0 WHERE user_id=?`, userID)
	}
	if r.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO email_recipient_v2 (user_id, name, email, is_default) VALUES (?, ?, ?, ?)`,
			userID, r.Name, r.Email, boolInt(r.DefaultRecipient))
		if err != nil {
			return nil, err
		}
		r.ID, _ = res.LastInsertId()
	} else {
		_, err := s.DB.ExecContext(ctx, `UPDATE email_recipient_v2 SET name=?, email=?, is_default=? WHERE id=? AND user_id=?`,
			r.Name, r.Email, boolInt(r.DefaultRecipient), r.ID, userID)
		if err != nil {
			return nil, err
		}
	}
	return s.GetEmailRecipient(ctx, userID, r.ID)
}

func (s *Store) DeleteEmailRecipient(ctx context.Context, userID, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM email_recipient_v2 WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
