package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// StatsScope filters books for library/reading charts.
type StatsScope struct {
	UserID    int64
	Admin     bool
	LibraryID *int64
	Query     string
}

type StatsCount struct {
	Value any   `json:"value"`
	Books int64 `json:"books"`
}

type StatsDistribution struct {
	Rows    []StatsCount `json:"rows"`
	Other   *int64       `json:"other,omitempty"`
	Average *float64     `json:"average,omitempty"`
}

type StatsStatusCount struct {
	Status string `json:"status"`
	Books  int64  `json:"books"`
}

type StatsTopName struct {
	Name     string             `json:"name"`
	Books    int64              `json:"books"`
	Statuses []StatsStatusCount `json:"statuses"`
	Rating   *float64           `json:"rating"`
}

type StatsRows[T any] struct {
	Rows []T `json:"rows"`
}

func (s *Store) statsBookWhere(ctx context.Context, scope StatsScope) (string, []any, error) {
	where := []string{"b.deleted = 0"}
	args := []any{}
	if !scope.Admin {
		where = append(where, `b.library_id IN (SELECT library_id FROM user_library_mapping WHERE user_id=?)`)
		args = append(args, scope.UserID)
	}
	if scope.LibraryID != nil {
		where = append(where, "b.library_id = ?")
		args = append(args, *scope.LibraryID)
	}
	if q := strings.TrimSpace(scope.Query); q != "" {
		ids, err := s.SearchFTS(ctx, q)
		if err != nil {
			return "", nil, err
		}
		if len(ids) == 0 {
			return "1=0", nil, nil
		}
		in, inArgs := inClause(ids)
		where = append(where, "b.id IN ("+in+")")
		args = append(args, inArgs...)
	}
	return strings.Join(where, " AND "), args, nil
}

func (s *Store) StatsLibraryDistribution(ctx context.Context, scope StatsScope, dimension string) (StatsDistribution, error) {
	switch dimension {
	case "format":
		return s.statsFormats(ctx, scope)
	case "language":
		return s.statsLanguages(ctx, scope)
	case "metadata_score":
		return s.statsMetadataScores(ctx, scope)
	case "page_band":
		return s.statsPageBands(ctx, scope)
	case "publication_year":
		return s.statsPublicationYears(ctx, scope)
	default:
		return StatsDistribution{Rows: []StatsCount{}}, fmt.Errorf("unknown dimension %s", dimension)
	}
}

func (s *Store) StatsReadingDistribution(ctx context.Context, scope StatsScope, dimension string) (StatsDistribution, error) {
	switch dimension {
	case "status":
		return s.statsStatus(ctx, scope)
	case "rating":
		return s.statsPersonalRating(ctx, scope)
	case "stopped":
		return s.statsStopped(ctx, scope)
	default:
		return StatsDistribution{Rows: []StatsCount{}}, fmt.Errorf("unknown dimension %s", dimension)
	}
}

func (s *Store) statsFormats(ctx context.Context, scope StatsScope) (StatsDistribution, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsDistribution{}, err
	}
	q := `SELECT COALESCE(bf.book_type, 'UNKNOWN') AS fmt, COUNT(DISTINCT b.id)
		FROM book b
		LEFT JOIN book_file bf ON bf.book_id=b.id AND bf.is_book=1
		WHERE ` + where + ` AND (bf.id IS NOT NULL OR b.is_physical=0)
		GROUP BY fmt ORDER BY COUNT(DISTINCT b.id) DESC, fmt ASC`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return StatsDistribution{}, err
	}
	defer rows.Close()
	out := StatsDistribution{Rows: []StatsCount{}}
	for rows.Next() {
		var v sql.NullString
		var n int64
		if err := rows.Scan(&v, &n); err != nil {
			return StatsDistribution{}, err
		}
		var val any
		if v.Valid {
			val = v.String
		}
		out.Rows = append(out.Rows, StatsCount{Value: val, Books: n})
	}
	var physical int64
	err = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b WHERE `+where+` AND b.is_physical=1`, args...).Scan(&physical)
	if err != nil {
		return StatsDistribution{}, err
	}
	if physical > 0 {
		out.Rows = append(out.Rows, StatsCount{Value: "PHYSICAL", Books: physical})
		sort.Slice(out.Rows, func(i, j int) bool {
			if out.Rows[i].Books == out.Rows[j].Books {
				return fmt.Sprint(out.Rows[i].Value) < fmt.Sprint(out.Rows[j].Value)
			}
			return out.Rows[i].Books > out.Rows[j].Books
		})
	}
	return out, rows.Err()
}

func (s *Store) statsLanguages(ctx context.Context, scope StatsScope) (StatsDistribution, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsDistribution{}, err
	}
	q := `SELECT m.language, COUNT(*) FROM book b
		LEFT JOIN book_metadata m ON m.book_id=b.id
		WHERE ` + where + `
		GROUP BY m.language`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return StatsDistribution{}, err
	}
	defer rows.Close()
	type pair struct {
		key string
		n   int64
		nil bool
	}
	var named []pair
	var nullCount int64
	hasNull := false
	for rows.Next() {
		var lang sql.NullString
		var n int64
		if err := rows.Scan(&lang, &n); err != nil {
			return StatsDistribution{}, err
		}
		if !lang.Valid || strings.TrimSpace(lang.String) == "" {
			hasNull = true
			nullCount += n
			continue
		}
		named = append(named, pair{key: lang.String, n: n})
	}
	sort.Slice(named, func(i, j int) bool {
		if named[i].n == named[j].n {
			return named[i].key < named[j].key
		}
		return named[i].n > named[j].n
	})
	const shown = 6
	out := StatsDistribution{Rows: []StatsCount{}}
	for i, p := range named {
		if i >= shown {
			break
		}
		out.Rows = append(out.Rows, StatsCount{Value: p.key, Books: p.n})
	}
	if hasNull {
		out.Rows = append(out.Rows, StatsCount{Value: nil, Books: nullCount})
	}
	var other int64
	for i := shown; i < len(named); i++ {
		other += named[i].n
	}
	if other > 0 {
		out.Other = &other
	}
	return out, rows.Err()
}

func (s *Store) statsMetadataScores(ctx context.Context, scope StatsScope) (StatsDistribution, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsDistribution{}, err
	}
	q := `SELECT
		CASE
			WHEN b.metadata_match_score IS NULL OR b.metadata_match_score < 0 OR b.metadata_match_score > 100 THEN NULL
			WHEN b.metadata_match_score >= 90 THEN 'excellent'
			WHEN b.metadata_match_score >= 70 THEN 'good'
			WHEN b.metadata_match_score >= 50 THEN 'fair'
			WHEN b.metadata_match_score >= 25 THEN 'poor'
			ELSE 'very-poor'
		END AS band,
		COUNT(*),
		SUM(CASE WHEN b.metadata_match_score IS NOT NULL AND b.metadata_match_score BETWEEN 0 AND 100 THEN b.metadata_match_score ELSE 0 END)
		FROM book b WHERE ` + where + `
		GROUP BY band ORDER BY COUNT(*) DESC, band ASC`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return StatsDistribution{}, err
	}
	defer rows.Close()
	out := StatsDistribution{Rows: []StatsCount{}}
	var scored int64
	var total float64
	for rows.Next() {
		var band sql.NullString
		var n int64
		var sum float64
		if err := rows.Scan(&band, &n, &sum); err != nil {
			return StatsDistribution{}, err
		}
		var val any
		if band.Valid {
			val = band.String
			scored += n
			total += sum
		}
		out.Rows = append(out.Rows, StatsCount{Value: val, Books: n})
	}
	if scored > 0 {
		avg := total / float64(scored)
		out.Average = &avg
	}
	return out, rows.Err()
}

func (s *Store) statsPageBands(ctx context.Context, scope StatsScope) (StatsDistribution, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsDistribution{}, err
	}
	q := `SELECT
		CASE
			WHEN m.page_count IS NULL OR m.page_count <= 0 THEN NULL
			WHEN m.page_count <= 100 THEN 'up-to-100'
			WHEN m.page_count <= 200 THEN '101-to-200'
			WHEN m.page_count <= 300 THEN '201-to-300'
			WHEN m.page_count <= 500 THEN '301-to-500'
			WHEN m.page_count <= 750 THEN '501-to-750'
			WHEN m.page_count <= 1000 THEN '751-to-1000'
			ELSE 'over-1000'
		END AS band,
		COUNT(*)
		FROM book b
		LEFT JOIN book_metadata m ON m.book_id=b.id
		WHERE ` + where + ` AND m.page_count IS NOT NULL AND m.page_count > 0
		GROUP BY band ORDER BY COUNT(*) DESC, band ASC`
	return s.statsStringDist(ctx, q, args)
}

func (s *Store) statsPublicationYears(ctx context.Context, scope StatsScope) (StatsDistribution, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsDistribution{}, err
	}
	q := `SELECT CAST(substr(m.published_date, 1, 4) AS INTEGER) AS yr, COUNT(*)
		FROM book b
		LEFT JOIN book_metadata m ON m.book_id=b.id
		WHERE ` + where + ` AND m.published_date IS NOT NULL AND length(m.published_date) >= 4
			AND CAST(substr(m.published_date, 1, 4) AS INTEGER) > 0
		GROUP BY yr ORDER BY yr ASC`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return StatsDistribution{}, err
	}
	defer rows.Close()
	out := StatsDistribution{Rows: []StatsCount{}}
	for rows.Next() {
		var yr sql.NullInt64
		var n int64
		if err := rows.Scan(&yr, &n); err != nil {
			return StatsDistribution{}, err
		}
		var val any
		if yr.Valid {
			val = yr.Int64
		}
		out.Rows = append(out.Rows, StatsCount{Value: val, Books: n})
	}
	return out, rows.Err()
}

func (s *Store) statsStatus(ctx context.Context, scope StatsScope) (StatsDistribution, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsDistribution{}, err
	}
	q := `SELECT COALESCE(ubp.read_status, 'UNSET') AS st, COUNT(*)
		FROM book b
		LEFT JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE ` + where + `
		GROUP BY st ORDER BY COUNT(*) DESC, st ASC`
	args2 := append([]any{scope.UserID}, args...)
	return s.statsStringDist(ctx, q, args2)
}

func (s *Store) statsPersonalRating(ctx context.Context, scope StatsScope) (StatsDistribution, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsDistribution{}, err
	}
	q := `SELECT ubp.personal_rating, COUNT(*)
		FROM book b
		JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE ` + where + ` AND ubp.personal_rating IS NOT NULL
		GROUP BY ubp.personal_rating ORDER BY ubp.personal_rating ASC`
	args2 := append([]any{scope.UserID}, args...)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return StatsDistribution{}, err
	}
	defer rows.Close()
	out := StatsDistribution{Rows: []StatsCount{}}
	for rows.Next() {
		var rating int64
		var n int64
		if err := rows.Scan(&rating, &n); err != nil {
			return StatsDistribution{}, err
		}
		out.Rows = append(out.Rows, StatsCount{Value: rating, Books: n})
	}
	return out, rows.Err()
}

func (s *Store) statsStopped(ctx context.Context, scope StatsScope) (StatsDistribution, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsDistribution{}, err
	}
	// Exclude currently-reading statuses; bucket progress percent.
	q := `SELECT
		CASE
			WHEN COALESCE(ubp.read_status,'UNSET') = 'READ' OR COALESCE(ubp.progress_percent,0) >= 100 THEN 100
			WHEN COALESCE(ubp.progress_percent,0) <= 0 THEN 0
			WHEN COALESCE(ubp.progress_percent,0) < 1 THEN 1
			ELSE CAST(FLOOR(ubp.progress_percent) AS INTEGER)
		END AS bucket,
		COUNT(*)
		FROM book b
		LEFT JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE ` + where + ` AND COALESCE(ubp.read_status,'UNSET') NOT IN ('READING','RE_READING')
		GROUP BY bucket ORDER BY bucket ASC`
	args2 := append([]any{scope.UserID}, args...)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return StatsDistribution{}, err
	}
	defer rows.Close()
	out := StatsDistribution{Rows: []StatsCount{}}
	for rows.Next() {
		var bucket int64
		var n int64
		if err := rows.Scan(&bucket, &n); err != nil {
			return StatsDistribution{}, err
		}
		out.Rows = append(out.Rows, StatsCount{Value: bucket, Books: n})
	}
	return out, rows.Err()
}

func (s *Store) statsStringDist(ctx context.Context, q string, args []any) (StatsDistribution, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return StatsDistribution{}, err
	}
	defer rows.Close()
	out := StatsDistribution{Rows: []StatsCount{}}
	for rows.Next() {
		var v sql.NullString
		var n int64
		if err := rows.Scan(&v, &n); err != nil {
			return StatsDistribution{}, err
		}
		var val any
		if v.Valid {
			val = v.String
		}
		out.Rows = append(out.Rows, StatsCount{Value: val, Books: n})
	}
	return out, rows.Err()
}

var readStatuses = []string{
	"UNSET", "READ", "READING", "RE_READING", "PARTIALLY_READ", "PAUSED", "ABANDONED", "WONT_READ",
}

func (s *Store) StatsTop(ctx context.Context, scope StatsScope, kind, by string) (StatsRows[StatsTopName], error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsRows[StatsTopName]{Rows: []StatsTopName{}}, err
	}
	if by == "" {
		by = "books"
	}
	var nameExpr, fromJoin string
	switch kind {
	case "author":
		nameExpr = "a.name"
		fromJoin = `JOIN book_metadata_author_mapping am ON am.book_id=b.id
			JOIN author a ON a.id=am.author_id`
	case "genre":
		nameExpr = "c.name"
		fromJoin = `JOIN book_metadata_category_mapping cm ON cm.book_id=b.id
			JOIN category c ON c.id=cm.category_id`
	case "tag":
		nameExpr = "t.name"
		fromJoin = `JOIN book_metadata_tag_mapping tm ON tm.book_id=b.id
			JOIN tag t ON t.id=tm.tag_id`
	case "mood":
		nameExpr = "mo.name"
		fromJoin = `JOIN book_metadata_mood_mapping mm ON mm.book_id=b.id
			JOIN mood mo ON mo.id=mm.mood_id`
	case "series":
		nameExpr = "m.series_name"
		fromJoin = `JOIN book_metadata m ON m.book_id=b.id`
	case "publisher":
		nameExpr = "m.publisher"
		fromJoin = `JOIN book_metadata m ON m.book_id=b.id`
	default:
		return StatsRows[StatsTopName]{Rows: []StatsTopName{}}, fmt.Errorf("unknown kind %s", kind)
	}

	statusSelect := make([]string, 0, len(readStatuses))
	for _, st := range readStatuses {
		statusSelect = append(statusSelect, fmt.Sprintf(
			`SUM(CASE WHEN COALESCE(ubp.read_status,'UNSET')=%q THEN 1 ELSE 0 END) AS st_%s`, st, st))
	}
	having := ""
	order := "books DESC, name ASC"
	switch by {
	case "read":
		having = " HAVING read_count > 0"
		order = "read_count DESC, books DESC, name ASC"
	case "rating":
		having = " HAVING rated_count >= 2"
		order = "avg_rating DESC, rated_count DESC, name ASC"
	}

	q := fmt.Sprintf(`SELECT %s AS name,
		COUNT(DISTINCT b.id) AS books,
		SUM(CASE WHEN COALESCE(ubp.read_status,'UNSET')='READ' THEN 1 ELSE 0 END) AS read_count,
		AVG(CAST(ubp.personal_rating AS REAL)) AS avg_rating,
		SUM(CASE WHEN ubp.personal_rating IS NOT NULL THEN 1 ELSE 0 END) AS rated_count,
		%s
		FROM book b
		%s
		LEFT JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE %s AND %s IS NOT NULL AND TRIM(%s) <> ''
		GROUP BY name%s
		ORDER BY %s
		LIMIT 10`,
		nameExpr, strings.Join(statusSelect, ",\n\t\t"), fromJoin, where, nameExpr, nameExpr, having, order)

	args2 := append([]any{scope.UserID}, args...)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return StatsRows[StatsTopName]{}, err
	}
	defer rows.Close()
	out := StatsRows[StatsTopName]{Rows: []StatsTopName{}}
	for rows.Next() {
		var name string
		var books, readCount, ratedCount int64
		var avg sql.NullFloat64
		statusNs := make([]int64, len(readStatuses))
		dest := []any{&name, &books, &readCount, &avg, &ratedCount}
		for i := range statusNs {
			dest = append(dest, &statusNs[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return StatsRows[StatsTopName]{}, err
		}
		item := StatsTopName{Name: name, Books: books, Statuses: []StatsStatusCount{}}
		if avg.Valid {
			v := avg.Float64
			item.Rating = &v
		}
		type sc struct {
			st string
			n  int64
		}
		var sts []sc
		for i, st := range readStatuses {
			if statusNs[i] > 0 {
				sts = append(sts, sc{st, statusNs[i]})
			}
		}
		sort.Slice(sts, func(i, j int) bool {
			if sts[i].n == sts[j].n {
				return sts[i].st < sts[j].st
			}
			return sts[i].n > sts[j].n
		})
		for _, x := range sts {
			item.Statuses = append(item.Statuses, StatsStatusCount{Status: x.st, Books: x.n})
		}
		out.Rows = append(out.Rows, item)
	}
	return out, rows.Err()
}

// --- Reading charts (book-based + empty-safe session shapes) ---

type StatsLengthCell struct {
	Band   string `json:"band"`
	Rating int    `json:"rating"`
	Books  int64  `json:"books"`
}

func (s *Store) StatsLength(ctx context.Context, scope StatsScope) (StatsRows[StatsLengthCell], error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsRows[StatsLengthCell]{Rows: []StatsLengthCell{}}, err
	}
	q := `SELECT
		CASE
			WHEN m.page_count <= 100 THEN 'up-to-100'
			WHEN m.page_count <= 200 THEN '101-to-200'
			WHEN m.page_count <= 300 THEN '201-to-300'
			WHEN m.page_count <= 500 THEN '301-to-500'
			WHEN m.page_count <= 750 THEN '501-to-750'
			WHEN m.page_count <= 1000 THEN '751-to-1000'
			ELSE 'over-1000'
		END AS band,
		ubp.personal_rating,
		COUNT(*)
		FROM book b
		JOIN book_metadata m ON m.book_id=b.id
		JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE ` + where + ` AND m.page_count > 0 AND ubp.personal_rating IS NOT NULL
		GROUP BY band, ubp.personal_rating`
	args2 := append([]any{scope.UserID}, args...)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return StatsRows[StatsLengthCell]{}, err
	}
	defer rows.Close()
	out := StatsRows[StatsLengthCell]{Rows: []StatsLengthCell{}}
	for rows.Next() {
		var c StatsLengthCell
		if err := rows.Scan(&c.Band, &c.Rating, &c.Books); err != nil {
			return StatsRows[StatsLengthCell]{}, err
		}
		out.Rows = append(out.Rows, c)
	}
	return out, rows.Err()
}

type StatsComparisonCell struct {
	Outside int     `json:"outside"`
	Rating  int     `json:"rating"`
	Books   int64   `json:"books"`
	GapSum  float64 `json:"gapSum"`
}

func (s *Store) StatsComparison(ctx context.Context, scope StatsScope) (StatsRows[StatsComparisonCell], error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsRows[StatsComparisonCell]{Rows: []StatsComparisonCell{}}, err
	}
	// Average available outside ratings, then half-star bucket.
	q := `SELECT
		CAST(ROUND(
			(COALESCE(m.goodreads_rating,0)+COALESCE(m.amazon_rating,0)+COALESCE(m.hardcover_rating,0)+
			 COALESCE(m.audible_rating,0)+COALESCE(m.applebooks_rating,0)+COALESCE(m.lubimyczytac_rating,0)+COALESCE(m.ranobedb_rating,0))
			/ NULLIF(
			  (CASE WHEN m.goodreads_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.amazon_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.hardcover_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.audible_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.applebooks_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.lubimyczytac_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.ranobedb_rating IS NOT NULL THEN 1 ELSE 0 END), 0
			) * 2
		) AS INTEGER) AS outside_half,
		ubp.personal_rating,
		COUNT(*),
		SUM(ubp.personal_rating/2.0 - (
			(COALESCE(m.goodreads_rating,0)+COALESCE(m.amazon_rating,0)+COALESCE(m.hardcover_rating,0)+
			 COALESCE(m.audible_rating,0)+COALESCE(m.applebooks_rating,0)+COALESCE(m.lubimyczytac_rating,0)+COALESCE(m.ranobedb_rating,0))
			/ NULLIF(
			  (CASE WHEN m.goodreads_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.amazon_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.hardcover_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.audible_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.applebooks_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.lubimyczytac_rating IS NOT NULL THEN 1 ELSE 0 END)+
			  (CASE WHEN m.ranobedb_rating IS NOT NULL THEN 1 ELSE 0 END), 0
			)
		))
		FROM book b
		JOIN book_metadata m ON m.book_id=b.id
		JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE ` + where + ` AND ubp.personal_rating IS NOT NULL
		  AND (
			m.goodreads_rating IS NOT NULL OR m.amazon_rating IS NOT NULL OR m.hardcover_rating IS NOT NULL OR
			m.audible_rating IS NOT NULL OR m.applebooks_rating IS NOT NULL OR m.lubimyczytac_rating IS NOT NULL OR m.ranobedb_rating IS NOT NULL
		  )
		GROUP BY outside_half, ubp.personal_rating`
	args2 := append([]any{scope.UserID}, args...)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return StatsRows[StatsComparisonCell]{}, err
	}
	defer rows.Close()
	out := StatsRows[StatsComparisonCell]{Rows: []StatsComparisonCell{}}
	for rows.Next() {
		var c StatsComparisonCell
		if err := rows.Scan(&c.Outside, &c.Rating, &c.Books, &c.GapSum); err != nil {
			return StatsRows[StatsComparisonCell]{}, err
		}
		out.Rows = append(out.Rows, c)
	}
	return out, rows.Err()
}

type StatsDecadeCell struct {
	Decade int   `json:"decade"`
	Rating int   `json:"rating"`
	Books  int64 `json:"books"`
}

func (s *Store) StatsDecade(ctx context.Context, scope StatsScope) (StatsRows[StatsDecadeCell], error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsRows[StatsDecadeCell]{Rows: []StatsDecadeCell{}}, err
	}
	q := `SELECT (CAST(substr(m.published_date,1,4) AS INTEGER)/10)*10 AS decade,
		ubp.personal_rating, COUNT(*)
		FROM book b
		JOIN book_metadata m ON m.book_id=b.id
		JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE ` + where + ` AND ubp.personal_rating IS NOT NULL
		  AND m.published_date IS NOT NULL AND length(m.published_date)>=4
		  AND CAST(substr(m.published_date,1,4) AS INTEGER) >= 1900
		GROUP BY decade, ubp.personal_rating`
	args2 := append([]any{scope.UserID}, args...)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return StatsRows[StatsDecadeCell]{}, err
	}
	defer rows.Close()
	out := StatsRows[StatsDecadeCell]{Rows: []StatsDecadeCell{}}
	for rows.Next() {
		var c StatsDecadeCell
		if err := rows.Scan(&c.Decade, &c.Rating, &c.Books); err != nil {
			return StatsRows[StatsDecadeCell]{}, err
		}
		out.Rows = append(out.Rows, c)
	}
	return out, rows.Err()
}

type StatsYearFlow struct {
	Year  *int   `json:"year"`
	Group string `json:"group"`
	Books int64  `json:"books"`
}

type StatsRatingFlow struct {
	Group string  `json:"group"`
	Level *string `json:"level"`
	Books int64   `json:"books"`
}

type StatsBookFlow struct {
	ByYear   []StatsYearFlow   `json:"byYear"`
	ByRating []StatsRatingFlow `json:"byRating"`
}

func statusGroupExpr(col string) string {
	return fmt.Sprintf(`CASE
		WHEN %s='READ' THEN 'read'
		WHEN %s IN ('READING','RE_READING','PARTIALLY_READ') THEN 'reading'
		WHEN %s='PAUSED' THEN 'paused'
		WHEN %s IN ('ABANDONED','WONT_READ') THEN 'abandoned'
		ELSE 'unread' END`, col, col, col, col)
}

func (s *Store) StatsBookFlow(ctx context.Context, scope StatsScope) (StatsBookFlow, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsBookFlow{ByYear: []StatsYearFlow{}, ByRating: []StatsRatingFlow{}}, err
	}
	st := "COALESCE(ubp.read_status,'UNSET')"
	qYear := `SELECT CAST(substr(b.added_on,1,4) AS INTEGER) AS yr, ` + statusGroupExpr(st) + ` AS grp, COUNT(*)
		FROM book b
		LEFT JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE ` + where + `
		GROUP BY yr, grp`
	args2 := append([]any{scope.UserID}, args...)
	rows, err := s.DB.QueryContext(ctx, qYear, args2...)
	if err != nil {
		return StatsBookFlow{}, err
	}
	defer rows.Close()
	out := StatsBookFlow{ByYear: []StatsYearFlow{}, ByRating: []StatsRatingFlow{}}
	for rows.Next() {
		var yr sql.NullInt64
		var grp string
		var n int64
		if err := rows.Scan(&yr, &grp, &n); err != nil {
			return StatsBookFlow{}, err
		}
		item := StatsYearFlow{Group: grp, Books: n}
		if yr.Valid {
			y := int(yr.Int64)
			item.Year = &y
		}
		out.ByYear = append(out.ByYear, item)
	}
	qRating := `SELECT ` + statusGroupExpr(st) + ` AS grp,
		CASE
			WHEN ubp.personal_rating IS NULL THEN NULL
			WHEN ubp.personal_rating <= 4 THEN 'low'
			WHEN ubp.personal_rating <= 6 THEN 'mid'
			ELSE 'high'
		END AS level,
		COUNT(*)
		FROM book b
		LEFT JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE ` + where + `
		GROUP BY grp, level`
	rows2, err := s.DB.QueryContext(ctx, qRating, args2...)
	if err != nil {
		return StatsBookFlow{}, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var grp string
		var level sql.NullString
		var n int64
		if err := rows2.Scan(&grp, &level, &n); err != nil {
			return StatsBookFlow{}, err
		}
		item := StatsRatingFlow{Group: grp, Books: n}
		if level.Valid {
			l := level.String
			item.Level = &l
		}
		out.ByRating = append(out.ByRating, item)
	}
	return out, nil
}

type StatsActivityMonth struct {
	Month          string `json:"month"`
	Added          int64  `json:"added"`
	Finished       int64  `json:"finished"`
	FinishedPages  int64  `json:"finishedPages"`
	BacklogChange  int64  `json:"backlogChange"`
}

func (s *Store) StatsActivity(ctx context.Context, scope StatsScope) (StatsRows[StatsActivityMonth], error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsRows[StatsActivityMonth]{Rows: []StatsActivityMonth{}}, err
	}
	q := `SELECT substr(b.added_on,1,7) AS month, COUNT(*) FROM book b WHERE ` + where + ` AND b.added_on IS NOT NULL GROUP BY month`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return StatsRows[StatsActivityMonth]{}, err
	}
	defer rows.Close()
	months := map[string]*StatsActivityMonth{}
	order := []string{}
	for rows.Next() {
		var month string
		var n int64
		if err := rows.Scan(&month, &n); err != nil {
			return StatsRows[StatsActivityMonth]{}, err
		}
		if len(month) < 7 {
			continue
		}
		m := &StatsActivityMonth{Month: month, Added: n, BacklogChange: n}
		months[month] = m
		order = append(order, month)
	}
	q2 := `SELECT substr(COALESCE(ubp.date_finished, ubp.last_read_time),1,7) AS month, COUNT(*), COALESCE(SUM(m.page_count),0)
		FROM book b
		JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		LEFT JOIN book_metadata m ON m.book_id=b.id
		WHERE ` + where + ` AND (ubp.read_status='READ' OR ubp.date_finished IS NOT NULL)
		  AND COALESCE(ubp.date_finished, ubp.last_read_time) IS NOT NULL
		GROUP BY month`
	args2 := append([]any{scope.UserID}, args...)
	rows2, err := s.DB.QueryContext(ctx, q2, args2...)
	if err != nil {
		return StatsRows[StatsActivityMonth]{}, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var month string
		var n, pages int64
		if err := rows2.Scan(&month, &n, &pages); err != nil {
			return StatsRows[StatsActivityMonth]{}, err
		}
		if len(month) < 7 {
			continue
		}
		m, ok := months[month]
		if !ok {
			m = &StatsActivityMonth{Month: month}
			months[month] = m
			order = append(order, month)
		}
		m.Finished = n
		m.FinishedPages = pages
		m.BacklogChange -= n
	}
	sort.Strings(order)
	out := StatsRows[StatsActivityMonth]{Rows: []StatsActivityMonth{}}
	seen := map[string]bool{}
	for _, k := range order {
		if seen[k] {
			continue
		}
		seen[k] = true
		out.Rows = append(out.Rows, *months[k])
	}
	return out, nil
}

type SeriesBar struct {
	Series         string   `json:"series"`
	Books          int64    `json:"books"`
	Read           int64    `json:"read"`
	Reading        int64    `json:"reading"`
	PartiallyRead  int64    `json:"partiallyRead"`
	Paused         int64    `json:"paused"`
	Abandoned      int64    `json:"abandoned"`
	WontRead       int64    `json:"wontRead"`
	Unread         int64    `json:"unread"`
	Rating         *float64 `json:"rating"`
}

type SeriesSummary struct {
	Top               []SeriesBar `json:"top"`
	Total             int64       `json:"total"`
	AverageCompletion *float64    `json:"averageCompletion"`
	Measured          int64       `json:"measured"`
	Completed         int64       `json:"completed"`
	InProgress        int64       `json:"inProgress"`
	NotStarted        int64       `json:"notStarted"`
}

type SeriesRow struct {
	Series      string   `json:"series"`
	State       string   `json:"state"`
	Books       int64    `json:"books"`
	Read        int64    `json:"read"`
	Reading     int64    `json:"reading"`
	Intended    int64    `json:"intended"`
	Completion  *float64 `json:"completion"`
	Rating      *float64 `json:"rating"`
	NextUnread  *string  `json:"nextUnread"`
}

type SeriesPage struct {
	Rows     []SeriesRow `json:"rows"`
	Matching int64       `json:"matching"`
}

func (s *Store) seriesAgg(ctx context.Context, scope StatsScope) ([]SeriesBar, error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return nil, err
	}
	q := `SELECT m.series_name,
		COUNT(*) AS books,
		SUM(CASE WHEN COALESCE(ubp.read_status,'UNSET')='READ' THEN 1 ELSE 0 END) AS read_n,
		SUM(CASE WHEN COALESCE(ubp.read_status,'UNSET') IN ('READING','RE_READING') THEN 1 ELSE 0 END) AS reading_n,
		SUM(CASE WHEN COALESCE(ubp.read_status,'UNSET')='PARTIALLY_READ' THEN 1 ELSE 0 END) AS partial_n,
		SUM(CASE WHEN COALESCE(ubp.read_status,'UNSET')='PAUSED' THEN 1 ELSE 0 END) AS paused_n,
		SUM(CASE WHEN COALESCE(ubp.read_status,'UNSET')='ABANDONED' THEN 1 ELSE 0 END) AS abandoned_n,
		SUM(CASE WHEN COALESCE(ubp.read_status,'UNSET')='WONT_READ' THEN 1 ELSE 0 END) AS wont_n,
		SUM(CASE WHEN COALESCE(ubp.read_status,'UNSET') IN ('UNSET','') OR ubp.read_status IS NULL THEN 1 ELSE 0 END) AS unread_n,
		AVG(CAST(ubp.personal_rating AS REAL)) AS avg_rating
		FROM book b
		JOIN book_metadata m ON m.book_id=b.id
		LEFT JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=?
		WHERE ` + where + ` AND m.series_name IS NOT NULL AND TRIM(m.series_name) <> ''
		GROUP BY m.series_name
		ORDER BY books DESC, m.series_name ASC`
	args2 := append([]any{scope.UserID}, args...)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SeriesBar
	for rows.Next() {
		var b SeriesBar
		var avg sql.NullFloat64
		if err := rows.Scan(&b.Series, &b.Books, &b.Read, &b.Reading, &b.PartiallyRead, &b.Paused, &b.Abandoned, &b.WontRead, &b.Unread, &avg); err != nil {
			return nil, err
		}
		if avg.Valid {
			v := avg.Float64
			b.Rating = &v
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func seriesState(b SeriesBar) string {
	if b.Abandoned > 0 && b.Read+b.Reading+b.PartiallyRead+b.Paused == 0 {
		return "abandoned"
	}
	if b.Read == b.Books {
		return "completed"
	}
	if b.Read+b.Reading+b.PartiallyRead+b.Paused > 0 {
		if b.Paused > 0 && b.Reading+b.PartiallyRead == 0 {
			return "paused"
		}
		return "in-progress"
	}
	return "not-started"
}

func (s *Store) StatsSeriesSummary(ctx context.Context, scope StatsScope) (SeriesSummary, error) {
	bars, err := s.seriesAgg(ctx, scope)
	if err != nil {
		return SeriesSummary{Top: []SeriesBar{}}, err
	}
	out := SeriesSummary{Top: []SeriesBar{}, Total: int64(len(bars))}
	var completionSum float64
	for i, b := range bars {
		if i < 10 {
			out.Top = append(out.Top, b)
		}
		st := seriesState(b)
		switch st {
		case "completed":
			out.Completed++
		case "in-progress", "paused":
			out.InProgress++
		case "not-started":
			out.NotStarted++
		}
		if b.Books > 0 && (b.Read > 0 || b.Reading > 0 || b.PartiallyRead > 0 || b.Paused > 0 || b.Abandoned > 0) {
			out.Measured++
			completionSum += float64(b.Read) / float64(b.Books)
		}
	}
	if out.Measured > 0 {
		avg := completionSum / float64(out.Measured)
		out.AverageCompletion = &avg
	}
	return out, nil
}

func (s *Store) StatsSeriesPage(ctx context.Context, scope StatsScope, search, state, sortBy string, page int) (SeriesPage, error) {
	bars, err := s.seriesAgg(ctx, scope)
	if err != nil {
		return SeriesPage{Rows: []SeriesRow{}}, err
	}
	search = strings.ToLower(strings.TrimSpace(search))
	var filtered []SeriesBar
	for _, b := range bars {
		if search != "" && !strings.Contains(strings.ToLower(b.Series), search) {
			continue
		}
		st := seriesState(b)
		if state != "" && state != "all" && st != state {
			continue
		}
		filtered = append(filtered, b)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		a, b := filtered[i], filtered[j]
		switch sortBy {
		case "rating":
			ar, br := -1.0, -1.0
			if a.Rating != nil {
				ar = *a.Rating
			}
			if b.Rating != nil {
				br = *b.Rating
			}
			if ar == br {
				return a.Series < b.Series
			}
			return ar > br
		case "books":
			if a.Books == b.Books {
				return a.Series < b.Series
			}
			return a.Books > b.Books
		case "name":
			return a.Series < b.Series
		default: // progress
			ap, bp := float64(a.Read)/float64(max64(a.Books, 1)), float64(b.Read)/float64(max64(b.Books, 1))
			if ap == bp {
				return a.Series < b.Series
			}
			return ap > bp
		}
	})
	const pageSize = 25
	if page < 0 {
		page = 0
	}
	start := page * pageSize
	out := SeriesPage{Rows: []SeriesRow{}, Matching: int64(len(filtered))}
	if start >= len(filtered) {
		return out, nil
	}
	end := start + pageSize
	if end > len(filtered) {
		end = len(filtered)
	}
	for _, b := range filtered[start:end] {
		row := SeriesRow{
			Series: b.Series, State: seriesState(b), Books: b.Books, Read: b.Read,
			Reading: b.Reading + b.PartiallyRead, Intended: b.Books - b.WontRead - b.Abandoned, Rating: b.Rating,
		}
		if b.Books > 0 {
			c := float64(b.Read) / float64(b.Books)
			row.Completion = &c
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

type ProfileRow struct {
	Profile string `json:"profile"`
	Trait   string `json:"trait"`
	Score   int    `json:"score"`
}

func (s *Store) StatsProfile(ctx context.Context, scope StatsScope) (StatsRows[ProfileRow], error) {
	// Lightweight placeholder profile from available aggregates so the card renders.
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsRows[ProfileRow]{Rows: []ProfileRow{}}, err
	}
	var total, rated, finished int64
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b WHERE `+where, args...).Scan(&total)
	args2 := append([]any{scope.UserID}, args...)
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=? WHERE `+where+` AND ubp.personal_rating IS NOT NULL`, args2...).Scan(&rated)
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM book b JOIN user_book_progress ubp ON ubp.book_id=b.id AND ubp.user_id=? WHERE `+where+` AND COALESCE(ubp.read_status,'')='READ'`, args2...).Scan(&finished)
	score := func(n, d int64) int {
		if d == 0 {
			return 0
		}
		v := int(n * 100 / d)
		if v > 100 {
			return 100
		}
		return v
	}
	return StatsRows[ProfileRow]{Rows: []ProfileRow{
		{Profile: "dna", Trait: "completion", Score: score(finished, total)},
		{Profile: "dna", Trait: "rating-coverage", Score: score(rated, total)},
		{Profile: "habits", Trait: "finish-rate", Score: score(finished, max64(finished+rated, 1))},
	}}, nil
}

// Session-based endpoints: return correct empty shapes when no sessions.

type StatsSlot struct {
	Weekday int   `json:"weekday"`
	Hour    int   `json:"hour"`
	Seconds int64 `json:"seconds"`
}

type StatsSlots struct {
	Rows []StatsSlot `json:"rows"`
	Days []int64     `json:"days"`
}

func (s *Store) StatsSlots(ctx context.Context, scope StatsScope, period string) (StatsSlots, error) {
	out := StatsSlots{Rows: []StatsSlot{}, Days: []int64{0, 0, 0, 0, 0, 0, 0}}
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return out, err
	}
	q := `SELECT CAST(strftime('%w', rs.started_at) AS INTEGER) AS wd,
		CAST(strftime('%H', rs.started_at) AS INTEGER) AS hr,
		SUM(COALESCE(rs.duration_seconds,0))
		FROM reading_sessions rs
		JOIN book b ON b.id=rs.book_id
		WHERE rs.user_id=? AND ` + where
	args2 := append([]any{scope.UserID}, args...)
	if period != "" && period != "all" {
		if len(period) == 4 {
			q += ` AND substr(rs.started_at,1,4)=?`
			args2 = append(args2, period)
		} else if len(period) >= 7 {
			q += ` AND substr(rs.started_at,1,7)=?`
			args2 = append(args2, period[:7])
		}
	}
	q += ` GROUP BY wd, hr`
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var sl StatsSlot
		if err := rows.Scan(&sl.Weekday, &sl.Hour, &sl.Seconds); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, sl)
		if sl.Weekday >= 0 && sl.Weekday < 7 {
			out.Days[sl.Weekday]++
		}
	}
	return out, rows.Err()
}

type StatsDayCount struct {
	Day      string `json:"day"`
	Sessions int64  `json:"sessions"`
}

type StatsStreaks struct {
	Current     int `json:"current"`
	Longest     int `json:"longest"`
	ReadingDays int `json:"readingDays"`
}

type StatsDays struct {
	Rows    []StatsDayCount `json:"rows"`
	Streaks StatsStreaks    `json:"streaks"`
}

func (s *Store) StatsDays(ctx context.Context, scope StatsScope, year string) (StatsDays, error) {
	out := StatsDays{Rows: []StatsDayCount{}, Streaks: StatsStreaks{}}
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return out, err
	}
	q := `SELECT substr(rs.started_at,1,10) AS day, COUNT(*)
		FROM reading_sessions rs
		JOIN book b ON b.id=rs.book_id
		WHERE rs.user_id=? AND ` + where + ` AND substr(rs.started_at,1,4)=?
		GROUP BY day ORDER BY day ASC`
	args2 := append([]any{scope.UserID}, args...)
	args2 = append(args2, year)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var days []string
	for rows.Next() {
		var d StatsDayCount
		if err := rows.Scan(&d.Day, &d.Sessions); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, d)
		days = append(days, d.Day)
	}
	out.Streaks = computeStreaks(days)
	return out, rows.Err()
}

func computeStreaks(days []string) StatsStreaks {
	st := StatsStreaks{ReadingDays: len(days)}
	if len(days) == 0 {
		return st
	}
	longest, cur := 1, 1
	for i := 1; i < len(days); i++ {
		prev, _ := parseYMD(days[i-1])
		now, _ := parseYMD(days[i])
		if now == prev+1 {
			cur++
		} else {
			if cur > longest {
				longest = cur
			}
			cur = 1
		}
	}
	if cur > longest {
		longest = cur
	}
	st.Longest = longest
	st.Current = cur
	return st
}

func parseYMD(s string) (int, error) {
	if len(s) < 10 {
		return 0, fmt.Errorf("bad date")
	}
	y, _ := strconv.Atoi(s[0:4])
	m, _ := strconv.Atoi(s[5:7])
	d, _ := strconv.Atoi(s[8:10])
	return y*10000 + m*100 + d, nil
}

type StatsGenreTime struct {
	Genre   string `json:"genre"`
	Seconds int64  `json:"seconds"`
}

func (s *Store) StatsGenres(ctx context.Context, scope StatsScope) (StatsRows[StatsGenreTime], error) {
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return StatsRows[StatsGenreTime]{Rows: []StatsGenreTime{}}, err
	}
	q := `SELECT c.name, SUM(COALESCE(rs.duration_seconds,0)) AS secs
		FROM reading_sessions rs
		JOIN book b ON b.id=rs.book_id
		JOIN book_metadata_category_mapping cm ON cm.book_id=b.id
		JOIN category c ON c.id=cm.category_id
		WHERE rs.user_id=? AND ` + where + `
		GROUP BY c.name ORDER BY secs DESC, c.name ASC LIMIT 20`
	args2 := append([]any{scope.UserID}, args...)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return StatsRows[StatsGenreTime]{}, err
	}
	defer rows.Close()
	out := StatsRows[StatsGenreTime]{Rows: []StatsGenreTime{}}
	for rows.Next() {
		var g StatsGenreTime
		if err := rows.Scan(&g.Genre, &g.Seconds); err != nil {
			return StatsRows[StatsGenreTime]{}, err
		}
		out.Rows = append(out.Rows, g)
	}
	return out, rows.Err()
}

type StatsWeekSession struct {
	BookID int64  `json:"bookId"`
	Title  string `json:"title"`
	Format string `json:"format"`
	Start  string `json:"start"`
	End    string `json:"end"`
}

type StatsWeek struct {
	Rows      []StatsWeekSession `json:"rows"`
	Truncated bool               `json:"truncated"`
}

func (s *Store) StatsWeek(ctx context.Context, scope StatsScope, week string) (StatsWeek, error) {
	out := StatsWeek{Rows: []StatsWeekSession{}, Truncated: false}
	// week format YYYY-Www — approximate with ISO week via strftime('%Y-W%W') is not exact; filter by year+week number.
	if len(week) < 8 {
		return out, nil
	}
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return out, err
	}
	year := week[0:4]
	wn := week[6:]
	q := `SELECT rs.book_id, COALESCE(m.title,''), COALESCE(bf.book_type,'EPUB'), rs.started_at, COALESCE(rs.ended_at, rs.started_at)
		FROM reading_sessions rs
		JOIN book b ON b.id=rs.book_id
		LEFT JOIN book_metadata m ON m.book_id=b.id
		LEFT JOIN book_file bf ON bf.book_id=b.id AND bf.is_book=1
		WHERE rs.user_id=? AND ` + where + `
		  AND substr(rs.started_at,1,4)=?
		  AND printf('%02d', CAST(strftime('%W', rs.started_at) AS INTEGER))=?
		ORDER BY rs.started_at ASC LIMIT 501`
	args2 := append([]any{scope.UserID}, args...)
	args2 = append(args2, year, wn)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var sess StatsWeekSession
		if err := rows.Scan(&sess.BookID, &sess.Title, &sess.Format, &sess.Start, &sess.End); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, sess)
	}
	if len(out.Rows) > 500 {
		out.Rows = out.Rows[:500]
		out.Truncated = true
	}
	return out, rows.Err()
}

type StatsFinishedBook struct {
	Title string `json:"title"`
	Days  int64  `json:"days"`
}

type StatsFinishCount struct {
	Band   string              `json:"band"`
	Books  int64               `json:"books"`
	Titles []StatsFinishedBook `json:"titles"`
}

type StatsFinishTimes struct {
	Rows     []StatsFinishCount  `json:"rows"`
	Median   *float64            `json:"median"`
	Quickest *StatsFinishedBook  `json:"quickest"`
	Longest  *StatsFinishedBook  `json:"longest"`
}

func (s *Store) StatsDaysToFinish(ctx context.Context, scope StatsScope, year string) (StatsFinishTimes, error) {
	out := StatsFinishTimes{Rows: []StatsFinishCount{}}
	where, args, err := s.statsBookWhere(ctx, scope)
	if err != nil {
		return out, err
	}
	q := `SELECT COALESCE(m.title,''),
		CAST(julianday(ubp.date_finished) - julianday(MIN(rs.started_at)) AS INTEGER) AS days
		FROM user_book_progress ubp
		JOIN book b ON b.id=ubp.book_id
		LEFT JOIN book_metadata m ON m.book_id=b.id
		JOIN reading_sessions rs ON rs.book_id=b.id AND rs.user_id=ubp.user_id
		WHERE ubp.user_id=? AND ` + where + `
		  AND ubp.date_finished IS NOT NULL
		  AND substr(ubp.date_finished,1,4)=?
		GROUP BY b.id
		HAVING days IS NOT NULL AND days >= 0`
	args2 := append([]any{scope.UserID}, args...)
	args2 = append(args2, year)
	rows, err := s.DB.QueryContext(ctx, q, args2...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	type fb struct {
		title string
		days  int64
	}
	var all []fb
	for rows.Next() {
		var t string
		var d int64
		if err := rows.Scan(&t, &d); err != nil {
			return out, err
		}
		all = append(all, fb{t, d})
	}
	if len(all) == 0 {
		return out, nil
	}
	sort.Slice(all, func(i, j int) bool { return all[i].days < all[j].days })
	bands := []struct {
		id string
		lo int64
		hi int64
	}{
		{"under-a-week", 0, 6},
		{"1-to-2-weeks", 7, 13},
		{"2-to-4-weeks", 14, 27},
		{"1-to-2-months", 28, 59},
		{"2-to-3-months", 60, 89},
		{"3-months-or-more", 90, 1 << 30},
	}
	bandMap := map[string]*StatsFinishCount{}
	for _, b := range bands {
		bandMap[b.id] = &StatsFinishCount{Band: b.id, Titles: []StatsFinishedBook{}}
	}
	for _, item := range all {
		for _, b := range bands {
			if item.days >= b.lo && item.days <= b.hi {
				c := bandMap[b.id]
				c.Books++
				if len(c.Titles) < 5 {
					c.Titles = append(c.Titles, StatsFinishedBook{Title: item.title, Days: item.days})
				}
				break
			}
		}
	}
	for _, b := range bands {
		c := bandMap[b.id]
		if c.Books > 0 {
			out.Rows = append(out.Rows, *c)
		}
	}
	mid := all[len(all)/2]
	med := float64(mid.days)
	out.Median = &med
	qck := StatsFinishedBook{Title: all[0].title, Days: all[0].days}
	lng := StatsFinishedBook{Title: all[len(all)-1].title, Days: all[len(all)-1].days}
	out.Quickest = &qck
	out.Longest = &lng
	return out, nil
}
