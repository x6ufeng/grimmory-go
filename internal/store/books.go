package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

type BookInsert struct {
	LibraryID     int64
	LibraryPathID *int64
	Title         string
	Subtitle      string
	Description   string
	Publisher     string
	PublishedDate *string
	ISBN13        string
	ISBN10        string
	Language      string
	PageCount     *int
	SeriesName    string
	SeriesNumber  *float64
	Authors       []string
	Categories    []string
	Tags          []string
	File          FileInsert
}

type FileInsert struct {
	FileName    string
	FilePath    string
	FileSubPath string
	BookType    string
	Extension   string
	FileSizeKb  int64
	FileHash    string
	IsBook      bool
	FolderBased bool
}

func (s *Store) FindFileByHashOrPath(ctx context.Context, hash, absPath string) (bookID int64, fileID int64, ok bool, err error) {
	bID, fID, _, _, _, found, err := s.FindFileRecordByHashOrPath(ctx, hash, absPath)
	return bID, fID, found, err
}

// FindFileRecordByHashOrPath looks up a book_file by hash or path, returning its stored path, hash, and book deleted status.
func (s *Store) FindFileRecordByHashOrPath(ctx context.Context, hash, absPath string) (bookID int64, fileID int64, filePath string, fileHash string, bookDeleted bool, ok bool, err error) {
	var del int
	if hash != "" {
		err = s.DB.QueryRowContext(ctx, `SELECT bf.book_id, bf.id, COALESCE(bf.file_path,''), COALESCE(bf.file_hash,''), COALESCE(b.deleted,0)
			FROM book_file bf JOIN book b ON b.id=bf.book_id WHERE bf.file_hash=? LIMIT 1`, hash).
			Scan(&bookID, &fileID, &filePath, &fileHash, &del)
		if err == nil {
			return bookID, fileID, filePath, fileHash, del != 0, true, nil
		}
		if err != sql.ErrNoRows {
			return 0, 0, "", "", false, false, err
		}
	}
	if absPath != "" {
		err = s.DB.QueryRowContext(ctx, `SELECT bf.book_id, bf.id, COALESCE(bf.file_path,''), COALESCE(bf.file_hash,''), COALESCE(b.deleted,0)
			FROM book_file bf JOIN book b ON b.id=bf.book_id WHERE bf.file_path=? LIMIT 1`, absPath).
			Scan(&bookID, &fileID, &filePath, &fileHash, &del)
		if err == nil {
			return bookID, fileID, filePath, fileHash, del != 0, true, nil
		}
		if err != sql.ErrNoRows {
			return 0, 0, "", "", false, false, err
		}
	}
	return 0, 0, "", "", false, false, nil
}

// RestoreBook un-deletes a soft-deleted book and refreshes its FTS entry.
func (s *Store) RestoreBook(ctx context.Context, bookID int64) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE book SET deleted=0, deleted_at=NULL, scanned_on=datetime('now') WHERE id=?`, bookID); err != nil {
		return err
	}
	_ = s.UpsertFTS(ctx, bookID)
	return nil
}

// UpdateFileMeta updates location, hash, and size for an existing book_file.
func (s *Store) UpdateFileMeta(ctx context.Context, fileID int64, absPath, fileName, subPath, ext, hash string, sizeKb int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE book_file SET file_path=?, file_name=?, file_sub_path=?, extension=?, file_hash=?, file_size_kb=? WHERE id=?`,
		absPath, fileName, emptyNil(subPath), ext, emptyNil(hash), sizeKb, fileID)
	return err
}

// FindBookInDir finds an existing non-deleted book in libraryID whose book file lives in dir
// (and optionally has matching lowercase filename stem).
func (s *Store) FindBookInDir(ctx context.Context, libraryID int64, dir string, stemLower string, matchStem bool) (int64, bool, error) {
	prefix := filepath.Clean(dir) + string(filepath.Separator) + "%"
	rows, err := s.DB.QueryContext(ctx, `SELECT b.id, bf.file_path, bf.file_name FROM book_file bf
		JOIN book b ON b.id=bf.book_id
		WHERE b.library_id=? AND b.deleted=0 AND bf.is_book=1 AND bf.file_path LIKE ? ORDER BY b.id`, libraryID, prefix)
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	cleanDir := filepath.Clean(dir)
	for rows.Next() {
		var bookID int64
		var fp, fn string
		if err := rows.Scan(&bookID, &fp, &fn); err != nil {
			return 0, false, err
		}
		if filepath.Clean(filepath.Dir(fp)) != cleanDir {
			continue
		}
		if matchStem {
			curStem := strings.ToLower(strings.TrimSuffix(fn, filepath.Ext(fn)))
			if strings.HasSuffix(strings.ToLower(fn), ".fb2.zip") {
				curStem = strings.ToLower(strings.TrimSuffix(fn, ".fb2.zip"))
			}
			if curStem != stemLower {
				continue
			}
		}
		return bookID, true, nil
	}
	return 0, false, rows.Err()
}

// BookFilePrefixRow is returned by ListBookFilesUnderPrefix.
type BookFilePrefixRow struct {
	ID       int64
	BookID   int64
	FileName string
	FilePath string
	FileHash string
}

// ListBookFilesUnderPrefix returns book_files in libraryID whose file_path is under dirPrefix.
func (s *Store) ListBookFilesUnderPrefix(ctx context.Context, libraryID int64, dirPrefix string) ([]BookFilePrefixRow, error) {
	clean := filepath.Clean(dirPrefix)
	like := clean + string(filepath.Separator) + "%"
	rows, err := s.DB.QueryContext(ctx, `SELECT bf.id, bf.book_id, bf.file_name, COALESCE(bf.file_path,''), COALESCE(bf.file_hash,'')
		FROM book_file bf JOIN book b ON b.id=bf.book_id
		WHERE b.library_id=? AND b.deleted=0 AND (bf.file_path=? OR bf.file_path LIKE ?)`, libraryID, clean, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BookFilePrefixRow
	for rows.Next() {
		var f BookFilePrefixRow
		if err := rows.Scan(&f.ID, &f.BookID, &f.FileName, &f.FilePath, &f.FileHash); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FindFileDetailsByPath returns bookID, fileID, fileHash for an exact file path.
func (s *Store) FindFileDetailsByPath(ctx context.Context, absPath string) (bookID, fileID int64, fileHash string, ok bool, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT bf.book_id, bf.id, COALESCE(bf.file_hash,'')
		FROM book_file bf JOIN book b ON b.id=bf.book_id
		WHERE bf.file_path=? AND b.deleted=0 LIMIT 1`, absPath).Scan(&bookID, &fileID, &fileHash)
	if err == sql.ErrNoRows {
		return 0, 0, "", false, nil
	}
	if err != nil {
		return 0, 0, "", false, err
	}
	return bookID, fileID, fileHash, true, nil
}

func (s *Store) InsertBook(ctx context.Context, in BookInsert) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO book (library_id, library_path_id, added_on, scanned_on) VALUES (?, ?, datetime('now'), datetime('now'))`,
		in.LibraryID, in.LibraryPathID)
	if err != nil {
		return 0, err
	}
	bookID, _ := res.LastInsertId()
	title := in.Title
	if title == "" {
		title = strings.TrimSuffix(in.File.FileName, filepath.Ext(in.File.FileName))
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO book_metadata (book_id, title, subtitle, publisher, published_date, description, series_name, series_number, isbn_13, isbn_10, page_count, language)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		bookID, title, emptyNil(in.Subtitle), emptyNil(in.Publisher), in.PublishedDate, emptyNil(in.Description),
		emptyNil(in.SeriesName), in.SeriesNumber, emptyNil(in.ISBN13), emptyNil(in.ISBN10), in.PageCount, emptyNil(in.Language))
	if err != nil {
		return 0, err
	}
	search := strings.ToLower(strings.Join([]string{title, in.Subtitle, in.Publisher, in.SeriesName, in.ISBN13, in.ISBN10, strings.Join(in.Authors, " ")}, " "))
	if _, err := tx.ExecContext(ctx, `UPDATE book SET search_text=? WHERE id=?`, search, bookID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO book_file (book_id, file_name, file_path, file_sub_path, is_book, is_folder_based, book_type, file_size_kb, extension, file_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		bookID, in.File.FileName, in.File.FilePath, emptyNil(in.File.FileSubPath), in.File.IsBook, in.File.FolderBased,
		in.File.BookType, in.File.FileSizeKb, in.File.Extension, emptyNil(in.File.FileHash)); err != nil {
		return 0, err
	}
	if err := attachNames(ctx, tx, bookID, in.Authors, "author", "book_metadata_author_mapping", "author_id"); err != nil {
		return 0, err
	}
	if err := attachNames(ctx, tx, bookID, in.Categories, "category", "book_metadata_category_mapping", "category_id"); err != nil {
		return 0, err
	}
	if err := attachNames(ctx, tx, bookID, in.Tags, "tag", "book_metadata_tag_mapping", "tag_id"); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	_ = s.UpsertFTS(ctx, bookID)
	return bookID, nil
}

func attachNames(ctx context.Context, tx *sql.Tx, bookID int64, names []string, table, mapTable, fk string) error {
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE name=?`, name).Scan(&id)
		if err == sql.ErrNoRows {
			res, err := tx.ExecContext(ctx, `INSERT INTO `+table+` (name) VALUES (?)`, name)
			if err != nil {
				// race: try select again
				if err2 := tx.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE name=?`, name).Scan(&id); err2 != nil {
					return err
				}
			} else {
				id, _ = res.LastInsertId()
			}
		} else if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO `+mapTable+` (book_id, `+fk+`) VALUES (?, ?)`, bookID, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SetCoverHash(ctx context.Context, bookID int64, hash string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE book SET book_cover_hash=? WHERE id=?`, hash, bookID)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE book_metadata SET cover_updated_on=datetime('now') WHERE book_id=?`, bookID)
	return err
}

func (s *Store) GetBook(ctx context.Context, id int64, userID int64) (*model.Book, error) {
	books, err := s.loadBooks(ctx, userID, "b.id = ?", []any{id}, "", 0, 0)
	if err != nil {
		return nil, err
	}
	if len(books) == 0 {
		return nil, ErrNotFound
	}
	return &books[0], nil
}

func (s *Store) ListBooks(ctx context.Context, userID int64, libraryID *int64, query string, page, size int, sort string) ([]model.Book, int, error) {
	where := []string{"b.deleted = 0"}
	args := []any{}
	if libraryID != nil {
		where = append(where, "b.library_id = ?")
		args = append(args, *libraryID)
	}
	if q := strings.TrimSpace(query); q != "" {
		ids, err := s.SearchFTS(ctx, q)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			return []model.Book{}, 0, nil
		}
		in, inArgs := inClause(ids)
		where = append(where, "b.id IN ("+in+")")
		args = append(args, inArgs...)
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b LEFT JOIN book_metadata m ON m.book_id=b.id WHERE `+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "b.added_on DESC, b.id DESC"
	switch strings.ToLower(sort) {
	case "title", "title,asc":
		order = "m.title ASC, b.id ASC"
	case "title,desc":
		order = "m.title DESC, b.id DESC"
	case "addedon,asc", "added_on,asc":
		order = "b.added_on ASC, b.id ASC"
	}
	offset := 0
	limit := 0
	if size > 0 {
		limit = size
		offset = page * size
	}
	books, err := s.loadBooks(ctx, userID, clause, args, order, limit, offset)
	return books, total, err
}

func (s *Store) loadBooks(ctx context.Context, userID int64, where string, args []any, order string, limit, offset int) ([]model.Book, error) {
	q := `SELECT b.id, b.library_id, l.name, b.library_path_id, b.metadata_match_score, b.is_physical, b.added_on, b.scanned_on, b.book_cover_hash,
		m.title, m.subtitle, m.publisher, m.published_date, m.description, m.series_name, m.series_number, m.series_total,
		m.isbn_13, m.isbn_10, m.page_count, m.language, m.rating, m.google_id, m.openlibrary_id, m.asin, m.cover_updated_on,
		m.goodreads_id, m.goodreads_rating, m.goodreads_review_count, m.douban_id, m.douban_rating, m.douban_review_count, m.external_url, m.age_rating, m.content_rating, m.narrator
	FROM book b
	JOIN library l ON l.id = b.library_id
	LEFT JOIN book_metadata m ON m.book_id = b.id
	WHERE ` + where
	if order != "" {
		q += " ORDER BY " + order
	}
	if limit > 0 {
		q += fmt.Sprintf(" LIMIT %d OFFSET %d", limit, offset)
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var books []model.Book
	var ids []int64
	for rows.Next() {
		var b model.Book
		var meta model.BookMetadata
		var libPathID sql.NullInt64
		var score sql.NullFloat64
		var physical bool
		var addedOn, scannedOn sql.NullString
		var coverHash sql.NullString
		var title, subtitle, publisher, desc, series, isbn13, isbn10, lang, google, ol, asin sql.NullString
		var pubDate sql.NullString
		var seriesNum sql.NullFloat64
		var seriesTotal, pageCount sql.NullInt64
		var rating, grRating, dbRating sql.NullFloat64
		var coverUp, grID, dbID, extURL, contentRating, narrator sql.NullString
		var grReviews, dbReviews, ageRating sql.NullInt64
		if err := rows.Scan(&b.ID, &b.LibraryID, &b.LibraryName, &libPathID, &score, &physical, &addedOn, &scannedOn, &coverHash,
			&title, &subtitle, &publisher, &pubDate, &desc, &series, &seriesNum, &seriesTotal,
			&isbn13, &isbn10, &pageCount, &lang, &rating, &google, &ol, &asin, &coverUp,
			&grID, &grRating, &grReviews, &dbID, &dbRating, &dbReviews, &extURL, &ageRating, &contentRating, &narrator); err != nil {
			return nil, err
		}
		b.Title = title.String
		b.IsPhysical = boolPtr(physical)
		b.AddedOn = timePtr(addedOn)
		b.ScannedOn = timePtr(scannedOn)
		if score.Valid {
			v := score.Float64
			b.MetadataMatchScore = &v
		}
		if libPathID.Valid {
			b.LibraryPath = &model.LibraryPath{ID: libPathID.Int64, LibraryID: b.LibraryID}
		}
		meta.BookID = b.ID
		meta.Title = title.String
		meta.Subtitle = subtitle.String
		meta.Publisher = publisher.String
		meta.Description = desc.String
		meta.SeriesName = series.String
		meta.Isbn13 = isbn13.String
		meta.Isbn10 = isbn10.String
		meta.Language = lang.String
		meta.GoogleID = google.String
		meta.OpenlibraryID = ol.String
		meta.Asin = asin.String
		if pubDate.Valid && pubDate.String != "" {
			d := dateOnly(pubDate.String)
			meta.PublishedDate = &d
		}
		if seriesNum.Valid {
			v := seriesNum.Float64
			meta.SeriesNumber = &v
		}
		if seriesTotal.Valid {
			v := int(seriesTotal.Int64)
			meta.SeriesTotal = &v
		}
		if pageCount.Valid {
			v := int(pageCount.Int64)
			meta.PageCount = &v
		}
		if rating.Valid {
			v := rating.Float64
			meta.Rating = &v
		}
		meta.GoodreadsID = grID.String
		meta.ExternalURL = extURL.String
		if grRating.Valid {
			v := grRating.Float64
			meta.GoodreadsRating = &v
		}
		if grReviews.Valid {
			v := int(grReviews.Int64)
			meta.GoodreadsReviews = &v
		}
		meta.DoubanID = dbID.String
		if dbRating.Valid {
			v := dbRating.Float64
			meta.DoubanRating = &v
		}
		if dbReviews.Valid {
			v := int(dbReviews.Int64)
			meta.DoubanReviews = &v
		}
		if coverUp.Valid {
			meta.CoverUpdatedOn = formatTimePtr(coverUp)
		}
		if ageRating.Valid {
			v := int(ageRating.Int64)
			meta.AgeRating = &v
		}
		meta.ContentRating = contentRating.String
		meta.Narrator = narrator.String
		b.Metadata = &meta
		books = append(books, b)
		ids = append(ids, b.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(books) == 0 {
		return []model.Book{}, nil
	}
	if err := s.attachBookRelations(ctx, books, ids, userID); err != nil {
		return nil, err
	}
	return books, nil
}

func (s *Store) attachBookRelations(ctx context.Context, books []model.Book, ids []int64, userID int64) error {
	index := map[int64]int{}
	for i, b := range books {
		index[b.ID] = i
	}
	in, args := inClause(ids)

	// files
	frows, err := s.DB.QueryContext(ctx, `SELECT id, book_id, file_name, file_path, file_sub_path, is_book, is_folder_based, book_type, archive_type, file_size_kb, extension, description, added_on
		FROM book_file WHERE book_id IN (`+in+`) ORDER BY id`, args...)
	if err != nil {
		return err
	}
	defer frows.Close()
	for frows.Next() {
		var f model.BookFile
		var sub, typ, arch, desc sql.NullString
		var size sql.NullInt64
		var added sql.NullString
		if err := frows.Scan(&f.ID, &f.BookID, &f.FileName, &f.FilePath, &sub, &f.IsBook, &f.FolderBased, &typ, &arch, &size, &f.Extension, &desc, &added); err != nil {
			return err
		}
		f.FileSubPath = sub.String
		f.BookType = typ.String
		f.ArchiveType = arch.String
		f.Description = desc.String
		if size.Valid {
			f.FileSizeKb = &size.Int64
		}
		f.AddedOn = timePtr(added)
		i, ok := index[f.BookID]
		if !ok {
			continue
		}
		if f.IsBook && books[i].PrimaryFile == nil {
			cp := f
			books[i].PrimaryFile = &cp
		} else if f.IsBook {
			books[i].AlternativeFormats = append(books[i].AlternativeFormats, f)
		} else {
			books[i].SupplementaryFiles = append(books[i].SupplementaryFiles, f)
		}
	}

	// authors / categories / tags
	if err := s.mapNames(ctx, `SELECT m.book_id, a.name FROM book_metadata_author_mapping m JOIN author a ON a.id=m.author_id WHERE m.book_id IN (`+in+`)`, args, func(bookID int64, name string) {
		if i, ok := index[bookID]; ok && books[i].Metadata != nil {
			books[i].Metadata.Authors = append(books[i].Metadata.Authors, name)
		}
	}); err != nil {
		return err
	}
	if err := s.mapNames(ctx, `SELECT m.book_id, c.name FROM book_metadata_category_mapping m JOIN category c ON c.id=m.category_id WHERE m.book_id IN (`+in+`)`, args, func(bookID int64, name string) {
		if i, ok := index[bookID]; ok && books[i].Metadata != nil {
			books[i].Metadata.Categories = append(books[i].Metadata.Categories, name)
		}
	}); err != nil {
		return err
	}
	if err := s.mapNames(ctx, `SELECT m.book_id, t.name FROM book_metadata_tag_mapping m JOIN tag t ON t.id=m.tag_id WHERE m.book_id IN (`+in+`)`, args, func(bookID int64, name string) {
		if i, ok := index[bookID]; ok && books[i].Metadata != nil {
			books[i].Metadata.Tags = append(books[i].Metadata.Tags, name)
		}
	}); err != nil {
		return err
	}
	if err := s.mapNames(ctx, `SELECT m.book_id, mo.name FROM book_metadata_mood_mapping m JOIN mood mo ON mo.id=m.mood_id WHERE m.book_id IN (`+in+`)`, args, func(bookID int64, name string) {
		if i, ok := index[bookID]; ok && books[i].Metadata != nil {
			books[i].Metadata.Moods = append(books[i].Metadata.Moods, name)
		}
	}); err != nil {
		return err
	}

	// shelves + progress
	if userID > 0 {
		srows, err := s.DB.QueryContext(ctx, `SELECT bsm.book_id, sh.id, sh.name, sh.icon, sh.icon_type FROM book_shelf_mapping bsm JOIN shelf sh ON sh.id=bsm.shelf_id WHERE sh.user_id=? AND bsm.book_id IN (`+in+`)`, append([]any{userID}, args...)...)
		if err != nil {
			return err
		}
		for srows.Next() {
			var bookID int64
			var sh model.Shelf
			var icon, iconType sql.NullString
			if err := srows.Scan(&bookID, &sh.ID, &sh.Name, &icon, &iconType); err != nil {
				srows.Close()
				return err
			}
			sh.Icon = icon.String
			sh.IconType = iconType.String
			if i, ok := index[bookID]; ok {
				books[i].Shelves = append(books[i].Shelves, sh)
			}
		}
		srows.Close()

		prows, err := s.DB.QueryContext(ctx, `SELECT book_id, last_read_time, date_finished, read_status, personal_rating,
			pdf_progress_json, epub_progress_json, cbx_progress_json, audiobook_progress_json, koreader_progress_json, kobo_progress_json
			FROM user_book_progress WHERE user_id=? AND book_id IN (`+in+`)`, append([]any{userID}, args...)...)
		if err != nil {
			return err
		}
		for prows.Next() {
			var bookID int64
			var last, fin sql.NullString
			var status sql.NullString
			var rating sql.NullInt64
			var pdf, epub, cbx, audio, ko, kobo sql.NullString
			if err := prows.Scan(&bookID, &last, &fin, &status, &rating, &pdf, &epub, &cbx, &audio, &ko, &kobo); err != nil {
				prows.Close()
				return err
			}
			i, ok := index[bookID]
			if !ok {
				continue
			}
			books[i].LastReadTime = timePtr(last)
			books[i].DateFinished = timePtr(fin)
			if status.Valid {
				v := status.String
				books[i].ReadStatus = &v
			}
			if rating.Valid {
				v := int(rating.Int64)
				books[i].PersonalRating = &v
			}
			books[i].PdfProgress = asJSON(pdf)
			books[i].EpubProgress = asJSON(epub)
			books[i].CbxProgress = asJSON(cbx)
			books[i].AudiobookProgress = asJSON(audio)
			books[i].KoreaderProgress = asJSON(ko)
			books[i].KoboProgress = asJSON(kobo)
		}
		prows.Close()
	}
	return nil
}

func (s *Store) mapNames(ctx context.Context, q string, args []any, fn func(int64, string)) error {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		fn(id, name)
	}
	return rows.Err()
}

func (s *Store) DeleteBooks(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	in, args := inClause(ids)
	_, err := s.DB.ExecContext(ctx, `UPDATE book SET deleted=1, deleted_at=datetime('now') WHERE id IN (`+in+`)`, args...)
	return err
}

func (s *Store) BookIDs(ctx context.Context, libraryID *int64) ([]int64, error) {
	q := `SELECT id FROM book WHERE deleted=0`
	args := []any{}
	if libraryID != nil {
		q += ` AND library_id=?`
		args = append(args, *libraryID)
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

func (s *Store) FormatCounts(ctx context.Context, libraryID int64) (map[string]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT COALESCE(bf.book_type,'UNKNOWN'), COUNT(*) FROM book_file bf
		JOIN book b ON b.id=bf.book_id WHERE b.library_id=? AND b.deleted=0 AND bf.is_book=1 GROUP BY bf.book_type`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var typ string
		var n int64
		if err := rows.Scan(&typ, &n); err != nil {
			return nil, err
		}
		out[typ] = n
	}
	return out, rows.Err()
}

func (s *Store) GetPrimaryFile(ctx context.Context, bookID int64) (*model.BookFile, error) {
	var f model.BookFile
	var sub, typ, arch, desc sql.NullString
	var size sql.NullInt64
	var added sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, book_id, file_name, file_path, file_sub_path, is_book, is_folder_based, book_type, archive_type, file_size_kb, extension, description, added_on
		FROM book_file WHERE book_id=? AND is_book=1 ORDER BY id LIMIT 1`, bookID).Scan(
		&f.ID, &f.BookID, &f.FileName, &f.FilePath, &sub, &f.IsBook, &f.FolderBased, &typ, &arch, &size, &f.Extension, &desc, &added)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	f.FileSubPath = sub.String
	f.BookType = typ.String
	f.ArchiveType = arch.String
	f.Description = desc.String
	if size.Valid {
		f.FileSizeKb = &size.Int64
	}
	f.AddedOn = timePtr(added)
	return &f, nil
}

func (s *Store) UpdateMetadata(ctx context.Context, bookID int64, m model.BookMetadata) error {
	// Partial upsert used by refresh/providers: only overwrite non-empty scalars.
	_, err := s.DB.ExecContext(ctx, `UPDATE book_metadata SET
		title=COALESCE(NULLIF(?,''), title),
		subtitle=CASE WHEN ? IS NULL THEN subtitle ELSE ? END,
		publisher=CASE WHEN ? IS NULL THEN publisher ELSE ? END,
		description=CASE WHEN ? IS NULL THEN description ELSE ? END,
		series_name=CASE WHEN ? IS NULL THEN series_name ELSE ? END,
		isbn_13=CASE WHEN ? IS NULL THEN isbn_13 ELSE ? END,
		isbn_10=CASE WHEN ? IS NULL THEN isbn_10 ELSE ? END,
		language=CASE WHEN ? IS NULL THEN language ELSE ? END,
		google_id=CASE WHEN ? IS NULL THEN google_id ELSE ? END,
		openlibrary_id=CASE WHEN ? IS NULL THEN openlibrary_id ELSE ? END,
		asin=CASE WHEN ? IS NULL THEN asin ELSE ? END,
		page_count=CASE WHEN ? IS NULL THEN page_count ELSE ? END,
		goodreads_id=CASE WHEN ? IS NULL THEN goodreads_id ELSE ? END,
		goodreads_rating=CASE WHEN ? IS NULL THEN goodreads_rating ELSE ? END,
		goodreads_review_count=CASE WHEN ? IS NULL THEN goodreads_review_count ELSE ? END,
		douban_id=CASE WHEN ? IS NULL THEN douban_id ELSE ? END,
		douban_rating=CASE WHEN ? IS NULL THEN douban_rating ELSE ? END,
		douban_review_count=CASE WHEN ? IS NULL THEN douban_review_count ELSE ? END,
		external_url=CASE WHEN ? IS NULL THEN external_url ELSE ? END,
		published_date=CASE WHEN ? IS NULL THEN published_date ELSE ? END,
		series_number=CASE WHEN ? IS NULL THEN series_number ELSE ? END,
		series_total=CASE WHEN ? IS NULL THEN series_total ELSE ? END,
		age_rating=CASE WHEN ? IS NULL THEN age_rating ELSE ? END,
		content_rating=CASE WHEN ? IS NULL THEN content_rating ELSE ? END
		WHERE book_id=?`,
		m.Title,
		nilable(m.Subtitle), m.Subtitle,
		nilable(m.Publisher), m.Publisher,
		nilable(m.Description), m.Description,
		nilable(m.SeriesName), m.SeriesName,
		nilable(m.Isbn13), m.Isbn13,
		nilable(m.Isbn10), m.Isbn10,
		nilable(m.Language), m.Language,
		nilable(m.GoogleID), m.GoogleID,
		nilable(m.OpenlibraryID), m.OpenlibraryID,
		nilable(m.Asin), m.Asin,
		m.PageCount, m.PageCount,
		nilable(m.GoodreadsID), m.GoodreadsID,
		m.GoodreadsRating, m.GoodreadsRating,
		m.GoodreadsReviews, m.GoodreadsReviews,
		nilable(m.DoubanID), m.DoubanID,
		m.DoubanRating, m.DoubanRating,
		m.DoubanReviews, m.DoubanReviews,
		nilable(m.ExternalURL), m.ExternalURL,
		nilablePtr(m.PublishedDate), nilablePtrVal(m.PublishedDate),
		m.SeriesNumber, m.SeriesNumber,
		m.SeriesTotal, m.SeriesTotal,
		m.AgeRating, m.AgeRating,
		nilable(m.ContentRating), m.ContentRating,
		bookID)
	if err != nil {
		return err
	}
	if m.Authors != nil {
		if err := s.replaceNames(ctx, bookID, m.Authors, "author", "book_metadata_author_mapping", "author_id"); err != nil {
			return err
		}
	}
	if m.Categories != nil {
		if err := s.replaceNames(ctx, bookID, m.Categories, "category", "book_metadata_category_mapping", "category_id"); err != nil {
			return err
		}
	}
	if m.Tags != nil {
		if err := s.replaceNames(ctx, bookID, m.Tags, "tag", "book_metadata_tag_mapping", "tag_id"); err != nil {
			return err
		}
	}
	if m.Moods != nil {
		if err := s.replaceNames(ctx, bookID, m.Moods, "mood", "book_metadata_mood_mapping", "mood_id"); err != nil {
			return err
		}
	}
	_ = s.UpsertFTS(ctx, bookID)
	return nil
}

// ReplaceMetadata writes scalar fields and optionally replaces authors/categories/tags/moods.
// When replaceLists is false, list fields are left untouched (nil incoming lists).
func (s *Store) ReplaceMetadata(ctx context.Context, bookID int64, m model.BookMetadata, replaceLists bool) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE book_metadata SET
		title=COALESCE(?, ''),
		subtitle=?,
		publisher=?,
		description=?,
		series_name=?,
		isbn_13=?,
		isbn_10=?,
		language=?,
		google_id=?,
		openlibrary_id=?,
		asin=?,
		page_count=?,
		goodreads_id=?,
		goodreads_rating=?,
		goodreads_review_count=?,
		douban_id=?,
		douban_rating=?,
		douban_review_count=?,
		external_url=?,
		published_date=?,
		series_number=?,
		series_total=?,
		age_rating=?,
		content_rating=?,
		narrator=?,
		title_locked=COALESCE(?, title_locked),
		authors_locked=COALESCE(?, authors_locked),
		categories_locked=COALESCE(?, categories_locked),
		tags_locked=COALESCE(?, tags_locked),
		cover_locked=COALESCE(?, cover_locked)
		WHERE book_id=?`,
		m.Title,
		nullIfBlank(m.Subtitle),
		nullIfBlank(m.Publisher),
		nullIfBlank(m.Description),
		nullIfBlank(m.SeriesName),
		nullIfBlank(m.Isbn13),
		nullIfBlank(m.Isbn10),
		nullIfBlank(m.Language),
		nullIfBlank(m.GoogleID),
		nullIfBlank(m.OpenlibraryID),
		nullIfBlank(m.Asin),
		m.PageCount,
		nullIfBlank(m.GoodreadsID),
		m.GoodreadsRating,
		m.GoodreadsReviews,
		nullIfBlank(m.DoubanID),
		m.DoubanRating,
		m.DoubanReviews,
		nullIfBlank(m.ExternalURL),
		nilablePtr(m.PublishedDate),
		m.SeriesNumber,
		m.SeriesTotal,
		m.AgeRating,
		nullIfBlank(m.ContentRating),
		nullIfBlank(m.Narrator),
		boolPtrSQL(m.TitleLocked),
		boolPtrSQL(m.AuthorsLocked),
		boolPtrSQL(m.CategoriesLocked),
		boolPtrSQL(m.TagsLocked),
		boolPtrSQL(m.CoverLocked),
		bookID)
	if err != nil {
		return err
	}
	if replaceLists {
		if m.Authors != nil {
			if err := s.replaceNames(ctx, bookID, m.Authors, "author", "book_metadata_author_mapping", "author_id"); err != nil {
				return err
			}
		}
		if m.Categories != nil {
			if err := s.replaceNames(ctx, bookID, m.Categories, "category", "book_metadata_category_mapping", "category_id"); err != nil {
				return err
			}
		}
		if m.Tags != nil {
			if err := s.replaceNames(ctx, bookID, m.Tags, "tag", "book_metadata_tag_mapping", "tag_id"); err != nil {
				return err
			}
		}
		if m.Moods != nil {
			if err := s.replaceNames(ctx, bookID, m.Moods, "mood", "book_metadata_mood_mapping", "mood_id"); err != nil {
				return err
			}
		}
	}
	_ = s.UpsertFTS(ctx, bookID)
	return nil
}

func (s *Store) replaceNames(ctx context.Context, bookID int64, names []string, table, mapTable, idCol string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+mapTable+` WHERE book_id=?`, bookID); err != nil {
		tx.Rollback()
		return err
	}
	if err := attachNames(ctx, tx, bookID, names, table, mapTable, idCol); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func nullIfBlank(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func boolPtrSQL(v *bool) any {
	if v == nil {
		return nil
	}
	if *v {
		return 1
	}
	return 0
}

// MetadataLocks loads lock flags for metaapply.
func (s *Store) MetadataLocks(ctx context.Context, bookID int64) (title, authors, categories, tags, cover, language, pageCount, seriesName, seriesNumber, subtitle, publisher, publishedDate, description bool, err error) {
	var t, a, c, tg, cv, lang, pc, sn, snum, sub, pub, pd, desc int
	err = s.DB.QueryRowContext(ctx, `SELECT title_locked, authors_locked, categories_locked, tags_locked, cover_locked,
		language_locked, page_count_locked, series_name_locked, series_number_locked, subtitle_locked, publisher_locked,
		published_date_locked, description_locked FROM book_metadata WHERE book_id=?`, bookID).
		Scan(&t, &a, &c, &tg, &cv, &lang, &pc, &sn, &snum, &sub, &pub, &pd, &desc)
	if err != nil {
		return
	}
	return t == 1, a == 1, c == 1, tg == 1, cv == 1, lang == 1, pc == 1, sn == 1, snum == 1, sub == 1, pub == 1, pd == 1, desc == 1, nil
}

func (s *Store) ListAuthors(ctx context.Context) ([]model.Author, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id, a.name, COALESCE(a.sort_name,''), COALESCE(a.description,''), COALESCE(a.asin,''), COALESCE(a.photo_locked,0), COUNT(m.book_id)
		FROM author a LEFT JOIN book_metadata_author_mapping m ON m.author_id=a.id GROUP BY a.id ORDER BY a.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Author
	for rows.Next() {
		var a model.Author
		if err := rows.Scan(&a.ID, &a.Name, &a.SortName, &a.Description, &a.Asin, &a.PhotoLocked, &a.BookCount); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if out == nil {
		out = []model.Author{}
	}
	return out, rows.Err()
}

func (s *Store) ListSeries(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT series_name, COUNT(*) FROM book_metadata WHERE series_name IS NOT NULL AND series_name <> '' GROUP BY series_name ORDER BY series_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"name": name, "bookCount": n})
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out, nil
}

func (s *Store) ListTags(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id, t.name, COUNT(m.book_id) FROM tag t LEFT JOIN book_metadata_tag_mapping m ON m.tag_id=t.id GROUP BY t.id ORDER BY t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id int64
		var name string
		var n int
		if err := rows.Scan(&id, &name, &n); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "name": name, "bookCount": n})
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out, nil
}

func (s *Store) ListCategories(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id, c.name, COUNT(m.book_id) FROM category c LEFT JOIN book_metadata_category_mapping m ON m.category_id=c.id GROUP BY c.id ORDER BY c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id int64
		var name string
		var n int
		if err := rows.Scan(&id, &name, &n); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "name": name, "bookCount": n})
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out, nil
}

func inClause(ids []int64) (string, []any) {
	parts := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		parts[i] = "?"
		args[i] = id
	}
	return strings.Join(parts, ","), args
}

func boolPtr(b bool) *bool { return &b }

func timePtr(t sql.NullString) *string {
	return formatTimePtr(t)
}

func formatTimePtr(t sql.NullString) *string {
	if !t.Valid || t.String == "" {
		return nil
	}
	s := formatTime(t.String)
	return &s
}

func dateOnly(s string) string {
	s = formatTime(s)
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func formatTime(s string) string {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.000",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, l := range layouts {
		if tm, err := time.Parse(l, s); err == nil {
			if l == "2006-01-02" {
				return tm.Format("2006-01-02")
			}
			return tm.UTC().Format(time.RFC3339)
		}
	}
	return s
}

func asJSON(s sql.NullString) any {
	if !s.Valid || s.String == "" {
		return nil
	}
	var v any
	if json.Unmarshal([]byte(s.String), &v) == nil {
		return v
	}
	return s.String
}

func nilable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// UpsertFTS rebuilds the FTS5 row for a book. Safe to call after any
// metadata or author/tag change.
func (s *Store) UpsertFTS(ctx context.Context, bookID int64) error {
	var title, subtitle, desc, series, isbn13, isbn10 sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT title, subtitle, description, series_name, isbn_13, isbn_10 FROM book_metadata WHERE book_id=?`, bookID).
		Scan(&title, &subtitle, &desc, &series, &isbn13, &isbn10)
	if err == sql.ErrNoRows {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM book_fts WHERE rowid=?`, bookID)
		return nil
	}
	if err != nil {
		return err
	}
	authors, _ := joinMapped(ctx, s, `SELECT a.name FROM book_metadata_author_mapping m JOIN author a ON a.id=m.author_id WHERE m.book_id=?`, bookID)
	tags, _ := joinMapped(ctx, s, `SELECT t.name FROM book_metadata_tag_mapping m JOIN tag t ON t.id=m.tag_id WHERE m.book_id=?`, bookID)
	isbn := strings.TrimSpace(isbn13.String + " " + isbn10.String)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM book_fts WHERE rowid=?`, bookID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO book_fts(rowid, title, subtitle, description, series_name, isbn, authors, tags)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		bookID, title.String, subtitle.String, desc.String, series.String, isbn, authors, tags); err != nil {
		return err
	}
	return tx.Commit()
}

func joinMapped(ctx context.Context, s *Store, q string, bookID int64) (string, error) {
	rows, err := s.DB.QueryContext(ctx, q, bookID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var parts []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return "", err
		}
		parts = append(parts, n)
	}
	return strings.Join(parts, " "), rows.Err()
}

// SearchFTS returns book IDs matching a user search string.
func (s *Store) SearchFTS(ctx context.Context, q string) ([]int64, error) {
	match := ftsQuery(q)
	if match == "" {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT rowid FROM book_fts WHERE book_fts MATCH ? ORDER BY rank`, match)
	if err != nil {
		// Fall back to LIKE if the MATCH syntax is rejected.
		like := "%" + q + "%"
		rows, err = s.DB.QueryContext(ctx, `SELECT rowid FROM book_fts WHERE title LIKE ? OR authors LIKE ? OR isbn LIKE ? OR description LIKE ?`, like, like, like, like)
		if err != nil {
			return nil, err
		}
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

func ftsQuery(q string) string {
	var terms []string
	for _, t := range strings.Fields(q) {
		t = strings.Trim(t, `"*`)
		if t == "" {
			continue
		}
		// Quote each token and allow prefix matches.
		t = strings.ReplaceAll(t, `"`, "")
		terms = append(terms, `"`+t+`"*`)
	}
	return strings.Join(terms, " ")
}

func nilablePtr(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	return *s
}

func nilablePtrVal(s *string) any {
	if s == nil {
		return ""
	}
	return *s
}

// GetBookFile returns a specific file belonging to bookID.
func (s *Store) GetBookFile(ctx context.Context, bookID, fileID int64) (*model.BookFile, error) {
	var f model.BookFile
	var sub, typ, arch, desc sql.NullString
	var size sql.NullInt64
	var added sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, book_id, file_name, file_path, file_sub_path, is_book, is_folder_based, book_type, archive_type, file_size_kb, extension, description, added_on
		FROM book_file WHERE book_id=? AND id=?`, bookID, fileID).Scan(
		&f.ID, &f.BookID, &f.FileName, &f.FilePath, &sub, &f.IsBook, &f.FolderBased, &typ, &arch, &size, &f.Extension, &desc, &added)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	f.FileSubPath = sub.String
	f.BookType = typ.String
	f.ArchiveType = arch.String
	f.Description = desc.String
	if size.Valid {
		f.FileSizeKb = &size.Int64
	}
	f.AddedOn = timePtr(added)
	return &f, nil
}

// AddBookFile attaches an additional file row to an existing book (alternative format).
func (s *Store) AddBookFile(ctx context.Context, bookID int64, in FileInsert) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO book_file (book_id, file_name, file_path, file_sub_path, is_book, is_folder_based, book_type, file_size_kb, extension, file_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		bookID, in.FileName, in.FilePath, emptyNil(in.FileSubPath), in.IsBook, in.FolderBased,
		in.BookType, in.FileSizeKb, in.Extension, emptyNil(in.FileHash))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return id, nil
}

// BookLibraryIDs maps book IDs to their library IDs.
func (s *Store) BookLibraryIDs(ctx context.Context, bookIDs []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(bookIDs) == 0 {
		return out, nil
	}
	in, args := inClause(bookIDs)
	rows, err := s.DB.QueryContext(ctx, `SELECT id, library_id FROM book WHERE id IN (`+in+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, lib int64
		if err := rows.Scan(&id, &lib); err != nil {
			return nil, err
		}
		out[id] = lib
	}
	return out, rows.Err()
}

// BookLibraryID returns the library for one book.
// SoftDeleteMissingFiles marks book files (and books left with no live book
// files) as deleted when their on-disk path is no longer present. Mirrors
// upstream's rescan deletion handling.
func (s *Store) SoftDeleteMissingFiles(ctx context.Context, libraryID int64, present map[string]bool) (int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT bf.id, bf.file_path, bf.book_id FROM book_file bf
		JOIN book b ON b.id=bf.book_id WHERE b.library_id=? AND b.deleted=0`, libraryID)
	if err != nil {
		return 0, err
	}
	type row struct {
		fileID, bookID int64
		path           string
	}
	var missing []row
	var liveBooks = map[int64]bool{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.fileID, &r.path, &r.bookID); err == nil {
			if present[r.path] {
				liveBooks[r.bookID] = true
			} else {
				missing = append(missing, r)
			}
		}
	}
	rows.Close()
	if len(missing) == 0 {
		return 0, nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// Collect distinct bookIDs affected by missing files so we never touch unrelated physical/fileless books.
	affectedSet := map[int64]bool{}
	var affectedIDs []int64
	for _, m := range missing {
		if _, err := tx.ExecContext(ctx, `DELETE FROM book_file WHERE id=?`, m.fileID); err != nil {
			return 0, err
		}
		if !affectedSet[m.bookID] {
			affectedSet[m.bookID] = true
			affectedIDs = append(affectedIDs, m.bookID)
		}
	}
	// Books with no remaining book files (among affected, non-physical books) are soft-deleted.
	var bookIDs []int64
	if len(affectedIDs) > 0 {
		affIn, affArgs := inClause(affectedIDs)
		qArgs := append([]any{libraryID}, affArgs...)
		brows, err := tx.QueryContext(ctx, `SELECT DISTINCT b.id FROM book b
			LEFT JOIN book_file bf ON bf.book_id=b.id AND bf.is_book=1
			WHERE b.library_id=? AND b.deleted=0 AND COALESCE(b.is_physical, 0)=0 AND b.id IN (`+affIn+`) AND bf.id IS NULL`, qArgs...)
		if err != nil {
			return 0, err
		}
		for brows.Next() {
			var id int64
			if brows.Scan(&id) == nil {
				bookIDs = append(bookIDs, id)
			}
		}
		brows.Close()
	}
	if len(bookIDs) > 0 {
		in, args := inClause(bookIDs)
		if _, err := tx.ExecContext(ctx, `UPDATE book SET deleted=1, deleted_at=datetime('now') WHERE id IN (`+in+`)`, args...); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(missing) + len(bookIDs), nil
}

func (s *Store) BookLibraryID(ctx context.Context, bookID int64) (int64, error) {
	var lib int64
	err := s.DB.QueryRowContext(ctx, `SELECT library_id FROM book WHERE id=?`, bookID).Scan(&lib)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return lib, err
}
