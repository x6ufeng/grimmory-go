package store

import (
	"context"
	"fmt"
	"strings"
)

type nameTable struct {
	table, mapTable, idCol, bookCol string
	scalarCol                       string // for series/publisher/language on book_metadata
}

func metadataNameTable(kind string) (nameTable, error) {
	switch strings.ToLower(kind) {
	case "authors", "author":
		return nameTable{table: "author", mapTable: "book_metadata_author_mapping", idCol: "author_id", bookCol: "book_id"}, nil
	case "categories", "category", "genre":
		return nameTable{table: "category", mapTable: "book_metadata_category_mapping", idCol: "category_id", bookCol: "book_id"}, nil
	case "moods", "mood":
		return nameTable{table: "mood", mapTable: "book_metadata_mood_mapping", idCol: "mood_id", bookCol: "book_id"}, nil
	case "tags", "tag":
		return nameTable{table: "tag", mapTable: "book_metadata_tag_mapping", idCol: "tag_id", bookCol: "book_id"}, nil
	case "series":
		return nameTable{scalarCol: "series_name"}, nil
	case "publishers", "publisher":
		return nameTable{scalarCol: "publisher"}, nil
	case "languages", "language":
		return nameTable{scalarCol: "language"}, nil
	default:
		return nameTable{}, fmt.Errorf("unsupported metadataType %q", kind)
	}
}

func (s *Store) ListMetadataNames(ctx context.Context, kind, search string) ([]string, error) {
	nt, err := metadataNameTable(kind)
	if err != nil {
		return nil, err
	}
	search = strings.TrimSpace(search)
	var rows interface {
		Next() bool
		Scan(dest ...any) error
		Close() error
		Err() error
	}
	if nt.scalarCol != "" {
		q := `SELECT DISTINCT ` + nt.scalarCol + ` FROM book_metadata WHERE ` + nt.scalarCol + ` IS NOT NULL AND ` + nt.scalarCol + ` <> ''`
		args := []any{}
		if search != "" {
			q += ` AND lower(` + nt.scalarCol + `) LIKE ?`
			args = append(args, "%"+strings.ToLower(search)+"%")
		}
		q += ` ORDER BY 1`
		r, err := s.DB.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		rows = r
	} else {
		q := `SELECT name FROM ` + nt.table
		args := []any{}
		if search != "" {
			q += ` WHERE lower(name) LIKE ?`
			args = append(args, "%"+strings.ToLower(search)+"%")
		}
		q += ` ORDER BY name`
		r, err := s.DB.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		rows = r
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	if out == nil {
		out = []string{}
	}
	return out, rows.Err()
}

func (s *Store) ConsolidateMetadataNames(ctx context.Context, kind string, targets, merge []string) error {
	nt, err := metadataNameTable(kind)
	if err != nil {
		return err
	}
	if len(targets) == 0 || len(merge) == 0 {
		return nil
	}
	if nt.scalarCol != "" {
		target := targets[0]
		for _, old := range merge {
			if strings.EqualFold(old, target) {
				continue
			}
			if _, err := s.DB.ExecContext(ctx, `UPDATE book_metadata SET `+nt.scalarCol+`=? WHERE lower(`+nt.scalarCol+`)=lower(?)`, target, old); err != nil {
				return err
			}
		}
		return nil
	}
	// Ensure targets exist.
	targetIDs := make([]int64, 0, len(targets))
	for _, name := range targets {
		id, err := s.ensureNamed(ctx, nt.table, name)
		if err != nil {
			return err
		}
		targetIDs = append(targetIDs, id)
	}
	for _, oldName := range merge {
		var oldID int64
		err := s.DB.QueryRowContext(ctx, `SELECT id FROM `+nt.table+` WHERE lower(name)=lower(?)`, oldName).Scan(&oldID)
		if err != nil {
			continue
		}
		// skip if old is one of the targets
		skip := false
		for _, tid := range targetIDs {
			if tid == oldID {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		bookRows, err := s.DB.QueryContext(ctx, `SELECT `+nt.bookCol+` FROM `+nt.mapTable+` WHERE `+nt.idCol+`=?`, oldID)
		if err != nil {
			return err
		}
		var bookIDs []int64
		for bookRows.Next() {
			var bid int64
			if err := bookRows.Scan(&bid); err != nil {
				bookRows.Close()
				return err
			}
			bookIDs = append(bookIDs, bid)
		}
		bookRows.Close()
		for _, bid := range bookIDs {
			if _, err := s.DB.ExecContext(ctx, `DELETE FROM `+nt.mapTable+` WHERE `+nt.bookCol+`=? AND `+nt.idCol+`=?`, bid, oldID); err != nil {
				return err
			}
			for _, tid := range targetIDs {
				_, _ = s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO `+nt.mapTable+` (`+nt.bookCol+`, `+nt.idCol+`) VALUES (?, ?)`, bid, tid)
			}
		}
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM `+nt.table+` WHERE id=?`, oldID)
	}
	return nil
}

func (s *Store) DeleteMetadataNames(ctx context.Context, kind string, values []string) error {
	nt, err := metadataNameTable(kind)
	if err != nil {
		return err
	}
	if len(values) == 0 {
		return nil
	}
	if nt.scalarCol != "" {
		for _, v := range values {
			if _, err := s.DB.ExecContext(ctx, `UPDATE book_metadata SET `+nt.scalarCol+`=NULL WHERE lower(`+nt.scalarCol+`)=lower(?)`, v); err != nil {
				return err
			}
		}
		return nil
	}
	for _, name := range values {
		var id int64
		if err := s.DB.QueryRowContext(ctx, `SELECT id FROM `+nt.table+` WHERE lower(name)=lower(?)`, name).Scan(&id); err != nil {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM `+nt.mapTable+` WHERE `+nt.idCol+`=?`, id); err != nil {
			return err
		}
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM `+nt.table+` WHERE id=?`, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ensureNamed(ctx context.Context, table, name string) (int64, error) {
	name = strings.TrimSpace(name)
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE lower(name)=lower(?)`, name).Scan(&id)
	if err == nil {
		_, _ = s.DB.ExecContext(ctx, `UPDATE `+table+` SET name=? WHERE id=?`, name, id)
		return id, nil
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO `+table+` (name) VALUES (?)`, name)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// BookIDsWithMetadataNames returns book IDs currently associated with the given
// metadata names (authors/categories/moods/tags via mappings; series/publisher/language via scalars).
func (s *Store) BookIDsWithMetadataNames(ctx context.Context, kind string, names []string) ([]int64, error) {
	nt, err := metadataNameTable(kind)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, nil
	}
	seen := map[int64]struct{}{}
	var out []int64
	add := func(id int64) {
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if nt.scalarCol != "" {
		for _, name := range names {
			rows, err := s.DB.QueryContext(ctx, `SELECT book_id FROM book_metadata WHERE lower(`+nt.scalarCol+`)=lower(?)`, name)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return nil, err
				}
				add(id)
			}
			rows.Close()
		}
		return out, nil
	}
	for _, name := range names {
		var id int64
		if err := s.DB.QueryRowContext(ctx, `SELECT id FROM `+nt.table+` WHERE lower(name)=lower(?)`, name).Scan(&id); err != nil {
			continue
		}
		rows, err := s.DB.QueryContext(ctx, `SELECT `+nt.bookCol+` FROM `+nt.mapTable+` WHERE `+nt.idCol+`=?`, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var bid int64
			if err := rows.Scan(&bid); err != nil {
				rows.Close()
				return nil, err
			}
			add(bid)
		}
		rows.Close()
	}
	return out, nil
}

var metadataLockColumns = []string{
	"title_locked", "subtitle_locked", "publisher_locked", "published_date_locked",
	"description_locked", "series_name_locked", "series_number_locked", "series_total_locked",
	"isbn13_locked", "isbn10_locked", "authors_locked", "categories_locked", "tags_locked",
	"cover_locked", "language_locked", "page_count_locked",
}

func (s *Store) SetAllMetadataLocks(ctx context.Context, bookIDs []int64, locked bool) error {
	if len(bookIDs) == 0 {
		return nil
	}
	v := 0
	if locked {
		v = 1
	}
	set := ""
	for i, col := range metadataLockColumns {
		if i > 0 {
			set += ", "
		}
		set += col + "=?"
	}
	args := make([]any, 0, len(metadataLockColumns)+len(bookIDs))
	for range metadataLockColumns {
		args = append(args, v)
	}
	in, inArgs := inClause(bookIDs)
	args = append(args, inArgs...)
	_, err := s.DB.ExecContext(ctx, `UPDATE book_metadata SET `+set+` WHERE book_id IN (`+in+`)`, args...)
	return err
}

func metadataLockColumn(field string) string {
	f := strings.TrimSpace(field)
	switch strings.ToLower(f) {
	case "thumbnaillocked", "coverlocked":
		return "cover_locked"
	}
	// titleLocked -> title_locked
	if strings.HasSuffix(f, "Locked") {
		base := strings.TrimSuffix(f, "Locked")
		var b strings.Builder
		for i, r := range base {
			if i > 0 && r >= 'A' && r <= 'Z' {
				b.WriteByte('_')
			}
			if r >= 'A' && r <= 'Z' {
				b.WriteRune(r + ('a' - 'A'))
			} else {
				b.WriteRune(r)
			}
		}
		col := b.String() + "_locked"
		for _, known := range metadataLockColumns {
			if known == col {
				return col
			}
		}
	}
	return ""
}

func (s *Store) SetMetadataFieldLocks(ctx context.Context, bookIDs []int64, fieldActions map[string]string) error {
	if len(bookIDs) == 0 || len(fieldActions) == 0 {
		return nil
	}
	sets := []string{}
	args := []any{}
	for field, action := range fieldActions {
		col := metadataLockColumn(field)
		if col == "" {
			continue
		}
		v := 0
		if strings.EqualFold(action, "LOCK") {
			v = 1
		}
		sets = append(sets, col+"=?")
		args = append(args, v)
	}
	if len(sets) == 0 {
		return nil
	}
	in, inArgs := inClause(bookIDs)
	args = append(args, inArgs...)
	_, err := s.DB.ExecContext(ctx, `UPDATE book_metadata SET `+strings.Join(sets, ", ")+` WHERE book_id IN (`+in+`)`, args...)
	return err
}
