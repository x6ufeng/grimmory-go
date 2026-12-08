package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

// --- Physical books ---

func normalizeISBN(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}

// CreatePhysicalBook creates an is_physical book with metadata, no files.
// Returns ErrConflict if the ISBN already exists in the library.
func (s *Store) CreatePhysicalBook(ctx context.Context, libraryID int64, m model.BookMetadata) (int64, error) {
	isbn13 := normalizeISBN(m.Isbn13)
	isbn10 := normalizeISBN(m.Isbn10)
	if isbn13 != "" || isbn10 != "" {
		var existing int64
		err := s.DB.QueryRowContext(ctx, `SELECT b.id FROM book b JOIN book_metadata bm ON bm.book_id=b.id
			WHERE b.library_id=? AND b.deleted=0 AND (bm.isbn_13=? OR bm.isbn_10=? OR (?<>'' AND bm.isbn_13=?) OR (?<>'' AND bm.isbn_10=?))`,
			libraryID, isbn13, isbn10, isbn10, isbn13, isbn13, isbn10).Scan(&existing)
		if err == nil {
			return 0, ErrConflict
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO book (library_id, is_physical, added_on, scanned_on) VALUES (?,1,datetime('now'),datetime('now'))`, libraryID)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	m.BookID = id
	if err := s.insertMetadata(ctx, id, m); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) insertMetadata(ctx context.Context, bookID int64, m model.BookMetadata) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO book_metadata (book_id, title, subtitle, publisher, published_date, description, series_name, series_number, series_total, isbn_13, isbn_10, page_count, language, narrator, age_rating, content_rating)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(book_id) DO UPDATE SET title=excluded.title, subtitle=excluded.subtitle, publisher=excluded.publisher, published_date=excluded.published_date, description=excluded.description, series_name=excluded.series_name, series_number=excluded.series_number, series_total=excluded.series_total, isbn_13=excluded.isbn_13, isbn_10=excluded.isbn_10, page_count=excluded.page_count, language=excluded.language, narrator=excluded.narrator, age_rating=excluded.age_rating, content_rating=excluded.content_rating`,
		bookID, m.Title, nullStr2(m.Subtitle), nullStr2(m.Publisher), m.PublishedDate, nullStr2(m.Description), nullStr2(m.SeriesName), m.SeriesNumber, m.SeriesTotal, nullStr2(m.Isbn13), nullStr2(m.Isbn10), m.PageCount, nullStr2(m.Language), nullStr2(m.Narrator), m.AgeRating, m.ContentRating)
	if err != nil {
		return err
	}
	// authors/categories/tags/moods mappings
	linkNames := func(table, mapTable, col string, names []string) error {
		for _, n := range names {
			if strings.TrimSpace(n) == "" {
				continue
			}
			var nid int64
			if err := s.DB.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE name=?`, n).Scan(&nid); err != nil {
				res, err := s.DB.ExecContext(ctx, `INSERT INTO `+table+` (name) VALUES (?)`, n)
				if err != nil {
					return err
				}
				nid, _ = res.LastInsertId()
			}
			if _, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO `+mapTable+` (book_id, `+col+`_id) VALUES (?,?)`, bookID, nid); err != nil {
				return err
			}
		}
		return nil
	}
	if err := linkNames("author", "book_metadata_author_mapping", "author", m.Authors); err != nil {
		return err
	}
	if err := linkNames("category", "book_metadata_category_mapping", "category", m.Categories); err != nil {
		return err
	}
	if err := linkNames("tag", "book_metadata_tag_mapping", "tag", m.Tags); err != nil {
		return err
	}
	if err := linkNames("mood", "book_metadata_mood_mapping", "mood", m.Moods); err != nil {
		return err
	}
	return nil
}

func nullStr2(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) SetPhysical(ctx context.Context, bookID int64, physical bool) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE book SET is_physical=? WHERE id=?`, physical, bookID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Book files (additional/supplementary) ---

func (s *Store) ListBookFiles(ctx context.Context, bookID int64, isBookOnly *bool) ([]model.BookFile, error) {
	q := `SELECT id, book_id, file_name, COALESCE(file_path,''), COALESCE(file_sub_path,''), is_book, is_folder_based, COALESCE(book_type,''), COALESCE(archive_type,''), file_size_kb, COALESCE(extension,''), COALESCE(description,''), added_on FROM book_file WHERE book_id=?`
	args := []any{bookID}
	if isBookOnly != nil {
		q += ` AND is_book=?`
		if *isBookOnly {
			args = append(args, 1)
		} else {
			args = append(args, 0)
		}
	}
	q += ` ORDER BY id`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.BookFile{}
	for rows.Next() {
		var f model.BookFile
		var size sql.NullInt64
		var added sql.NullString
		if err := rows.Scan(&f.ID, &f.BookID, &f.FileName, &f.FilePath, &f.FileSubPath, &f.IsBook, &f.FolderBased, &f.BookType, &f.ArchiveType, &size, &f.Extension, &f.Description, &added); err != nil {
			return nil, err
		}
		if size.Valid {
			v := size.Int64
			f.FileSizeKb = &v
		}
		if added.Valid {
			t := added.String
			f.AddedOn = &t
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) DeleteBookFile(ctx context.Context, bookID, fileID int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM book_file WHERE id=? AND book_id=?`, fileID, bookID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DetachBookFile turns an additional file into its own book record.
func (s *Store) DetachBookFile(ctx context.Context, bookID, fileID int64, copyMetadata bool) (int64, error) {
	f, err := s.GetBookFile(ctx, bookID, fileID)
	if err != nil {
		return 0, err
	}
	var libraryID int64
	if err := s.DB.QueryRowContext(ctx, `SELECT library_id FROM book WHERE id=?`, bookID).Scan(&libraryID); err != nil {
		return 0, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO book (library_id, is_physical, added_on, scanned_on) VALUES (?,0,datetime('now'),datetime('now'))`, libraryID)
	if err != nil {
		return 0, err
	}
	newID, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `UPDATE book_file SET book_id=?, is_book=1 WHERE id=?`, newID, fileID); err != nil {
		return 0, err
	}
	if copyMetadata {
		if _, err := tx.ExecContext(ctx, `INSERT INTO book_metadata (book_id, title, subtitle, publisher, published_date, description, series_name, series_number, series_total, isbn_13, isbn_10, page_count, language, narrator, age_rating, content_rating)
			SELECT ?, title, subtitle, publisher, published_date, description, series_name, series_number, series_total, isbn_13, isbn_10, page_count, language, narrator, age_rating, content_rating FROM book_metadata WHERE book_id=?`, newID, bookID); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO book_metadata_author_mapping (book_id, author_id) SELECT ?, author_id FROM book_metadata_author_mapping WHERE book_id=?`, newID, bookID); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO book_metadata_category_mapping (book_id, category_id) SELECT ?, category_id FROM book_metadata_category_mapping WHERE book_id=?`, newID, bookID); err != nil {
			return 0, err
		}
	}
	// title fallback to file name
	if _, err := tx.ExecContext(ctx, `UPDATE book_metadata SET title=? WHERE book_id=? AND (title IS NULL OR title='')`, f.FileName, newID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return newID, nil
}

// --- Viewer settings (per user+book, stored in user_settings JSON) ---

func (s *Store) GetViewerSettings(ctx context.Context, userID, bookID int64) (map[string]any, error) {
	settings, err := s.UserSettings(ctx, userID)
	if err != nil {
		return map[string]any{}, nil
	}
	key := "viewerSettings"
	if raw, ok := settings[key]; ok {
		if m, ok := raw.(map[string]any); ok {
			if v, ok := m[itoa64(bookID)]; ok {
				if vm, ok := v.(map[string]any); ok {
					return vm, nil
				}
			}
		}
	}
	return map[string]any{}, nil
}

func (s *Store) PutViewerSettings(ctx context.Context, userID, bookID int64, settings map[string]any) error {
	all, err := s.UserSettings(ctx, userID)
	if err != nil {
		all = map[string]any{}
	}
	key := "viewerSettings"
	m, _ := all[key].(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	m[itoa64(bookID)] = settings
	all[key] = m
	return s.UpsertUserSetting(ctx, userID, key, m)
}

func itoa64(i int64) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		b[pos] = '-'
	}
	return string(b[pos:])
}

// --- Bulk metadata edit ---

type BulkMetadataUpdate struct {
	BookIDs          []int64   `json:"bookIds"`
	Authors          []string  `json:"authors"`
	ClearAuthors     bool      `json:"clearAuthors"`
	Publisher        *string   `json:"publisher"`
	ClearPublisher   bool      `json:"clearPublisher"`
	Language         *string   `json:"language"`
	ClearLanguage    bool      `json:"clearLanguage"`
	SeriesName       *string   `json:"seriesName"`
	ClearSeriesName  bool      `json:"clearSeriesName"`
	SeriesTotal      *int      `json:"seriesTotal"`
	ClearSeriesTotal bool      `json:"clearSeriesTotal"`
	PublishedDate    *string   `json:"publishedDate"`
	ClearPublished   bool      `json:"clearPublishedDate"`
	Categories       []string  `json:"genres"`
	ClearCategories  bool      `json:"clearGenres"`
	MergeCategories  bool      `json:"mergeCategories"`
	Moods            []string  `json:"moods"`
	ClearMoods       bool      `json:"clearMoods"`
	MergeMoods       bool      `json:"mergeMoods"`
	Tags             []string  `json:"tags"`
	ClearTags        bool      `json:"clearTags"`
	MergeTags        bool      `json:"mergeTags"`
	AgeRating        *int      `json:"ageRating"`
	ClearAgeRating   bool      `json:"clearAgeRating"`
	ContentRating    *string   `json:"contentRating"`
	ClearContent     bool      `json:"clearContentRating"`
}

func (s *Store) BulkEditMetadata(ctx context.Context, req BulkMetadataUpdate) error {
	for _, bookID := range req.BookIDs {
		var m model.BookMetadata
		err := s.DB.QueryRowContext(ctx, `SELECT book_id, COALESCE(title,''), COALESCE(publisher,''), COALESCE(language,''), COALESCE(series_name,''), series_total, COALESCE(published_date,'') FROM book_metadata WHERE book_id=?`, bookID).
			Scan(&m.BookID, &m.Title, &m.Publisher, &m.Language, &m.SeriesName, &m.SeriesTotal, &m.PublishedDate)
		if err != nil {
			continue // skip books without metadata
		}
		if req.ClearPublisher {
			m.Publisher = ""
		} else if req.Publisher != nil {
			m.Publisher = *req.Publisher
		}
		if req.ClearLanguage {
			m.Language = ""
		} else if req.Language != nil {
			m.Language = *req.Language
		}
		if req.ClearSeriesName {
			m.SeriesName = ""
		} else if req.SeriesName != nil {
			m.SeriesName = *req.SeriesName
		}
		if req.ClearSeriesTotal {
			m.SeriesTotal = nil
		} else if req.SeriesTotal != nil {
			m.SeriesTotal = req.SeriesTotal
		}
		if req.ClearPublished {
			m.PublishedDate = nil
		} else if req.PublishedDate != nil {
			d := *req.PublishedDate
			m.PublishedDate = &d
		}
		if req.ClearAgeRating {
			m.AgeRating = nil
		} else if req.AgeRating != nil {
			m.AgeRating = req.AgeRating
		}
		if req.ClearContent {
			m.ContentRating = ""
		} else if req.ContentRating != nil {
			m.ContentRating = *req.ContentRating
		}
		// scalar updates
		if _, err := s.DB.ExecContext(ctx, `UPDATE book_metadata SET publisher=?, language=?, series_name=?, series_total=?, published_date=?, age_rating=?, content_rating=? WHERE book_id=?`,
			nullStr2(m.Publisher), nullStr2(m.Language), nullStr2(m.SeriesName), m.SeriesTotal, m.PublishedDate, m.AgeRating, m.ContentRating, bookID); err != nil {
			continue
		}
		// list fields
		applyList := func(mapTable, idCol, nameTable string, values []string, clear, merge bool) error {
			if clear {
				if _, err := s.DB.ExecContext(ctx, `DELETE FROM `+mapTable+` WHERE book_id=?`, bookID); err != nil {
					return err
				}
			}
			if len(values) == 0 {
				return nil
			}
			if !clear && !merge {
				if _, err := s.DB.ExecContext(ctx, `DELETE FROM `+mapTable+` WHERE book_id=?`, bookID); err != nil {
					return err
				}
			}
			for _, v := range values {
				if strings.TrimSpace(v) == "" {
					continue
				}
				var nid int64
				if err := s.DB.QueryRowContext(ctx, `SELECT id FROM `+nameTable+` WHERE name=?`, v).Scan(&nid); err != nil {
					res, err := s.DB.ExecContext(ctx, `INSERT INTO `+nameTable+` (name) VALUES (?)`, v)
					if err != nil {
						return err
					}
					nid, _ = res.LastInsertId()
				}
				if _, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO `+mapTable+` (book_id, `+idCol+`_id) VALUES (?,?)`, bookID, nid); err != nil {
					return err
				}
			}
			return nil
		}
		_ = applyList("book_metadata_category_mapping", "category", "category", req.Categories, req.ClearCategories, req.MergeCategories)
		_ = applyList("book_metadata_mood_mapping", "mood", "mood", req.Moods, req.ClearMoods, req.MergeMoods)
		_ = applyList("book_metadata_tag_mapping", "tag", "tag", req.Tags, req.ClearTags, req.MergeTags)
		if req.ClearAuthors {
			_, _ = s.DB.ExecContext(ctx, `DELETE FROM book_metadata_author_mapping WHERE book_id=?`, bookID)
		}
		if len(req.Authors) > 0 && !req.ClearAuthors {
			_, _ = s.DB.ExecContext(ctx, `DELETE FROM book_metadata_author_mapping WHERE book_id=?`, bookID)
		}
		for _, a := range req.Authors {
			if strings.TrimSpace(a) == "" {
				continue
			}
			var aid int64
			if err := s.DB.QueryRowContext(ctx, `SELECT id FROM author WHERE name=?`, a).Scan(&aid); err != nil {
				res, err := s.DB.ExecContext(ctx, `INSERT INTO author (name) VALUES (?)`, a)
				if err != nil {
					continue
				}
				aid, _ = res.LastInsertId()
			}
			_, _ = s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO book_metadata_author_mapping (book_id, author_id) VALUES (?,?)`, bookID, aid)
		}
	}
	return nil
}

// --- Duplicates ---

type DuplicateGroup struct {
	Key    string  `json:"key"`
	BookIDs []int64 `json:"bookIds"`
}

func (s *Store) FindDuplicates(ctx context.Context, libraryID int64, matchByIsbn, matchByExternalID, matchByTitleAuthor, matchByDirectory, matchByFilename bool) ([]DuplicateGroup, error) {
	rows2, err := s.DB.QueryContext(ctx, `SELECT b.id, COALESCE(bm.isbn_13,''), COALESCE(bm.isbn_10,''), COALESCE(bm.google_id,''), COALESCE(bm.openlibrary_id,''), COALESCE(bm.asin,''), COALESCE(bm.goodreads_id,''), LOWER(COALESCE(bm.title,'')), COALESCE(b.library_path_id,0), COALESCE(bf.file_name,''), COALESCE(bf.file_path,'')
		FROM book b
		LEFT JOIN book_metadata bm ON bm.book_id=b.id
		LEFT JOIN book_file bf ON bf.book_id=b.id AND bf.is_book=1
		WHERE b.deleted=0 AND b.library_id=? ORDER BY b.id`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows2.Close()
	groups := map[string][]int64{}
	add := func(key string, id int64) {
		if key == "" {
			return
		}
		groups[key] = append(groups[key], id)
	}
	type titleItem struct {
		id    int64
		title string
	}
	var titleItems []titleItem
	for rows2.Next() {
		var id, pathID int64
		var isbn13, isbn10, google, ol, asin, gr, title, fn, fp string
		if err := rows2.Scan(&id, &isbn13, &isbn10, &google, &ol, &asin, &gr, &title, &pathID, &fn, &fp); err != nil {
			rows2.Close()
			return nil, err
		}
		isbn := normalizeISBN(isbn13)
		if isbn == "" {
			isbn = normalizeISBN(isbn10)
		}
		if matchByIsbn && isbn != "" {
			add("isbn:"+isbn, id)
		}
		if matchByExternalID {
			for _, ext := range []string{google, ol, asin, gr} {
				if ext != "" {
					add("ext:"+ext, id)
				}
			}
		}
		if matchByTitleAuthor && title != "" {
			titleItems = append(titleItems, titleItem{id: id, title: title})
		}
		if matchByDirectory && pathID > 0 {
			add("dir:"+itoa64(pathID), id)
		}
		if matchByFilename && fn != "" {
			add("file:"+strings.ToLower(fn), id)
		}
	}
	if err := rows2.Err(); err != nil {
		rows2.Close()
		return nil, err
	}
	rows2.Close()
	for _, it := range titleItems {
		var authors string
		_ = s.DB.QueryRowContext(ctx, `SELECT GROUP_CONCAT(a.name, '|') FROM book_metadata_author_mapping m JOIN author a ON a.id=m.author_id WHERE m.book_id=? ORDER BY a.name`, it.id).Scan(&authors)
		add("title:"+it.title+"|"+authors, it.id)
	}
	out := []DuplicateGroup{}
	for k, ids := range groups {
		if len(ids) > 1 {
			// dedupe ids
			set := map[int64]bool{}
			uniq := []int64{}
			for _, id := range ids {
				if !set[id] {
					set[id] = true
					uniq = append(uniq, id)
				}
			}
			if len(uniq) > 1 {
				out = append(out, DuplicateGroup{Key: k, BookIDs: uniq})
			}
		}
	}
	return out, nil
}
