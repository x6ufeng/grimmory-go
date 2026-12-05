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
	ID              int64  `json:"id"`
	UserID          int64  `json:"userId,omitempty"`
	BookID          int64  `json:"bookId"`
	BookType        string `json:"bookType,omitempty"`
	StartedAt       string `json:"startedAt,omitempty"`
	EndedAt         string `json:"endedAt,omitempty"`
	DurationSeconds *int   `json:"durationSeconds,omitempty"`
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
	q2 := `SELECT id, user_id, book_id, COALESCE(book_type,''), started_at, COALESCE(ended_at,''), duration_seconds FROM reading_sessions WHERE user_id=?`
	args2 := []any{userID}
	if bookID > 0 {
		q2 += ` AND book_id=?`
		args2 = append(args2, bookID)
	}
	q2 += ` ORDER BY started_at DESC LIMIT ? OFFSET ?`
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
		if err := rows.Scan(&rs.ID, &rs.UserID, &rs.BookID, &rs.BookType, &rs.StartedAt, &rs.EndedAt, &dur); err != nil {
			return nil, 0, err
		}
		if dur.Valid {
			d := int(dur.Int64)
			rs.DurationSeconds = &d
		}
		out = append(out, rs)
	}
	if out == nil {
		out = []ReadingSession{}
	}
	return out, total, rows.Err()
}

type Bookmark struct {
	ID        int64  `json:"id"`
	BookID    int64  `json:"bookId"`
	Title     string `json:"title,omitempty"`
	CFI       string `json:"cfi,omitempty"`
	Page      *int   `json:"page,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

func (s *Store) ListBookmarks(ctx context.Context, userID, bookID int64) ([]Bookmark, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, book_id, COALESCE(title,''), COALESCE(cfi,''), page, created_at FROM book_marks WHERE user_id=? AND book_id=? ORDER BY id`, userID, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bookmark
	for rows.Next() {
		var b Bookmark
		var page sql.NullInt64
		if err := rows.Scan(&b.ID, &b.BookID, &b.Title, &b.CFI, &page, &b.CreatedAt); err != nil {
			return nil, err
		}
		if page.Valid {
			p := int(page.Int64)
			b.Page = &p
		}
		out = append(out, b)
	}
	if out == nil {
		out = []Bookmark{}
	}
	return out, rows.Err()
}

func (s *Store) CreateBookmark(ctx context.Context, userID, bookID int64, title, cfi string, page *int) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO book_marks (user_id, book_id, title, cfi, page) VALUES (?,?,?,?,?)`, userID, bookID, title, cfi, page)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdateBookmark(ctx context.Context, userID, id int64, notes, color *string) error {
	var n, c sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(notes,''), COALESCE(color,'') FROM book_marks WHERE id=? AND user_id=?`, id, userID).Scan(&n, &c); err != nil {
		return ErrNotFound
	}
	if notes != nil {
		n = sql.NullString{String: *notes, Valid: true}
	}
	if color != nil {
		c = sql.NullString{String: *color, Valid: true}
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE book_marks SET notes=?, color=? WHERE id=? AND user_id=?`, n, c, id, userID)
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
