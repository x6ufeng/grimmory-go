package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/auth"
)

// --- Audit log ---

type AuditLogEntry struct {
	ID          int64   `json:"id"`
	UserID      *int64  `json:"userId,omitempty"`
	Username    string  `json:"username"`
	Action      string  `json:"action"`
	EntityType  string  `json:"entityType,omitempty"`
	EntityID    *int64  `json:"entityId,omitempty"`
	Description string  `json:"description,omitempty"`
	CreatedAt   string  `json:"createdAt"`
}

// LogAudit records an audit event; failures are swallowed (logged upstream).
func (s *Store) LogAudit(ctx context.Context, userID *int64, username, action, entityType string, entityID *int64, description string) {
	if len(description) > 1024 {
		description = description[:1024]
	}
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO audit_log (user_id, action, entity_type, entity_id, message) VALUES (?,?,?,?,?)`,
		userID, action, nullIfEmpty(entityType), entityID, description)
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type AuditFilter struct {
	Action   string
	UserID   *int64
	Username string
	From     string
	To       string
	Page     int
	Size     int
}

func (s *Store) ListAuditLogs(ctx context.Context, f AuditFilter) ([]AuditLogEntry, int, error) {
	where := []string{}
	args := []any{}
	if f.Action != "" {
		where = append(where, "a.action=?")
		args = append(args, f.Action)
	}
	if f.UserID != nil {
		where = append(where, "a.user_id=?")
		args = append(args, *f.UserID)
	}
	if f.Username != "" {
		where = append(where, "u.username=?")
		args = append(args, f.Username)
	}
	if f.From != "" {
		where = append(where, "a.created_at >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		where = append(where, "a.created_at <= ?")
		args = append(args, f.To)
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log a LEFT JOIN users u ON u.id=a.user_id`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Size <= 0 {
		f.Size = 25
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id, a.user_id, COALESCE(u.username,'system'), a.action, COALESCE(a.entity_type,''), a.entity_id, COALESCE(a.message,''), a.created_at
		FROM audit_log a LEFT JOIN users u ON u.id=a.user_id`+clause+` ORDER BY a.created_at DESC LIMIT ? OFFSET ?`,
		append(args, f.Size, f.Page*f.Size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AuditLogEntry{}
	for rows.Next() {
		var e AuditLogEntry
		var userID sql.NullInt64
		var entityID sql.NullInt64
		if err := rows.Scan(&e.ID, &userID, &e.Username, &e.Action, &e.EntityType, &entityID, &e.Description, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		if userID.Valid {
			e.UserID = &userID.Int64
		}
		if entityID.Valid {
			e.EntityID = &entityID.Int64
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

func (s *Store) AuditUsernames(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT u.username FROM audit_log a JOIN users u ON u.id=a.user_id WHERE a.user_id IS NOT NULL ORDER BY u.username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err == nil {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}

// --- OIDC group mappings ---

type OidcGroupMapping struct {
	ID           int64    `json:"id"`
	OidcGroup    string   `json:"oidcGroupClaim"`
	IsAdmin      bool     `json:"isAdmin"`
	Permissions  []string `json:"permissions"`
	LibraryIDs   []int64  `json:"libraryIds"`
	Description  string   `json:"description,omitempty"`
}

func (s *Store) ListOidcGroupMappings(ctx context.Context) ([]OidcGroupMapping, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, group_name, is_admin, COALESCE(permissions_json,''), COALESCE(library_ids_json,''), COALESCE(description,'') FROM oidc_group_mapping ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OidcGroupMapping{}
	for rows.Next() {
		var m OidcGroupMapping
		var perms, libs, desc string
		var admin bool
		if err := rows.Scan(&m.ID, &m.OidcGroup, &admin, &perms, &libs, &desc); err != nil {
			return nil, err
		}
		m.IsAdmin = admin
		m.Description = desc
		_ = json.Unmarshal([]byte(perms), &m.Permissions)
		_ = json.Unmarshal([]byte(libs), &m.LibraryIDs)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) CreateOidcGroupMapping(ctx context.Context, m OidcGroupMapping) (OidcGroupMapping, error) {
	perms, _ := json.Marshal(m.Permissions)
	libs, _ := json.Marshal(m.LibraryIDs)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO oidc_group_mapping (group_name, is_admin, permissions_json, library_ids_json, description) VALUES (?,?,?,?,?)`,
		m.OidcGroup, m.IsAdmin, string(perms), string(libs), m.Description)
	if err != nil {
		return m, err
	}
	m.ID, _ = res.LastInsertId()
	return m, nil
}

func (s *Store) UpdateOidcGroupMapping(ctx context.Context, m OidcGroupMapping) error {
	perms, _ := json.Marshal(m.Permissions)
	libs, _ := json.Marshal(m.LibraryIDs)
	res, err := s.DB.ExecContext(ctx, `UPDATE oidc_group_mapping SET group_name=?, is_admin=?, permissions_json=?, library_ids_json=?, description=? WHERE id=?`,
		m.OidcGroup, m.IsAdmin, string(perms), string(libs), m.Description, m.ID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteOidcGroupMapping(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM oidc_group_mapping WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- OPDS users v2 ---

type OpdsUserV2 struct {
	ID           int64  `json:"id"`
	UserID       int64  `json:"userId,omitempty"`
	Username     string `json:"username"`
	PasswordHash string `json:"passwordHash,omitempty"`
	SortOrder    string `json:"sortOrder"`
	CreatedAt    string `json:"createdAt,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

func (s *Store) ListOpdsUsersV2(ctx context.Context, userID int64) ([]OpdsUserV2, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, username, sort_order, created_at, updated_at FROM opds_user_v2 WHERE user_id=? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpdsUserV2{}
	for rows.Next() {
		var u OpdsUserV2
		if err := rows.Scan(&u.ID, &u.UserID, &u.Username, &u.SortOrder, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CreateOpdsUserV2(ctx context.Context, userID int64, username, passwordHash, sortOrder string) (OpdsUserV2, error) {
	if sortOrder == "" {
		sortOrder = "RECENT"
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO opds_user_v2 (user_id, username, password_hash, sort_order) VALUES (?,?,?,?)`, userID, username, passwordHash, sortOrder)
	if err != nil {
		return OpdsUserV2{}, err
	}
	id, _ := res.LastInsertId()
	return OpdsUserV2{ID: id, UserID: userID, Username: username, SortOrder: sortOrder}, nil
}

func (s *Store) GetOpdsUserV2(ctx context.Context, id, userID int64) (*OpdsUserV2, error) {
	var u OpdsUserV2
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, username, sort_order, created_at, updated_at FROM opds_user_v2 WHERE id=? AND user_id=?`, id, userID).
		Scan(&u.ID, &u.UserID, &u.Username, &u.SortOrder, &u.CreatedAt, &u.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) UpdateOpdsUserV2Sort(ctx context.Context, id, userID int64, sortOrder string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE opds_user_v2 SET sort_order=?, updated_at=datetime('now') WHERE id=? AND user_id=?`, sortOrder, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteOpdsUserV2(ctx context.Context, id, userID int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM opds_user_v2 WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Book reviews ---

type BookReview struct {
	ID               int64    `json:"id"`
	BookID           int64    `json:"bookId,omitempty"`
	MetadataProvider string   `json:"metadataProvider,omitempty"`
	ReviewerName     string   `json:"reviewerName,omitempty"`
	Title            string   `json:"title,omitempty"`
	Rating           *float64 `json:"rating,omitempty"`
	Date             string   `json:"date,omitempty"`
	Body             string   `json:"body,omitempty"`
	Country          string   `json:"country,omitempty"`
	Spoiler          bool     `json:"spoiler"`
	FollowersCount   *int     `json:"followersCount,omitempty"`
	TextReviewsCount *int     `json:"textReviewsCount,omitempty"`
}

func (s *Store) ListBookReviews(ctx context.Context, bookID int64) ([]BookReview, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, book_id, COALESCE(metadata_provider,''), COALESCE(reviewer_name,''), COALESCE(title,''), rating, COALESCE(review_date,''), COALESCE(body,''), COALESCE(country,''), spoiler, followers_count, text_reviews_count FROM book_review WHERE book_id=? ORDER BY id`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BookReview{}
	for rows.Next() {
		var r BookReview
		var rating sql.NullFloat64
		var followers, textReviews sql.NullInt64
		if err := rows.Scan(&r.ID, &r.BookID, &r.MetadataProvider, &r.ReviewerName, &r.Title, &rating, &r.Date, &r.Body, &r.Country, &r.Spoiler, &followers, &textReviews); err != nil {
			return nil, err
		}
		if rating.Valid {
			r.Rating = &rating.Float64
		}
		if followers.Valid {
			v := int(followers.Int64)
			r.FollowersCount = &v
		}
		if textReviews.Valid {
			v := int(textReviews.Int64)
			r.TextReviewsCount = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetBookReview(ctx context.Context, id int64) (*BookReview, error) {
	var r BookReview
	var rating sql.NullFloat64
	err := s.DB.QueryRowContext(ctx, `SELECT id, book_id, COALESCE(metadata_provider,''), COALESCE(reviewer_name,''), COALESCE(title,''), rating, COALESCE(review_date,''), COALESCE(body,''), COALESCE(country,''), spoiler FROM book_review WHERE id=?`, id).
		Scan(&r.ID, &r.BookID, &r.MetadataProvider, &r.ReviewerName, &r.Title, &rating, &r.Date, &r.Body, &r.Country, &r.Spoiler)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if rating.Valid {
		r.Rating = &rating.Float64
	}
	return &r, nil
}

func (s *Store) DeleteBookReview(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM book_review WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteBookReviewsForBook(ctx context.Context, bookID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM book_review WHERE book_id=?`, bookID)
	return err
}

// --- Legacy book notes (v1) ---

type BookNote struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"userId,omitempty"`
	BookID    int64  `json:"bookId"`
	Title     string `json:"title,omitempty"`
	Content   string `json:"content"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func (s *Store) ListBookNotes(ctx context.Context, userID, bookID int64) ([]BookNote, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, book_id, COALESCE(title,''), COALESCE(content,''), created_at, updated_at FROM book_note WHERE user_id=? AND book_id=? ORDER BY id`, userID, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BookNote{}
	for rows.Next() {
		var n BookNote
		if err := rows.Scan(&n.ID, &n.UserID, &n.BookID, &n.Title, &n.Content, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) UpsertBookNote(ctx context.Context, userID, bookID, id int64, title, content string) (BookNote, error) {
	if id > 0 {
		res, err := s.DB.ExecContext(ctx, `UPDATE book_note SET title=?, content=?, updated_at=datetime('now') WHERE id=? AND user_id=?`, title, content, id, userID)
		if err != nil {
			return BookNote{}, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return BookNote{ID: id, UserID: userID, BookID: bookID, Title: title, Content: content}, nil
		}
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO book_note (user_id, book_id, title, content) VALUES (?,?,?,?)`, userID, bookID, title, content)
	if err != nil {
		return BookNote{}, err
	}
	nid, _ := res.LastInsertId()
	return BookNote{ID: nid, UserID: userID, BookID: bookID, Title: title, Content: content}, nil
}

func (s *Store) DeleteBookNote(ctx context.Context, userID, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM book_note WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- PDF annotations ---

func (s *Store) GetPdfAnnotations(ctx context.Context, userID, bookID int64) (string, bool, error) {
	var data string
	err := s.DB.QueryRowContext(ctx, `SELECT payload FROM pdf_annotations WHERE user_id=? AND book_id=?`, userID, bookID).Scan(&data)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return data, true, nil
}

func (s *Store) SavePdfAnnotations(ctx context.Context, userID, bookID int64, data string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO pdf_annotations (user_id, book_id, page, payload) VALUES (?,?,0,?)
		ON CONFLICT(user_id, book_id) DO UPDATE SET payload=excluded.payload, created_at=datetime('now')`, userID, bookID, data)
	// fallback if no unique index: delete+insert
	if err != nil {
		if _, e2 := s.DB.ExecContext(ctx, `DELETE FROM pdf_annotations WHERE user_id=? AND book_id=?`, userID, bookID); e2 != nil {
			return e2
		}
		_, err = s.DB.ExecContext(ctx, `INSERT INTO pdf_annotations (user_id, book_id, page, payload) VALUES (?,?,0,?)`, userID, bookID, data)
	}
	return err
}

func (s *Store) DeletePdfAnnotations(ctx context.Context, userID, bookID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM pdf_annotations WHERE user_id=? AND book_id=?`, userID, bookID)
	return err
}

// --- Metadata tasks (uses existing tasks + metadata_fetch_* tables) ---

type MetadataTaskDetail struct {
	ID           string                 `json:"id"`
	Status       string                 `json:"status"`
	Completed    int                    `json:"completed"`
	TotalBooks   int                    `json:"totalBooks"`
	StartedAt    string                 `json:"startedAt,omitempty"`
	CompletedAt  *string                `json:"completedAt"`
	InitiatedBy  string                 `json:"initiatedBy"`
	ErrorMessage *string                `json:"errorMessage"`
	Proposals    []MetadataTaskProposal `json:"proposals"`
}

type MetadataTaskProposal struct {
	ProposalID     int64   `json:"proposalId"`
	TaskID         string  `json:"taskId"`
	BookID         int64   `json:"bookId"`
	FetchedAt      string  `json:"fetchedAt"`
	ReviewedAt     *string `json:"reviewedAt"`
	ReviewerUserID *string `json:"reviewerUserId"`
	Status         string  `json:"status"`
	MetadataJSON   any     `json:"metadataJson,omitempty"`
}

func (s *Store) GetMetadataTask(ctx context.Context, taskID string) (*MetadataTaskDetail, error) {
	var t MetadataTaskDetail
	var created string
	var updated sql.NullString
	var uid sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, status, created_at, updated_at FROM metadata_fetch_jobs WHERE id=?`, taskID).
		Scan(&t.ID, &uid, &t.Status, &created, &updated)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.StartedAt = created
	if uid.Valid {
		t.InitiatedBy = itoa64(uid.Int64)
	}
	if updated.Valid && updated.String != "" && (t.Status == "COMPLETED" || t.Status == "FAILED" || t.Status == "CANCELLED") {
		u := updated.String
		t.CompletedAt = &u
	}
	t.Proposals = []MetadataTaskProposal{}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, book_id, COALESCE(provider,''), status, COALESCE(metadata_json,'') FROM metadata_fetch_proposals WHERE job_id=? ORDER BY id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p MetadataTaskProposal
		var provider, meta string
		if err := rows.Scan(&p.ProposalID, &p.BookID, &provider, &p.Status, &meta); err != nil {
			return nil, err
		}
		p.TaskID = taskID
		p.FetchedAt = created
		if meta != "" {
			_ = json.Unmarshal([]byte(meta), &p.MetadataJSON)
		}
		if p.Status == "FETCHED" || p.Status == "ACCEPTED" || p.Status == "REJECTED" {
			t.Completed++
		}
		t.Proposals = append(t.Proposals, p)
	}
	t.TotalBooks = len(t.Proposals)
	return &t, rows.Err()
}

func (s *Store) ListActiveMetadataTasks(ctx context.Context) ([]MetadataTaskDetail, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, status, created_at, updated_at FROM metadata_fetch_jobs WHERE status IN ('RUNNING','PENDING','IN_PROGRESS') ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MetadataTaskDetail{}
	for rows.Next() {
		var t MetadataTaskDetail
		var uid sql.NullInt64
		var updated sql.NullString
		if err := rows.Scan(&t.ID, &uid, &t.Status, &t.StartedAt, &updated); err == nil {
			if uid.Valid {
				t.InitiatedBy = itoa64(uid.Int64)
			}
			t.Proposals = []MetadataTaskProposal{}
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func (s *Store) DeleteMetadataTask(ctx context.Context, taskID string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM metadata_fetch_jobs WHERE id=?`, taskID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetMetadataProposalStatus(ctx context.Context, taskID string, proposalID int64, status string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE metadata_fetch_proposals SET status=? WHERE id=? AND job_id=?`, status, proposalID, taskID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Authors ---

func (s *Store) DeleteAuthor(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM book_metadata_author_mapping WHERE author_id=?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM author WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// OpdsUserSortOrder returns the sort_order preference of an OPDS v2 user.
func (s *Store) OpdsUserSortOrder(ctx context.Context, username string) (string, bool) {
	var so sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT sort_order FROM opds_user_v2 WHERE username=?`, username).Scan(&so)
	if err != nil || !so.Valid || so.String == "" {
		return "", false
	}
	return so.String, true
}

// OpdsUserIDByCredentials validates HTTP Basic credentials against OPDS users.
func (s *Store) OpdsUserIDByCredentials(ctx context.Context, username, password string) (int64, bool) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, password_hash FROM opds_user_v2 WHERE username=?`, username)
	if err != nil {
		return 0, false
	}
	defer rows.Close()
	for rows.Next() {
		var id, userID int64
		var hash string
		if err := rows.Scan(&id, &userID, &hash); err != nil {
			continue
		}
		if auth.CheckPassword(hash, password) {
			return userID, true
		}
	}
	return 0, false
}

func (s *Store) CreateAuthor(ctx context.Context, name, description, asin string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO author (name, COALESCE(description,''), COALESCE(asin,'')) VALUES (?,?,?)`, name, description, asin)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
