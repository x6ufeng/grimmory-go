package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

type BookNoteV2 struct {
	ID           int64  `json:"id"`
	UserID       int64  `json:"userId,omitempty"`
	BookID       int64  `json:"bookId"`
	CFI          string `json:"cfi"`
	SelectedText string `json:"selectedText,omitempty"`
	NoteContent  string `json:"noteContent"`
	Color        string `json:"color,omitempty"`
	ChapterTitle string `json:"chapterTitle,omitempty"`
	CreatedAt    string `json:"createdAt,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

func (s *Store) ListBookNotesV2(ctx context.Context, userID, bookID int64) ([]BookNoteV2, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, book_id, COALESCE(cfi,''), COALESCE(selected_text,''), COALESCE(note_content, COALESCE(body,'')), COALESCE(color,''), COALESCE(chapter_title,''), created_at, updated_at
		FROM book_notes_v2 WHERE user_id=? AND book_id=? ORDER BY id`, userID, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BookNoteV2
	for rows.Next() {
		var n BookNoteV2
		if err := rows.Scan(&n.ID, &n.UserID, &n.BookID, &n.CFI, &n.SelectedText, &n.NoteContent, &n.Color, &n.ChapterTitle, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	if out == nil {
		out = []BookNoteV2{}
	}
	return out, rows.Err()
}

func (s *Store) CreateBookNoteV2(ctx context.Context, userID, bookID int64, cfi, selected, content, color, chapter string) (BookNoteV2, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO book_notes_v2 (user_id, book_id, cfi, selected_text, note_content, color, chapter_title, body, title)
		VALUES (?,?,?,?,?,?,?,?,?)`, userID, bookID, cfi, selected, content, color, chapter, content, chapter)
	if err != nil {
		return BookNoteV2{}, err
	}
	id, _ := res.LastInsertId()
	return BookNoteV2{ID: id, UserID: userID, BookID: bookID, CFI: cfi, SelectedText: selected, NoteContent: content, Color: color, ChapterTitle: chapter}, nil
}

func (s *Store) UpdateBookNoteV2(ctx context.Context, userID, id int64, content, color, chapter *string) (BookNoteV2, error) {
	n, err := s.getBookNoteV2(ctx, userID, id)
	if err != nil {
		return BookNoteV2{}, err
	}
	if content != nil {
		n.NoteContent = *content
	}
	if color != nil {
		n.Color = *color
	}
	if chapter != nil {
		n.ChapterTitle = *chapter
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE book_notes_v2 SET note_content=?, color=?, chapter_title=?, body=?, updated_at=datetime('now') WHERE id=? AND user_id=?`,
		n.NoteContent, n.Color, n.ChapterTitle, n.NoteContent, id, userID)
	if err != nil {
		return BookNoteV2{}, err
	}
	return n, nil
}

func (s *Store) getBookNoteV2(ctx context.Context, userID, id int64) (BookNoteV2, error) {
	var n BookNoteV2
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, book_id, COALESCE(cfi,''), COALESCE(selected_text,''), COALESCE(note_content, COALESCE(body,'')), COALESCE(color,''), COALESCE(chapter_title,''), created_at, updated_at
		FROM book_notes_v2 WHERE id=? AND user_id=?`, id, userID).
		Scan(&n.ID, &n.UserID, &n.BookID, &n.CFI, &n.SelectedText, &n.NoteContent, &n.Color, &n.ChapterTitle, &n.CreatedAt, &n.UpdatedAt)
	if err == sql.ErrNoRows {
		return n, ErrNotFound
	}
	return n, err
}

func (s *Store) DeleteBookNoteV2(ctx context.Context, userID, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM book_notes_v2 WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

type ReadingSessionInput struct {
	BookType      string
	Duration      *int
	StartProgress *float64
	EndProgress   *float64
	ProgressDelta *float64
	StartLocation string
	EndLocation   string
}

func (s *Store) CreateReadingSession(ctx context.Context, userID, bookID int64, in ReadingSessionInput) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO reading_sessions
		(user_id, book_id, book_type, duration_seconds, ended_at, start_progress, end_progress, progress_delta, start_location, end_location)
		VALUES (?,?,?,?, CASE WHEN ? IS NULL THEN NULL ELSE datetime('now') END, ?,?,?,?,?)`,
		userID, bookID, in.BookType, in.Duration, in.Duration, in.StartProgress, in.EndProgress, in.ProgressDelta, strPtr(in.StartLocation), strPtr(in.EndLocation))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func strPtr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type ReadingSession struct {
	ID              int64    `json:"id"`
	UserID          int64    `json:"userId,omitempty"`
	BookID          int64    `json:"bookId"`
	BookTitle       string   `json:"bookTitle,omitempty"`
	BookType        string   `json:"bookType,omitempty"`
	StartTime       string   `json:"startTime,omitempty"`
	EndTime         string   `json:"endTime,omitempty"`
	DurationSeconds *int     `json:"durationSeconds,omitempty"`
	StartProgress   *float64 `json:"startProgress,omitempty"`
	EndProgress     *float64 `json:"endProgress,omitempty"`
	ProgressDelta   *float64 `json:"progressDelta,omitempty"`
	StartLocation   string   `json:"startLocation,omitempty"`
	EndLocation     string   `json:"endLocation,omitempty"`
	CreatedAt       string   `json:"createdAt,omitempty"`
}

func (s *Store) ListReadingSessions(ctx context.Context, userID, bookID int64, page, size int) ([]ReadingSession, int, error) {
	if size <= 0 {
		size = 20
	}
	if page < 0 {
		page = 0
	}
	var total int
	q := `SELECT COUNT(*) FROM reading_sessions WHERE user_id=?`
	args := []any{userID}
	if bookID > 0 {
		q += ` AND book_id=?`
		args = append(args, bookID)
	}
	if err := s.DB.QueryRowContext(ctx, q, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q2 := `SELECT rs.id, rs.user_id, rs.book_id, COALESCE(bm.title, ''), COALESCE(rs.book_type,''),
		rs.started_at, COALESCE(rs.ended_at,''), rs.duration_seconds,
		rs.start_progress, rs.end_progress, rs.progress_delta,
		COALESCE(rs.start_location,''), COALESCE(rs.end_location,''), rs.started_at
		FROM reading_sessions rs
		LEFT JOIN book_metadata bm ON bm.book_id=rs.book_id
		WHERE rs.user_id=?`
	args2 := []any{userID}
	if bookID > 0 {
		q2 += ` AND rs.book_id=?`
		args2 = append(args2, bookID)
	}
	q2 += ` ORDER BY rs.started_at DESC LIMIT ? OFFSET ?`
	args2 = append(args2, size, page*size)
	rows, err := s.DB.QueryContext(ctx, q2, args2...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []ReadingSession
	for rows.Next() {
		var rs ReadingSession
		var dur sql.NullInt64
		var sp, ep, pd sql.NullFloat64
		if err := rows.Scan(&rs.ID, &rs.UserID, &rs.BookID, &rs.BookTitle, &rs.BookType,
			&rs.StartTime, &rs.EndTime, &dur,
			&sp, &ep, &pd, &rs.StartLocation, &rs.EndLocation, &rs.CreatedAt); err != nil {
			return nil, 0, err
		}
		if dur.Valid {
			d := int(dur.Int64)
			rs.DurationSeconds = &d
		}
		if sp.Valid {
			v := sp.Float64
			rs.StartProgress = &v
		}
		if ep.Valid {
			v := ep.Float64
			rs.EndProgress = &v
		}
		if pd.Valid {
			v := pd.Float64
			rs.ProgressDelta = &v
		}
		out = append(out, rs)
	}
	if out == nil {
		out = []ReadingSession{}
	}
	return out, total, rows.Err()
}

type Bookmark struct {
	ID         int64  `json:"id"`
	UserID     int64  `json:"userId,omitempty"`
	BookID     int64  `json:"bookId"`
	Title      string `json:"title,omitempty"`
	CFI        string `json:"cfi,omitempty"`
	PageNumber *int   `json:"pageNumber,omitempty"`
	Color      string `json:"color,omitempty"`
	Notes      string `json:"notes,omitempty"`
	Priority   *int   `json:"priority,omitempty"`
	CreatedAt  string `json:"createdAt,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
}

func (s *Store) ListBookmarks(ctx context.Context, userID, bookID int64) ([]Bookmark, error) {
	q := `SELECT id, user_id, book_id, COALESCE(title,''), COALESCE(cfi,''), page, COALESCE(color,''), COALESCE(notes,''), priority, created_at, COALESCE(updated_at,'')
		FROM book_marks WHERE user_id=?`
	args := []any{userID}
	if bookID > 0 {
		q += ` AND book_id=?`
		args = append(args, bookID)
	}
	q += ` ORDER BY id`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bookmark
	for rows.Next() {
		var b Bookmark
		var page, prio sql.NullInt64
		if err := rows.Scan(&b.ID, &b.UserID, &b.BookID, &b.Title, &b.CFI, &page, &b.Color, &b.Notes, &prio, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		if page.Valid {
			p := int(page.Int64)
			b.PageNumber = &p
		}
		if prio.Valid {
			pr := int(prio.Int64)
			b.Priority = &pr
		}
		out = append(out, b)
	}
	if out == nil {
		out = []Bookmark{}
	}
	return out, rows.Err()
}

func (s *Store) GetBookmark(ctx context.Context, userID, id int64) (*Bookmark, error) {
	var b Bookmark
	var page, prio sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, book_id, COALESCE(title,''), COALESCE(cfi,''), page, COALESCE(color,''), COALESCE(notes,''), priority, created_at, COALESCE(updated_at,'')
		FROM book_marks WHERE id=? AND user_id=?`, id, userID).
		Scan(&b.ID, &b.UserID, &b.BookID, &b.Title, &b.CFI, &page, &b.Color, &b.Notes, &prio, &b.CreatedAt, &b.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if page.Valid {
		p := int(page.Int64)
		b.PageNumber = &p
	}
	if prio.Valid {
		pr := int(prio.Int64)
		b.Priority = &pr
	}
	return &b, nil
}

func (s *Store) CreateBookmark(ctx context.Context, userID, bookID int64, title, cfi string, page *int, color, notes string, priority *int) (*Bookmark, error) {
	prio := 3
	if priority != nil {
		prio = *priority
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO book_marks (user_id, book_id, title, cfi, page, color, notes, priority, updated_at) VALUES (?,?,?,?,?,?,?,?,datetime('now'))`,
		userID, bookID, title, cfi, page, emptyNilStr(color), emptyNilStr(notes), prio)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetBookmark(ctx, userID, id)
}

func emptyNilStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) UpdateBookmarkFields(ctx context.Context, userID, id int64, title, cfi, color, notes *string, pageNumber, priority *int) (*Bookmark, error) {
	cur, err := s.GetBookmark(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if title != nil {
		cur.Title = *title
	}
	if cfi != nil {
		cur.CFI = *cfi
	}
	if color != nil {
		cur.Color = *color
	}
	if notes != nil {
		cur.Notes = *notes
	}
	if pageNumber != nil {
		cur.PageNumber = pageNumber
	}
	if priority != nil {
		cur.Priority = priority
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE book_marks SET title=?, cfi=?, page=?, color=?, notes=?, priority=?, updated_at=datetime('now') WHERE id=? AND user_id=?`,
		cur.Title, cur.CFI, cur.PageNumber, emptyNilStr(cur.Color), emptyNilStr(cur.Notes), cur.Priority, id, userID)
	if err != nil {
		return nil, err
	}
	return s.GetBookmark(ctx, userID, id)
}

func (s *Store) UpdateBookmark(ctx context.Context, userID, id int64, notes, color *string) error {
	_, err := s.UpdateBookmarkFields(ctx, userID, id, nil, nil, color, notes, nil, nil)
	return err
}

func (s *Store) DeleteBookmark(ctx context.Context, userID, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM book_marks WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetAuthor(ctx context.Context, id int64) (model.Author, error) {
	var a model.Author
	err := s.DB.QueryRowContext(ctx, `SELECT a.id, a.name, COALESCE(a.sort_name,''), COALESCE(a.description,''), COALESCE(a.asin,''),
		COALESCE(a.photo_locked,0),
		(SELECT COUNT(*) FROM book_metadata_author_mapping m WHERE m.author_id=a.id)
		FROM author a WHERE a.id=?`, id).Scan(&a.ID, &a.Name, &a.SortName, &a.Description, &a.Asin, &a.PhotoLocked, &a.BookCount)
	if err == sql.ErrNoRows {
		return a, ErrNotFound
	}
	return a, err
}

// UpdateAuthorFields updates author description/asin/name when provided.
func (s *Store) UpdateAuthorFields(ctx context.Context, id int64, name, description, asin *string) (model.Author, error) {
	cur, err := s.GetAuthor(ctx, id)
	if err != nil {
		return cur, err
	}
	if name != nil && strings.TrimSpace(*name) != "" {
		cur.Name = strings.TrimSpace(*name)
	}
	if description != nil {
		cur.Description = *description
	}
	if asin != nil {
		cur.Asin = strings.TrimSpace(*asin)
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE author SET name=?, description=?, asin=? WHERE id=?`,
		cur.Name, nullIfBlank(cur.Description), nullIfBlank(cur.Asin), id)
	if err != nil {
		return cur, err
	}
	return s.GetAuthor(ctx, id)
}

func (s *Store) ClearAuthorMatch(ctx context.Context, ids []int64) error {
	for _, id := range ids {
		_, err := s.DB.ExecContext(ctx, `UPDATE author SET description=NULL, asin=NULL WHERE id=?`, id)
		if err != nil {
			return err
		}
	}
	return nil
}

// UpdateFileLocation updates path/name/extension/subpath after a move or CBZ conversion.
func (s *Store) UpdateFileLocation(ctx context.Context, fileID int64, filePath, fileName, fileSubPath, extension string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE book_file SET file_path=?, file_name=?, file_sub_path=?, extension=? WHERE id=?`,
		filePath, fileName, fileSubPath, extension, fileID)
	return err
}

// UserCanAccessLibrary reports whether user may see events for libraryID.
func (s *Store) UserCanAccessLibrary(ctx context.Context, userID int64, libraryID int64, admin bool) bool {
	if admin || libraryID == 0 {
		return true
	}
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_library_mapping WHERE user_id=? AND library_id=?`, userID, libraryID).Scan(&n)
	return err == nil && n > 0
}

// ListUsersWithPermissions returns users matching any of the named permission flags.
// Supported keys: admin, manageLibrary, accessBookdrop.
func (s *Store) ListUsersWithPermissions(ctx context.Context, keys ...string) ([]*UserRow, error) {
	all, err := s.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return all, nil
	}
	want := map[string]bool{}
	for _, k := range keys {
		want[strings.ToLower(k)] = true
	}
	var out []*UserRow
	for _, u := range all {
		ok := false
		if want["admin"] && u.Permissions.Admin {
			ok = true
		}
		if want["managelibrary"] && u.Permissions.CanManageLibrary {
			ok = true
		}
		if want["accessbookdrop"] && u.Permissions.CanAccessBookdrop {
			ok = true
		}
		if ok {
			out = append(out, u)
		}
	}
	return out, nil
}
