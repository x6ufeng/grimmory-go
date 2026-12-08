// Package store is the persistence layer.
//
// The concrete Store talks to SQLite. Its exported methods are the contract
// a future Postgres backend would implement; only SQLite is provided now.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/auth"
	"github.com/x6ufeng/grimmory-go/internal/model"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrConflict      = errors.New("conflict")
	ErrSetupComplete = errors.New("setup already completed")
)

type Store struct {
	DB *sql.DB
}

func New(db *sql.DB) *Store { return &Store{DB: db} }

func (s *Store) UserCount(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n)
	return n, err
}

func (s *Store) EnsureJWTSecret(ctx context.Context) (string, error) {
	var secret string
	err := s.DB.QueryRowContext(ctx, "SELECT secret FROM jwt_secret ORDER BY id DESC LIMIT 1").Scan(&secret)
	if err == nil && len(secret) >= auth.MinSecretBytes {
		return secret, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}
	secret, err = auth.GenerateSecret()
	if err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, "INSERT INTO jwt_secret (secret) VALUES (?)", secret)
	return secret, err
}

func (s *Store) CreateInitialAdmin(ctx context.Context, req model.InitialUserRequest) (int64, error) {
	n, err := s.UserCount(ctx)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, ErrSetupComplete
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		return 0, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO users (username, password_hash, is_default_password, name, email, locale, provisioning_method)
		VALUES (?, ?, 0, ?, ?, 'zh', 'LOCAL')`, req.Username, hash, req.Name, req.Email)
	if err != nil {
		if isDup(err) {
			return 0, ErrConflict
		}
		return 0, err
	}
	id, _ := res.LastInsertId()
	if err := insertPermissions(ctx, tx, id, model.AdminPermissions()); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (s *Store) CreateUser(ctx context.Context, req model.UserCreateRequest, perms model.Permissions, libraryIDs []int64) (int64, error) {
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		return 0, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO users (username, password_hash, is_default_password, name, email, locale, provisioning_method)
		VALUES (?, ?, 1, ?, ?, 'zh', 'LOCAL')`, req.Username, hash, req.Name, req.Email)
	if err != nil {
		if isDup(err) {
			return 0, ErrConflict
		}
		return 0, err
	}
	id, _ := res.LastInsertId()
	if err := insertPermissions(ctx, tx, id, perms); err != nil {
		return 0, err
	}
	for _, lid := range libraryIDs {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO user_library_mapping (user_id, library_id) VALUES (?, ?)", id, lid); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func insertPermissions(ctx context.Context, tx *sql.Tx, userID int64, p model.Permissions) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO user_permissions (
		user_id, permission_admin, permission_upload, permission_download, permission_edit_metadata,
		permission_manipulate_library, permission_email_book, permission_delete_book, permission_sync_koreader,
		permission_sync_kobo, permission_access_opds, permission_manage_metadata_config, permission_access_bookdrop,
		permission_access_library_stats, permission_access_user_stats, permission_access_task_manager,
		permission_manage_global_preferences, permission_manage_icons, permission_manage_fonts, permission_demo_user,
		permission_bulk_auto_fetch_metadata, permission_bulk_custom_fetch_metadata, permission_bulk_edit_metadata,
		permission_bulk_regenerate_cover, permission_move_organize_files, permission_bulk_lock_unlock_metadata,
		permission_bulk_reset_booklore_read_progress, permission_bulk_reset_koreader_read_progress,
		permission_bulk_reset_book_read_status
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		userID, p.Admin, p.CanUpload, p.CanDownload, p.CanEditMetadata, p.CanManageLibrary,
		p.CanEmailBook, p.CanDeleteBook, p.CanSyncKoReader, p.CanSyncKobo, p.CanAccessOpds,
		p.CanManageMetadataConfig, p.CanAccessBookdrop, p.CanAccessLibraryStats, p.CanAccessUserStats,
		p.CanAccessTaskManager, p.CanManageGlobalPreferences, p.CanManageIcons, p.CanManageFonts, p.DemoUser,
		p.CanBulkAutoFetchMetadata, p.CanBulkCustomFetchMetadata, p.CanBulkEditMetadata, p.CanBulkRegenerateCover,
		p.CanMoveOrganizeFiles, p.CanBulkLockUnlockMetadata, p.CanBulkResetBookloreReadProgress,
		p.CanBulkResetKoReaderReadProgress, p.CanBulkResetBookReadStatus,
	)
	return err
}

type UserRow struct {
	ID                int64
	Username          string
	PasswordHash      string
	IsDefaultPassword bool
	Name              string
	Email             sql.NullString
	Locale            string
	Theme             string
	ThemeAccent       sql.NullString
	ThemeSyncEnabled  bool
	UIFont            string
	Provisioning      string
	OIDCSubject       sql.NullString
	Permissions       model.Permissions
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*UserRow, error) {
	return s.scanUser(ctx, `u.username = ?`, username)
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (*UserRow, error) {
	return s.scanUser(ctx, `u.id = ?`, id)
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (*UserRow, error) {
	return s.scanUser(ctx, `u.email = ?`, email)
}

func (s *Store) scanUser(ctx context.Context, where string, arg any) (*UserRow, error) {
	q := `SELECT u.id, u.username, u.password_hash, u.is_default_password, u.name, u.email, u.locale, u.theme,
		u.theme_accent, u.theme_sync_enabled, u.ui_font, u.provisioning_method,
		COALESCE(p.permission_admin,0), COALESCE(p.permission_upload,0), COALESCE(p.permission_download,0),
		COALESCE(p.permission_edit_metadata,0), COALESCE(p.permission_manipulate_library,0), COALESCE(p.permission_email_book,0),
		COALESCE(p.permission_delete_book,0), COALESCE(p.permission_sync_koreader,0), COALESCE(p.permission_sync_kobo,0),
		COALESCE(p.permission_access_opds,0), COALESCE(p.permission_manage_metadata_config,0), COALESCE(p.permission_access_bookdrop,0),
		COALESCE(p.permission_access_library_stats,0), COALESCE(p.permission_access_user_stats,0), COALESCE(p.permission_access_task_manager,0),
		COALESCE(p.permission_manage_global_preferences,0), COALESCE(p.permission_manage_icons,0), COALESCE(p.permission_manage_fonts,0),
		COALESCE(p.permission_demo_user,0), COALESCE(p.permission_bulk_auto_fetch_metadata,0), COALESCE(p.permission_bulk_custom_fetch_metadata,0),
		COALESCE(p.permission_bulk_edit_metadata,0), COALESCE(p.permission_bulk_regenerate_cover,0), COALESCE(p.permission_move_organize_files,0),
		COALESCE(p.permission_bulk_lock_unlock_metadata,0), COALESCE(p.permission_bulk_reset_booklore_read_progress,0),
		COALESCE(p.permission_bulk_reset_koreader_read_progress,0), COALESCE(p.permission_bulk_reset_book_read_status,0)
	FROM users u LEFT JOIN user_permissions p ON p.user_id = u.id WHERE ` + where
	u := &UserRow{}
	err := s.DB.QueryRowContext(ctx, q, arg).Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.IsDefaultPassword, &u.Name, &u.Email, &u.Locale, &u.Theme,
		&u.ThemeAccent, &u.ThemeSyncEnabled, &u.UIFont, &u.Provisioning,
		&u.Permissions.Admin, &u.Permissions.CanUpload, &u.Permissions.CanDownload, &u.Permissions.CanEditMetadata,
		&u.Permissions.CanManageLibrary, &u.Permissions.CanEmailBook, &u.Permissions.CanDeleteBook,
		&u.Permissions.CanSyncKoReader, &u.Permissions.CanSyncKobo, &u.Permissions.CanAccessOpds,
		&u.Permissions.CanManageMetadataConfig, &u.Permissions.CanAccessBookdrop, &u.Permissions.CanAccessLibraryStats,
		&u.Permissions.CanAccessUserStats, &u.Permissions.CanAccessTaskManager, &u.Permissions.CanManageGlobalPreferences,
		&u.Permissions.CanManageIcons, &u.Permissions.CanManageFonts, &u.Permissions.DemoUser,
		&u.Permissions.CanBulkAutoFetchMetadata, &u.Permissions.CanBulkCustomFetchMetadata, &u.Permissions.CanBulkEditMetadata,
		&u.Permissions.CanBulkRegenerateCover, &u.Permissions.CanMoveOrganizeFiles, &u.Permissions.CanBulkLockUnlockMetadata,
		&u.Permissions.CanBulkResetBookloreReadProgress, &u.Permissions.CanBulkResetKoReaderReadProgress,
		&u.Permissions.CanBulkResetBookReadStatus,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Permissions.CanBulkResetGrimmoryReadProgress = u.Permissions.CanBulkResetBookloreReadProgress
	return u, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]*UserRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	var out []*UserRow
	for _, id := range ids {
		u, err := s.GetUserByID(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

func (u *UserRow) ToDTO(libs []model.Library, settings map[string]any) model.User {
	email := ""
	if u.Email.Valid {
		email = u.Email.String
	}
	var accent *string
	if u.ThemeAccent.Valid {
		v := u.ThemeAccent.String
		accent = &v
	}
	if settings == nil {
		settings = map[string]any{}
	}
	if libs == nil {
		libs = []model.Library{}
	}
	perms := u.Permissions
	if perms.Admin {
		perms.CanSyncKobo = true
	}
	return model.User{
		ID: u.ID, Username: u.Username, IsDefaultPassword: u.IsDefaultPassword,
		Name: u.Name, Email: email, Locale: u.Locale, Theme: u.Theme, ThemeAccent: accent,
		ThemeSyncEnabled: u.ThemeSyncEnabled, UIFont: u.UIFont, ProvisioningMethod: u.Provisioning,
		AssignedLibraries: libs, Permissions: perms, UserSettings: settings,
	}
}

func (s *Store) UserLibraries(ctx context.Context, userID int64, admin bool) ([]model.Library, error) {
	if admin {
		return s.ListLibraries(ctx)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT library_id FROM user_library_mapping WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	var out []model.Library
	for _, id := range ids {
		lib, err := s.GetLibrary(ctx, id)
		if err == nil {
			out = append(out, *lib)
		}
	}
	if out == nil {
		out = []model.Library{}
	}
	return out, nil
}

func (s *Store) UserSettings(ctx context.Context, userID int64) (map[string]any, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT setting_key, setting_value FROM user_settings WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		var parsed any
		if json.Unmarshal([]byte(v), &parsed) == nil {
			out[k] = parsed
		} else {
			out[k] = v
		}
	}
	return out, rows.Err()
}

func (s *Store) UpsertUserSetting(ctx context.Context, userID int64, key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO user_settings (user_id, setting_key, setting_value) VALUES (?, ?, ?)
		ON CONFLICT(user_id, setting_key) DO UPDATE SET setting_value = excluded.setting_value`, userID, key, string(b))
	return err
}

func (s *Store) UpdateProfile(ctx context.Context, userID int64, name, email, locale, theme, uiFont *string, themeAccent *string, themeSync *bool) error {
	u, err := s.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if name != nil {
		u.Name = *name
	}
	if email != nil {
		u.Email = sql.NullString{String: *email, Valid: *email != ""}
	}
	if locale != nil {
		u.Locale = *locale
	}
	if theme != nil {
		u.Theme = *theme
	}
	if uiFont != nil {
		u.UIFont = *uiFont
	}
	accent := u.ThemeAccent
	if themeAccent != nil {
		accent = sql.NullString{String: *themeAccent, Valid: *themeAccent != ""}
	}
	sync := u.ThemeSyncEnabled
	if themeSync != nil {
		sync = *themeSync
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE users SET name=?, email=?, locale=?, theme=?, theme_accent=?, theme_sync_enabled=?, ui_font=? WHERE id=?`,
		u.Name, nullStr(u.Email), u.Locale, u.Theme, nullStr(accent), sync, u.UIFont, userID)
	return err
}

func (s *Store) ChangePassword(ctx context.Context, userID int64, newPassword string, markDefault bool) error {
	hash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE users SET password_hash=?, is_default_password=? WHERE id=?`, hash, markDefault, userID)
	return err
}

func (s *Store) DeleteUser(ctx context.Context, userID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM users WHERE id=?`, userID)
	return err
}

func (s *Store) UpdatePermissions(ctx context.Context, userID int64, p model.Permissions) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE user_permissions SET
		permission_admin=?, permission_upload=?, permission_download=?, permission_edit_metadata=?,
		permission_manipulate_library=?, permission_email_book=?, permission_delete_book=?, permission_sync_koreader=?,
		permission_sync_kobo=?, permission_access_opds=?, permission_manage_metadata_config=?, permission_access_bookdrop=?,
		permission_access_library_stats=?, permission_access_user_stats=?, permission_access_task_manager=?,
		permission_manage_global_preferences=?, permission_manage_icons=?, permission_manage_fonts=?, permission_demo_user=?,
		permission_bulk_auto_fetch_metadata=?, permission_bulk_custom_fetch_metadata=?, permission_bulk_edit_metadata=?,
		permission_bulk_regenerate_cover=?, permission_move_organize_files=?, permission_bulk_lock_unlock_metadata=?,
		permission_bulk_reset_booklore_read_progress=?, permission_bulk_reset_koreader_read_progress=?,
		permission_bulk_reset_book_read_status=? WHERE user_id=?`,
		p.Admin, p.CanUpload, p.CanDownload, p.CanEditMetadata, p.CanManageLibrary, p.CanEmailBook, p.CanDeleteBook,
		p.CanSyncKoReader, p.CanSyncKobo, p.CanAccessOpds, p.CanManageMetadataConfig, p.CanAccessBookdrop,
		p.CanAccessLibraryStats, p.CanAccessUserStats, p.CanAccessTaskManager, p.CanManageGlobalPreferences,
		p.CanManageIcons, p.CanManageFonts, p.DemoUser, p.CanBulkAutoFetchMetadata, p.CanBulkCustomFetchMetadata,
		p.CanBulkEditMetadata, p.CanBulkRegenerateCover, p.CanMoveOrganizeFiles, p.CanBulkLockUnlockMetadata,
		p.CanBulkResetBookloreReadProgress, p.CanBulkResetKoReaderReadProgress, p.CanBulkResetBookReadStatus, userID)
	return err
}

func (s *Store) SetUserLibraries(ctx context.Context, userID int64, libraryIDs []int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_library_mapping WHERE user_id=?`, userID); err != nil {
		return err
	}
	for _, id := range libraryIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_library_mapping (user_id, library_id) VALUES (?, ?)`, userID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) AssignLibraryToAllAdmins(ctx context.Context, libraryID int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO user_library_mapping (user_id, library_id)
		SELECT user_id, ? FROM user_permissions WHERE permission_admin = 1`, libraryID)
	return err
}

// Refresh tokens
func (s *Store) CreateRefreshToken(ctx context.Context, userID int64) (string, error) {
	tok := auth.NewRefreshToken()
	exp := time.Now().UTC().Add(auth.RefreshTokenTTL).Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO refresh_token (token, user_id, expiry_date) VALUES (?, ?, ?)`, tok, userID, exp)
	return tok, err
}

func (s *Store) RotateRefreshToken(ctx context.Context, old string) (userID int64, next string, err error) {
	var expStr string
	var revoked bool
	err = s.DB.QueryRowContext(ctx, `SELECT user_id, expiry_date, revoked FROM refresh_token WHERE token=?`, old).Scan(&userID, &expStr, &revoked)
	exp, parseErr := time.Parse(time.RFC3339, expStr)
	if parseErr != nil {
		exp, parseErr = time.Parse("2006-01-02 15:04:05", expStr)
	}
	if err == sql.ErrNoRows || revoked || parseErr != nil || time.Now().After(exp) {
		return 0, "", ErrNotFound
	}
	if err != nil {
		return 0, "", err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE refresh_token SET revoked=1 WHERE token=?`, old); err != nil {
		return 0, "", err
	}
	next, err = s.CreateRefreshToken(ctx, userID)
	return userID, next, err
}

func (s *Store) RevokeRefreshToken(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE refresh_token SET revoked=1 WHERE token=?`, token)
	return err
}

func isDup(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "duplicate")
}

func nullStr(n sql.NullString) any {
	if n.Valid {
		return n.String
	}
	return nil
}
