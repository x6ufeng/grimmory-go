package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

func (s *Store) ListShelves(ctx context.Context, userID int64) ([]model.Shelf, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, icon, icon_type, user_id, is_public FROM shelf WHERE user_id=? OR is_public=1 ORDER BY name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Shelf
	for rows.Next() {
		var sh model.Shelf
		var icon, iconType sql.NullString
		var pub bool
		if err := rows.Scan(&sh.ID, &sh.Name, &icon, &iconType, &sh.UserID, &pub); err != nil {
			return nil, err
		}
		sh.Icon, sh.IconType = icon.String, iconType.String
		sh.PublicShelf = pub
		out = append(out, sh)
	}
	if out == nil {
		out = []model.Shelf{}
	}
	return out, rows.Err()
}

func (s *Store) GetShelf(ctx context.Context, id, userID int64) (*model.Shelf, error) {
	var sh model.Shelf
	var icon, iconType sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, name, icon, icon_type, user_id FROM shelf WHERE id=? AND user_id=?`, id, userID).
		Scan(&sh.ID, &sh.Name, &icon, &iconType, &sh.UserID)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sh.Icon, sh.IconType = icon.String, iconType.String
	return &sh, nil
}

func (s *Store) CreateShelf(ctx context.Context, userID int64, name, icon, iconType string) (*model.Shelf, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO shelf (user_id, name, icon, icon_type) VALUES (?, ?, ?, ?)`, userID, name, emptyNil(icon), emptyNil(iconType))
	if err != nil {
		if isDup(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetShelf(ctx, id, userID)
}

func (s *Store) UpdateShelf(ctx context.Context, id, userID int64, name, icon, iconType string) (*model.Shelf, error) {
	_, err := s.DB.ExecContext(ctx, `UPDATE shelf SET name=?, icon=?, icon_type=? WHERE id=? AND user_id=?`, name, emptyNil(icon), emptyNil(iconType), id, userID)
	if err != nil {
		return nil, err
	}
	return s.GetShelf(ctx, id, userID)
}

func (s *Store) DeleteShelf(ctx context.Context, id, userID int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM shelf WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AssignShelves(ctx context.Context, bookIDs, shelfIDs []int64, replace bool) error {
	return s.AssignShelvesForUser(ctx, 0, bookIDs, shelfIDs, replace)
}

func (s *Store) AssignShelvesForUser(ctx context.Context, userID int64, bookIDs, shelfIDs []int64, replace bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if replace && len(bookIDs) > 0 {
		in, args := inClause(bookIDs)
		if userID > 0 {
			qArgs := append(args, userID)
			if _, err := tx.ExecContext(ctx, `DELETE FROM book_shelf_mapping WHERE book_id IN (`+in+`) AND shelf_id IN (SELECT id FROM shelf WHERE user_id=?)`, qArgs...); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `DELETE FROM book_shelf_mapping WHERE book_id IN (`+in+`)`, args...); err != nil {
				return err
			}
		}
	}
	for _, bid := range bookIDs {
		for _, sid := range shelfIDs {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO book_shelf_mapping (book_id, shelf_id) VALUES (?, ?)`, bid, sid); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) UnassignShelves(ctx context.Context, bookIDs, shelfIDs []int64) error {
	if len(bookIDs) == 0 || len(shelfIDs) == 0 {
		return nil
	}
	inB, aB := inClause(bookIDs)
	inS, aS := inClause(shelfIDs)
	_, err := s.DB.ExecContext(ctx, `DELETE FROM book_shelf_mapping WHERE book_id IN (`+inB+`) AND shelf_id IN (`+inS+`)`, append(aB, aS...)...)
	return err
}

func (s *Store) GetBooksByIDs(ctx context.Context, userID int64, ids []int64) ([]model.Book, error) {
	if len(ids) == 0 {
		return []model.Book{}, nil
	}
	in, args := inClause(ids)
	books, err := s.loadBooks(ctx, userID, "b.deleted=0 AND b.id IN ("+in+")", args, "b.id ASC", 0, 0)
	if err != nil {
		return nil, err
	}
	if books == nil {
		books = []model.Book{}
	}
	return books, nil
}

func (s *Store) ShelfBookCount(ctx context.Context, shelfID int64) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM book_shelf_mapping WHERE shelf_id=?`, shelfID).Scan(&n)
	return n, err
}

func (s *Store) ShelfBookIDs(ctx context.Context, shelfID int64) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT bsm.book_id FROM book_shelf_mapping bsm
		JOIN book b ON b.id=bsm.book_id AND b.deleted=0 WHERE bsm.shelf_id=? ORDER BY bsm.book_id`, shelfID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// ListKoboStates returns all stored Kobo reading states for a user.
func (s *Store) ListKoboStates(ctx context.Context, userID int64) (map[int64]map[string]any, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT book_id, state_json FROM kobo_reading_state WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[string]any{}
	for rows.Next() {
		var id int64
		var raw sql.NullString
		if err := rows.Scan(&id, &raw); err != nil {
			continue
		}
		if !raw.Valid {
			continue
		}
		var st map[string]any
		if json.Unmarshal([]byte(raw.String), &st) == nil {
			out[id] = st
		}
	}
	return out, rows.Err()
}

func (s *Store) ListMagicShelves(ctx context.Context, userID int64) ([]model.MagicShelf, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, icon, icon_type, filter_json, is_public FROM magic_shelf WHERE user_id=? OR is_public=1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.MagicShelf
	for rows.Next() {
		var m model.MagicShelf
		var icon, iconType, raw sql.NullString
		var pub bool
		if err := rows.Scan(&m.ID, &m.Name, &icon, &iconType, &raw, &pub); err != nil {
			return nil, err
		}
		m.Icon, m.IconType = icon.String, iconType.String
		m.Public = pub
		if raw.Valid {
			m.FilterJson = model.FilterJSON(raw.String)
		}
		out = append(out, m)
	}
	if out == nil {
		out = []model.MagicShelf{}
	}
	return out, nil
}

func (s *Store) GetMagicShelf(ctx context.Context, id, userID int64) (*model.MagicShelf, error) {
	var m model.MagicShelf
	var icon, iconType, raw sql.NullString
	var pub bool
	err := s.DB.QueryRowContext(ctx, `SELECT id, name, icon, icon_type, filter_json, is_public FROM magic_shelf WHERE id=? AND (user_id=? OR is_public=1)`, id, userID).
		Scan(&m.ID, &m.Name, &icon, &iconType, &raw, &pub)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.Icon, m.IconType = icon.String, iconType.String
	m.Public = pub
	if raw.Valid {
		m.FilterJson = model.FilterJSON(raw.String)
	}
	return &m, nil
}

func (s *Store) SaveMagicShelf(ctx context.Context, userID int64, id *int64, name, icon, iconType string, filter any, public *bool) (*model.MagicShelf, error) {
	raw := filterToRaw(filter)
	if id == nil {
		pub := false
		if public != nil {
			pub = *public
		}
		res, err := s.DB.ExecContext(ctx, `INSERT INTO magic_shelf (user_id, name, icon, icon_type, filter_json, is_public) VALUES (?, ?, ?, ?, ?, ?)`,
			userID, name, emptyNil(icon), emptyNil(iconType), raw, pub)
		if err != nil {
			return nil, err
		}
		newID, _ := res.LastInsertId()
		return s.GetMagicShelf(ctx, newID, userID)
	}
	setPub := ""
	args := []any{name, emptyNil(icon), emptyNil(iconType), raw}
	if public != nil {
		setPub = ", is_public=?"
		args = append(args, *public)
	}
	args = append(args, *id, userID)
	_, err := s.DB.ExecContext(ctx, `UPDATE magic_shelf SET name=?, icon=?, icon_type=?, filter_json=?`+setPub+` WHERE id=? AND user_id=?`, args...)
	if err != nil {
		return nil, err
	}
	return s.GetMagicShelf(ctx, *id, userID)
}

func (s *Store) DeleteMagicShelf(ctx context.Context, id, userID int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM magic_shelf WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpsertProgress(ctx context.Context, userID int64, req model.ReadProgressRequest) error {
	var pdf, epub, cbx, audio any
	if req.PdfProgress != nil {
		pdf, _ = json.Marshal(req.PdfProgress)
	}
	if req.EpubProgress != nil {
		epub, _ = json.Marshal(req.EpubProgress)
	}
	if req.CbxProgress != nil {
		cbx, _ = json.Marshal(req.CbxProgress)
	}
	if req.AudiobookProgress != nil {
		audio, _ = json.Marshal(req.AudiobookProgress)
	}
	if req.FileProgress != nil {
		// Prefer fileProgress, copy into the matching column if a type is hinted.
		raw, _ := json.Marshal(req.FileProgress)
		if typ, _ := req.FileProgress["bookType"].(string); typ != "" {
			switch strings.ToUpper(typ) {
			case "PDF":
				pdf = raw
			case "EPUB":
				epub = raw
			case "CBX", "CBZ", "CBR":
				cbx = raw
			case "AUDIOBOOK":
				audio = raw
			}
		} else if epub == nil && pdf == nil && cbx == nil && audio == nil {
			epub = raw
		}
	}
	var finished any
	if req.DateFinished != nil && *req.DateFinished != "" {
		finished = *req.DateFinished
	}
	// Derive read status from progress like upstream (no downgrade from READ).
	now := time.Now().UTC().Format(time.RFC3339)
	status, statusChanged := deriveReadStatus(req, finished)
	if statusChanged && finished == nil && strings.EqualFold(status, "READ") {
		finished = now
	}
	var statusVal any
	if statusChanged {
		statusVal = status
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO user_book_progress (user_id, book_id, last_read_time, date_finished, read_status, pdf_progress_json, epub_progress_json, cbx_progress_json, audiobook_progress_json)
		VALUES (?, ?, datetime('now'), ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, book_id) DO UPDATE SET
			last_read_time=datetime('now'),
			date_finished=COALESCE(excluded.date_finished, user_book_progress.date_finished),
			read_status=CASE WHEN user_book_progress.read_status='READ' THEN 'READ' ELSE COALESCE(excluded.read_status, user_book_progress.read_status) END,
			read_status_modified=CASE WHEN excluded.read_status IS NOT NULL AND user_book_progress.read_status IS NOT excluded.read_status THEN ? ELSE user_book_progress.read_status_modified END,
			pdf_progress_json=COALESCE(excluded.pdf_progress_json, user_book_progress.pdf_progress_json),
			epub_progress_json=COALESCE(excluded.epub_progress_json, user_book_progress.epub_progress_json),
			cbx_progress_json=COALESCE(excluded.cbx_progress_json, user_book_progress.cbx_progress_json),
			audiobook_progress_json=COALESCE(excluded.audiobook_progress_json, user_book_progress.audiobook_progress_json)`,
		userID, req.BookID, finished, statusVal, jsonOrNil(pdf), jsonOrNil(epub), jsonOrNil(cbx), jsonOrNil(audio), now)
	return err
}

// deriveReadStatus infers READ/READING from reported progress percentages.
func deriveReadStatus(req model.ReadProgressRequest, finished any) (string, bool) {
	if finished != nil {
		return "READ", true
	}
	pct := progressPercentOf(req.FileProgress)
	if pct == nil {
		pct = progressPercentOf(req.EpubProgress)
	}
	if pct == nil {
		pct = progressPercentOf(req.PdfProgress)
	}
	if pct == nil {
		pct = progressPercentOf(req.CbxProgress)
	}
	if pct == nil {
		pct = progressPercentOf(req.AudiobookProgress)
	}
	if pct == nil {
		return "", false
	}
	if *pct >= 99.5 {
		return "READ", true
	}
	if *pct > 0 {
		return "READING", true
	}
	return "", false
}

func progressPercentOf(m map[string]any) *float64 {
	if m == nil {
		return nil
	}
	for _, k := range []string{"percentage", "progressPercent", "percent", "progress"} {
		if v, ok := m[k]; ok {
			switch f := v.(type) {
			case float64:
				v := f
				if v <= 1.0 && k != "progressPercent" {
					v = f * 100
				}
				return &v
			case string:
				if p, err := strconv.ParseFloat(f, 64); err == nil {
					if p <= 1.0 && k != "progressPercent" {
						p *= 100
					}
					return &p
				}
			}
		}
	}
	return nil
}

func (s *Store) SetReadStatus(ctx context.Context, userID int64, bookIDs []int64, status string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	for _, id := range bookIDs {
		var finished any
		if strings.EqualFold(status, "READ") {
			finished = now
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO user_book_progress (user_id, book_id, read_status, read_status_modified, date_finished)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(user_id, book_id) DO UPDATE SET
				read_status=excluded.read_status,
				read_status_modified=excluded.read_status_modified,
				date_finished=CASE WHEN excluded.date_finished IS NOT NULL THEN excluded.date_finished
					WHEN excluded.read_status='UNREAD' THEN NULL
					ELSE user_book_progress.date_finished END`,
			userID, id, status, now, finished); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SetPersonalRating(ctx context.Context, userID, bookID int64, rating int) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO user_book_progress (user_id, book_id, personal_rating)
		VALUES (?, ?, ?) ON CONFLICT(user_id, book_id) DO UPDATE SET personal_rating=excluded.personal_rating`, userID, bookID, rating)
	return err
}

func (s *Store) ResetProgress(ctx context.Context, userID int64, bookIDs []int64) error {
	_, err := s.ResetProgressTyped(ctx, userID, bookIDs, "BOOKLORE")
	return err
}

// ResetProgressTyped resets reading progress of the given type and reports,
// per book ID, whether a progress row existed before the reset (mirrors
// upstream's readStatusModifiedTime semantics).
func (s *Store) ResetProgressTyped(ctx context.Context, userID int64, bookIDs []int64, typ string) (map[int64]bool, error) {
	had := map[int64]bool{}
	if len(bookIDs) == 0 {
		return had, nil
	}
	in, args := inClause(bookIDs)
	qargs := append([]any{userID}, args...)
	rows, err := s.DB.QueryContext(ctx, `SELECT book_id FROM user_book_progress WHERE user_id=? AND book_id IN (`+in+`)`, qargs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			had[id] = true
		}
	}
	rows.Close()

	var set string
	switch strings.ToUpper(typ) {
	case "KOREADER":
		set = `koreader_progress_json=NULL`
	case "KOBO":
		set = `kobo_progress_json=NULL`
	default: // BOOKLORE
		set = `last_read_time=NULL, date_finished=NULL, read_status=NULL, read_status_modified=NULL,
			pdf_progress_json=NULL, epub_progress_json=NULL, cbx_progress_json=NULL, audiobook_progress_json=NULL,
			progress_percent=NULL`
	}
	args2 := append([]any{userID}, args...)
	if _, err := s.DB.ExecContext(ctx, `UPDATE user_book_progress SET `+set+` WHERE user_id=? AND book_id IN (`+in+`)`, args2...); err != nil {
		return nil, err
	}
	if strings.ToUpper(typ) == "KOBO" {
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM kobo_reading_state WHERE user_id=? AND book_id IN (`+in+`)`, args2...); err != nil {
			return nil, err
		}
	}
	return had, nil
}

func jsonOrNil(v any) any {
	switch t := v.(type) {
	case nil:
		return nil
	case []byte:
		if len(t) == 0 {
			return nil
		}
		return string(t)
	case string:
		if t == "" {
			return nil
		}
		return t
	default:
		return v
	}
}

// Settings
func (s *Store) GetAppSetting(ctx context.Context, name string) (string, bool, error) {
	var v sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT val FROM app_settings WHERE name=?`, name).Scan(&v)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v.String, true, nil
}

func (s *Store) ListAppSettings(ctx context.Context) (map[string]any, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT name, val FROM app_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var k string
		var v sql.NullString
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		if !v.Valid || v.String == "" {
			out[k] = nil
			continue
		}
		var parsed any
		if json.Unmarshal([]byte(v.String), &parsed) == nil {
			out[k] = parsed
		} else {
			out[k] = v.String
		}
	}
	return out, rows.Err()
}

func (s *Store) PutAppSetting(ctx context.Context, name string, value any) error {
	var raw string
	switch t := value.(type) {
	case string:
		raw = t
	default:
		b, err := json.Marshal(value)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO app_settings (name, val) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET val=excluded.val`, name, raw)
	return err
}

func (s *Store) PutAppSettings(ctx context.Context, settings map[string]any) error {
	for k, v := range settings {
		if err := s.PutAppSetting(ctx, k, v); err != nil {
			return err
		}
	}
	return nil
}

// Bookdrop
func (s *Store) UpsertBookdrop(ctx context.Context, path, name, ext string, size int64, original any) (int64, error) {
	raw, _ := json.Marshal(original)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO bookdrop_file (file_name, file_path, file_size, extension, status, original_metadata)
		VALUES (?, ?, ?, ?, 'PENDING_REVIEW', ?)
		ON CONFLICT(file_path) DO UPDATE SET file_size=excluded.file_size, updated_at=datetime('now')`, name, path, size, ext, string(raw))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if id == 0 {
		_ = s.DB.QueryRowContext(ctx, `SELECT id FROM bookdrop_file WHERE file_path=?`, path).Scan(&id)
	}
	return id, nil
}

func normalizeBookdropStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "all":
		return ""
	case "pending", "pending_review":
		return "PENDING_REVIEW"
	case "imported":
		return "IMPORTED"
	case "discarded":
		return "DISCARDED"
	default:
		return strings.ToUpper(status)
	}
}

func (s *Store) ListBookdrop(ctx context.Context, status string) ([]model.BookdropFile, error) {
	items, _, err := s.ListBookdropPage(ctx, status, 0, 0)
	return items, err
}

func (s *Store) CountBookdrop(ctx context.Context, status string) (int, error) {
	status = normalizeBookdropStatus(status)
	q := `SELECT COUNT(*) FROM bookdrop_file`
	args := []any{}
	if status != "" {
		q += ` WHERE status=?`
		args = append(args, status)
	}
	var n int
	err := s.DB.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

func (s *Store) ListBookdropPage(ctx context.Context, status string, page, size int) ([]model.BookdropFile, int, error) {
	status = normalizeBookdropStatus(status)
	total, err := s.CountBookdrop(ctx, status)
	if err != nil {
		return nil, 0, err
	}
	q := `SELECT id, file_name, file_path, file_size, extension, status, original_metadata, fetched_metadata, created_at, updated_at FROM bookdrop_file`
	args := []any{}
	if status != "" {
		q += ` WHERE status=?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC`
	if size > 0 {
		if page < 0 {
			page = 0
		}
		q += ` LIMIT ? OFFSET ?`
		args = append(args, size, page*size)
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.BookdropFile
	for rows.Next() {
		var f model.BookdropFile
		var sizeN sql.NullInt64
		var ext, orig, fetched, created, updated sql.NullString
		if err := rows.Scan(&f.ID, &f.FileName, &f.FilePath, &sizeN, &ext, &f.Status, &orig, &fetched, &created, &updated); err != nil {
			return nil, 0, err
		}
		if sizeN.Valid {
			f.FileSize = &sizeN.Int64
		}
		f.Extension = ext.String
		f.OriginalMetadata = asJSON(orig)
		f.FetchedMetadata = asJSON(fetched)
		if created.Valid {
			f.CreatedAt = formatTime(created.String)
		}
		if updated.Valid {
			f.UpdatedAt = formatTime(updated.String)
		}
		out = append(out, f)
	}
	if out == nil {
		out = []model.BookdropFile{}
	}
	return out, total, rows.Err()
}

func (s *Store) GetBookdrop(ctx context.Context, id int64) (*model.BookdropFile, error) {
	items, _, err := s.ListBookdropPage(ctx, "", 0, 0)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].ID == id {
			return &items[i], nil
		}
	}
	return nil, ErrNotFound
}

func (s *Store) ListBookdropByIDs(ctx context.Context, ids []int64) ([]model.BookdropFile, error) {
	if len(ids) == 0 {
		return []model.BookdropFile{}, nil
	}
	all, err := s.ListBookdrop(ctx, "")
	if err != nil {
		return nil, err
	}
	want := map[int64]struct{}{}
	for _, id := range ids {
		want[id] = struct{}{}
	}
	out := make([]model.BookdropFile, 0, len(ids))
	for _, f := range all {
		if _, ok := want[f.ID]; ok {
			out = append(out, f)
		}
	}
	return out, nil
}

func (s *Store) ResolveBookdropIDs(ctx context.Context, selectAll bool, excluded, selected []int64) ([]int64, error) {
	if !selectAll {
		if selected == nil {
			return []int64{}, nil
		}
		return append([]int64{}, selected...), nil
	}
	all, err := s.ListBookdrop(ctx, "PENDING_REVIEW")
	if err != nil {
		return nil, err
	}
	excl := map[int64]struct{}{}
	for _, id := range excluded {
		excl[id] = struct{}{}
	}
	out := make([]int64, 0, len(all))
	for _, f := range all {
		if _, skip := excl[f.ID]; skip {
			continue
		}
		out = append(out, f.ID)
	}
	return out, nil
}

func (s *Store) SetBookdropStatus(ctx context.Context, id int64, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE bookdrop_file SET status=?, updated_at=datetime('now') WHERE id=?`, status, id)
	return err
}

func (s *Store) SetBookdropFetchedMetadata(ctx context.Context, id int64, metadata any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE bookdrop_file SET fetched_metadata=?, updated_at=datetime('now') WHERE id=?`, string(raw), id)
	return err
}

func (s *Store) DeleteBookdrop(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM bookdrop_file WHERE id=?`, id)
	return err
}

func (s *Store) DeleteBookdrops(ctx context.Context, ids []int64) error {
	for _, id := range ids {
		if err := s.DeleteBookdrop(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// Annotations
func (s *Store) ListAnnotations(ctx context.Context, userID, bookID int64) ([]model.Annotation, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, book_id, cfi, text, color, style, note, chapter_title, version, created_at, updated_at
		FROM annotations WHERE user_id=? AND book_id=? ORDER BY id`, userID, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Annotation
	for rows.Next() {
		var a model.Annotation
		var color, style, note, chap sql.NullString
		var c, u string
		if err := rows.Scan(&a.ID, &a.UserID, &a.BookID, &a.CFI, &a.Text, &color, &style, &note, &chap, &a.Version, &c, &u); err != nil {
			return nil, err
		}
		a.Color, a.Style, a.Note, a.ChapterTitle = color.String, style.String, note.String, chap.String
		a.CreatedAt, a.UpdatedAt = formatTime(c), formatTime(u)
		out = append(out, a)
	}
	if out == nil {
		out = []model.Annotation{}
	}
	return out, nil
}

func (s *Store) CreateAnnotation(ctx context.Context, userID int64, a model.Annotation) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO annotations (user_id, book_id, cfi, text, color, style, note, chapter_title, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)`, userID, a.BookID, a.CFI, a.Text, emptyNil(a.Color), emptyNil(a.Style), emptyNil(a.Note), emptyNil(a.ChapterTitle))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) GetAnnotation(ctx context.Context, userID, id int64) (*model.Annotation, error) {
	var a model.Annotation
	var color, style, note, chap sql.NullString
	var c, u string
	err := s.DB.QueryRowContext(ctx, `SELECT id, user_id, book_id, cfi, text, color, style, note, chapter_title, version, created_at, updated_at
		FROM annotations WHERE id=? AND user_id=?`, id, userID).
		Scan(&a.ID, &a.UserID, &a.BookID, &a.CFI, &a.Text, &color, &style, &note, &chap, &a.Version, &c, &u)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Color, a.Style, a.Note, a.ChapterTitle = color.String, style.String, note.String, chap.String
	a.CreatedAt, a.UpdatedAt = formatTime(c), formatTime(u)
	return &a, nil
}

func (s *Store) UpdateAnnotation(ctx context.Context, userID, id int64, a model.Annotation) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE annotations SET
		cfi=COALESCE(NULLIF(?,''), cfi),
		text=COALESCE(NULLIF(?,''), text),
		color=COALESCE(?, color),
		style=COALESCE(?, style),
		note=COALESCE(?, note),
		chapter_title=COALESCE(?, chapter_title),
		version=version+1,
		updated_at=datetime('now')
		WHERE id=? AND user_id=?`,
		a.CFI, a.Text, emptyNil(a.Color), emptyNil(a.Style), emptyNil(a.Note), emptyNil(a.ChapterTitle), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteAnnotation(ctx context.Context, userID, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM annotations WHERE id=? AND user_id=?`, id, userID)
	return err
}

func (s *Store) CreateTask(ctx context.Context, typ string) (string, error) {
	id := newID()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO tasks (id, type, status, progress) VALUES (?, ?, 'IN_PROGRESS', 0)`, id, typ)
	return id, err
}

func (s *Store) UpdateTask(ctx context.Context, id, status, message string, progress *int) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE tasks SET status=?, message=?, progress=?, completed_at=CASE WHEN ? IN ('COMPLETED','FAILED') THEN datetime('now') ELSE completed_at END WHERE id=?`,
		status, message, progress, status, id)
	return err
}

func (s *Store) ListTasks(ctx context.Context) ([]model.TaskInfo, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, type, status, message, progress, created_at, updated_at FROM tasks ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.TaskInfo
	for rows.Next() {
		var t model.TaskInfo
		var msg sql.NullString
		var prog sql.NullInt64
		var c, u string
		if err := rows.Scan(&t.ID, &t.Type, &t.Status, &msg, &prog, &c, &u); err != nil {
			return nil, err
		}
		t.Message = msg.String
		if prog.Valid {
			v := int(prog.Int64)
			t.Progress = &v
		}
		t.CreatedAt, t.UpdatedAt = formatTime(c), formatTime(u)
		out = append(out, t)
	}
	if out == nil {
		out = []model.TaskInfo{}
	}
	return out, nil
}

const (
	koboShelfName = "Kobo"
	koboShelfIcon = "pi pi-tablet"
	koboShelfIconType = "lucide"
)

func (s *Store) GetOrCreateKoboToken(ctx context.Context, userID int64) (model.KoboSyncSettings, error) {
	st, err := s.getKoboSettings(ctx, userID)
	if err == ErrNotFound {
		tok := newID()
		_, err = s.DB.ExecContext(ctx, `INSERT INTO kobo_user_settings (user_id, token, sync_enabled) VALUES (?, ?, 1)`, userID, tok)
		if err != nil {
			return st, err
		}
		st, err = s.getKoboSettings(ctx, userID)
	}
	if err != nil {
		return st, err
	}
	if st.SyncEnabled {
		if err := s.EnsureKoboShelf(ctx, userID); err != nil {
			return st, err
		}
		return s.getKoboSettings(ctx, userID)
	}
	return st, nil
}

func (s *Store) RegenerateKoboToken(ctx context.Context, userID int64) (model.KoboSyncSettings, error) {
	tok := newID()
	res, err := s.DB.ExecContext(ctx, `UPDATE kobo_user_settings SET token=? WHERE user_id=?`, tok, userID)
	if err != nil {
		return model.KoboSyncSettings{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		_, err = s.DB.ExecContext(ctx, `INSERT INTO kobo_user_settings (user_id, token, sync_enabled) VALUES (?, ?, 1)`, userID, tok)
		if err != nil {
			return model.KoboSyncSettings{}, err
		}
	}
	st, err := s.getKoboSettings(ctx, userID)
	if err != nil {
		return st, err
	}
	if st.SyncEnabled {
		if err := s.EnsureKoboShelf(ctx, userID); err != nil {
			return st, err
		}
		return s.getKoboSettings(ctx, userID)
	}
	return st, nil
}

func (s *Store) UpdateKoboSettings(ctx context.Context, userID int64, in model.KoboSyncSettings) (model.KoboSyncSettings, error) {
	prev, err := s.GetOrCreateKoboToken(ctx, userID)
	if err != nil {
		return model.KoboSyncSettings{}, err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE kobo_user_settings SET
		sync_enabled=?,
		progress_mark_as_reading_threshold=?,
		progress_mark_as_finished_threshold=?,
		auto_add_to_shelf=?,
		hardcover_api_key=?,
		hardcover_sync_enabled=?
		WHERE user_id=?`,
		in.SyncEnabled,
		nullFloat(in.ProgressMarkAsReadingThreshold),
		nullFloat(in.ProgressMarkAsFinishedThreshold),
		in.AutoAddToShelf,
		nullString(in.HardcoverApiKey),
		in.HardcoverSyncEnabled,
		userID,
	)
	if err != nil {
		return model.KoboSyncSettings{}, err
	}
	if in.SyncEnabled {
		if err := s.EnsureKoboShelf(ctx, userID); err != nil {
			return model.KoboSyncSettings{}, err
		}
	} else if prev.SyncEnabled {
		if err := s.DeleteKoboShelf(ctx, userID); err != nil {
			return model.KoboSyncSettings{}, err
		}
	}
	return s.getKoboSettings(ctx, userID)
}

// EnsureKoboShelf creates the system Kobo shelf the Angular UI pins in the sidebar.
func (s *Store) EnsureKoboShelf(ctx context.Context, userID int64) error {
	var id int64
	var icon sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, icon FROM shelf WHERE user_id=? AND name=?`, userID, koboShelfName).Scan(&id, &icon)
	if err == sql.ErrNoRows {
		sh, err := s.CreateShelf(ctx, userID, koboShelfName, koboShelfIcon, koboShelfIconType)
		if err != nil {
			if err == ErrConflict {
				err = s.DB.QueryRowContext(ctx, `SELECT id FROM shelf WHERE user_id=? AND name=?`, userID, koboShelfName).Scan(&id)
				if err != nil {
					return err
				}
			} else {
				return err
			}
		} else {
			id = sh.ID
		}
	} else if err != nil {
		return err
	} else if icon.String != koboShelfIcon {
		if _, err := s.DB.ExecContext(ctx, `UPDATE shelf SET icon=?, icon_type=? WHERE id=?`, koboShelfIcon, koboShelfIconType, id); err != nil {
			return err
		}
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE kobo_user_settings SET shelf_id=? WHERE user_id=?`, id, userID)
	return err
}

// DeleteKoboShelf removes the system Kobo shelf when sync is turned off.
func (s *Store) DeleteKoboShelf(ctx context.Context, userID int64) error {
	var id sql.NullInt64
	_ = s.DB.QueryRowContext(ctx, `SELECT shelf_id FROM kobo_user_settings WHERE user_id=?`, userID).Scan(&id)
	if id.Valid {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM shelf WHERE id=? AND user_id=?`, id.Int64, userID)
	}
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM shelf WHERE user_id=? AND name=?`, userID, koboShelfName)
	_, err := s.DB.ExecContext(ctx, `UPDATE kobo_user_settings SET shelf_id=NULL WHERE user_id=?`, userID)
	return err
}

type KoboShelfBook struct {
	ID    int64
	Title string
	Rev   string
}

// ListKoboShelfBooks returns books currently on the user's Kobo shelf.
func (s *Store) ListKoboShelfBooks(ctx context.Context, userID int64) ([]KoboShelfBook, error) {
	st, err := s.getKoboSettings(ctx, userID)
	if err != nil {
		if err == ErrNotFound {
			return []KoboShelfBook{}, nil
		}
		return nil, err
	}
	if !st.SyncEnabled || st.ShelfID == nil {
		return []KoboShelfBook{}, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT b.id, COALESCE(m.title, ''), COALESCE(b.metadata_updated_at, b.added_on, '')
		FROM book_shelf_mapping bsm
		JOIN book b ON b.id=bsm.book_id AND b.deleted=0
		LEFT JOIN book_metadata m ON m.book_id=b.id
		WHERE bsm.shelf_id=?`, *st.ShelfID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KoboShelfBook
	for rows.Next() {
		var b KoboShelfBook
		if err := rows.Scan(&b.ID, &b.Title, &b.Rev); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if out == nil {
		out = []KoboShelfBook{}
	}
	return out, rows.Err()
}

// AutoAddBookToKoboShelves adds a newly imported book to every user shelf with auto-add on.
func (s *Store) AutoAddBookToKoboShelves(ctx context.Context, bookID int64) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id, shelf_id FROM kobo_user_settings
		WHERE sync_enabled=1 AND auto_add_to_shelf=1 AND shelf_id IS NOT NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var shelfIDs []int64
	for rows.Next() {
		var userID, shelfID int64
		if err := rows.Scan(&userID, &shelfID); err != nil {
			return err
		}
		shelfIDs = append(shelfIDs, shelfID)
	}
	if len(shelfIDs) == 0 {
		return nil
	}
	return s.AssignShelves(ctx, []int64{bookID}, shelfIDs, false)
}

func (s *Store) getKoboSettings(ctx context.Context, userID int64) (model.KoboSyncSettings, error) {
	var st model.KoboSyncSettings
	var shelf sql.NullInt64
	var reading, finished sql.NullFloat64
	var hardcoverKey sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT token, sync_enabled, shelf_id,
		progress_mark_as_reading_threshold, progress_mark_as_finished_threshold,
		auto_add_to_shelf, hardcover_api_key, hardcover_sync_enabled
		FROM kobo_user_settings WHERE user_id=?`, userID).
		Scan(&st.Token, &st.SyncEnabled, &shelf, &reading, &finished, &st.AutoAddToShelf, &hardcoverKey, &st.HardcoverSyncEnabled)
	if err == sql.ErrNoRows {
		return st, ErrNotFound
	}
	if err != nil {
		return st, err
	}
	if shelf.Valid {
		st.ShelfID = &shelf.Int64
	}
	if reading.Valid {
		v := reading.Float64
		st.ProgressMarkAsReadingThreshold = &v
	}
	if finished.Valid {
		v := finished.Float64
		st.ProgressMarkAsFinishedThreshold = &v
	}
	if hardcoverKey.Valid {
		st.HardcoverApiKey = hardcoverKey.String
	}
	return st, nil
}

func nullFloat(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (s *Store) UserByKoboToken(ctx context.Context, token string) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT user_id FROM kobo_user_settings WHERE token=?`, token).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return id, err
}

func (s *Store) SaveKoboState(ctx context.Context, userID, bookID int64, state any) error {
	raw, _ := json.Marshal(state)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kobo_reading_state (user_id, book_id, state_json) VALUES (?, ?, ?)
		ON CONFLICT(user_id, book_id) DO UPDATE SET state_json=excluded.state_json, updated_at=datetime('now')`, userID, bookID, string(raw))
	return err
}

func (s *Store) GetKoboState(ctx context.Context, userID, bookID int64) (map[string]any, error) {
	var raw sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT state_json FROM kobo_reading_state WHERE user_id=? AND book_id=?`, userID, bookID).Scan(&raw)
	if err == sql.ErrNoRows || !raw.Valid {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw.String), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveKoboProgress mirrors a device-reported Kobo reading state into the
// unified user_book_progress row so web reader / KOReader / stats see it.
func (s *Store) SaveKoboProgress(ctx context.Context, userID, bookID int64, progress any, readStatus string, percent float64) error {
	raw, _ := json.Marshal(progress)
	now := time.Now().UTC().Format(time.RFC3339)
	var finished any
	if strings.EqualFold(readStatus, "READ") {
		finished = now
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO user_book_progress (user_id, book_id, kobo_progress_json, progress_percent, read_status, read_status_modified, last_read_time, date_finished)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, book_id) DO UPDATE SET
			kobo_progress_json=excluded.kobo_progress_json,
			progress_percent=excluded.progress_percent,
			read_status=excluded.read_status,
			read_status_modified=excluded.read_status_modified,
			last_read_time=excluded.last_read_time,
			date_finished=COALESCE(excluded.date_finished, user_book_progress.date_finished)`,
		userID, bookID, string(raw), percent, readStatus, now, now, finished)
	return err
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func filterToRaw(filter any) string {
	switch v := filter.(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	case model.FilterJSON:
		return string(v)
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

func (s *Store) DeleteBookdropByPath(ctx context.Context, path string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM bookdrop_file WHERE file_path=?`, path)
	return err
}

func (s *Store) FindBookdropIDByPath(ctx context.Context, path string) (int64, bool, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM bookdrop_file WHERE file_path=?`, path).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}
