package store

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strings"
	"time"
)

// User-stats analytics over reading_sessions / user_book_progress, mirroring
// the upstream ReadingSessionService statistics. All date/time grouping is done
// in the server local timezone (time.Local), like the JVM default zone upstream.

func parseSessionTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05", time.RFC3339, "2006-01-02 15:04:05.999999999Z07:00"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t
		}
	}
	return time.Time{}
}

func localDate(t time.Time) time.Time {
	l := t.In(time.Local)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.Local)
}

type sessionRow struct {
	BookID        int64
	BookType      string
	StartedAt     time.Time
	EndedAt       time.Time
	CreatedAt     time.Time
	Duration      int64
	StartProgress *float64
	EndProgress   *float64
	ProgressDelta *float64
}

// fetchSessions loads sessions for a user, optionally filtered by listening
// (book_type = AUDIOBOOK) vs reading, and an optional [start,end) window on
// started_at. pass start/end as zero time to skip.
func (s *Store) fetchSessions(ctx context.Context, userID int64, listening *bool, start, end time.Time, limit int) ([]sessionRow, error) {
	q := `SELECT book_id, COALESCE(book_type,''), started_at, COALESCE(ended_at,''), COALESCE(created_at, started_at),
		COALESCE(duration_seconds,0), start_progress, end_progress, progress_delta
		FROM reading_sessions WHERE user_id=?`
	args := []any{userID}
	if listening != nil {
		if *listening {
			q += ` AND COALESCE(book_type,'')='AUDIOBOOK'`
		} else {
			q += ` AND COALESCE(book_type,'')!='AUDIOBOOK'`
		}
	}
	if !start.IsZero() {
		q += ` AND started_at >= ?`
		args = append(args, start.UTC().Format("2006-01-02 15:04:05"))
	}
	if !end.IsZero() {
		q += ` AND started_at < ?`
		args = append(args, end.UTC().Format("2006-01-02 15:04:05"))
	}
	q += ` ORDER BY started_at ASC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sessionRow
	for rows.Next() {
		var r sessionRow
		var started, ended, created string
		var dur int64
		var sp, ep, pd sql.NullFloat64
		if err := rows.Scan(&r.BookID, &r.BookType, &started, &ended, &created, &dur, &sp, &ep, &pd); err != nil {
			return nil, err
		}
		r.StartedAt = parseSessionTime(started)
		r.EndedAt = parseSessionTime(ended)
		r.CreatedAt = parseSessionTime(created)
		r.Duration = dur
		if sp.Valid {
			r.StartProgress = &sp.Float64
		}
		if ep.Valid {
			r.EndProgress = &ep.Float64
		}
		if pd.Valid {
			r.ProgressDelta = &pd.Float64
		}
		out = append(out, r)
	}
	if out == nil {
		out = []sessionRow{}
	}
	return out, rows.Err()
}

func yearBounds(year int) (time.Time, time.Time) {
	start := time.Date(year, 1, 1, 0, 0, 0, 0, time.Local)
	return start, start.AddDate(1, 0, 0)
}

func monthBounds(year, month int) (time.Time, time.Time) {
	start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.Local)
	return start, start.AddDate(0, 1, 0)
}

// --- DTOs ---

type HeatmapDay struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

type ListeningHeatmapDay struct {
	Date            string `json:"date"`
	Sessions        int64  `json:"sessions"`
	DurationMinutes int64  `json:"durationMinutes"`
}

type TimelineEntry struct {
	BookID               int64   `json:"bookId"`
	BookTitle            string  `json:"bookTitle"`
	BookType             string  `json:"bookType"`
	StartDate            string  `json:"startDate"`
	EndDate              string  `json:"endDate"`
	TotalSessions        int64   `json:"totalSessions"`
	TotalDurationSeconds int64   `json:"totalDurationSeconds"`
}

type SpeedPoint struct {
	Date                 string  `json:"date"`
	AvgProgressPerMinute float64 `json:"avgProgressPerMinute"`
	TotalSessions        int     `json:"totalSessions"`
}

type PeakHours struct {
	HourOfDay            int   `json:"hourOfDay"`
	SessionCount         int64 `json:"sessionCount"`
	TotalDurationSeconds int64 `json:"totalDurationSeconds"`
}

type FavoriteDay struct {
	DayOfWeek            int    `json:"dayOfWeek"`
	DayName              string `json:"dayName"`
	SessionCount         int64  `json:"sessionCount"`
	TotalDurationSeconds int64  `json:"totalDurationSeconds"`
}

type GenreStat struct {
	Genre                 string  `json:"genre"`
	BookCount             int64   `json:"bookCount"`
	TotalSessions         int64   `json:"totalSessions"`
	TotalDurationSeconds  int64   `json:"totalDurationSeconds"`
	AverageSessionsPerBook float64 `json:"averageSessionsPerBook"`
}

type CompletionTimeline struct {
	Year             int            `json:"year"`
	Month            int            `json:"month"`
	TotalBooks       int64          `json:"totalBooks"`
	StatusBreakdown  map[string]int64 `json:"statusBreakdown"`
	FinishedBooks    int64          `json:"finishedBooks"`
	CompletionRate   float64        `json:"completionRate"`
}

type BookCompletionHeatmap struct {
	Year  int   `json:"year"`
	Month int   `json:"month"`
	Count int64 `json:"count"`
}

type PageTurnerScore struct {
	BookID                   int64    `json:"bookId"`
	BookTitle                string   `json:"bookTitle"`
	Categories               []string `json:"categories"`
	PageCount                int      `json:"pageCount"`
	PersonalRating           int      `json:"personalRating"`
	GripScore                int      `json:"gripScore"`
	TotalSessions            int64    `json:"totalSessions"`
	AvgSessionDurationSeconds float64 `json:"avgSessionDurationSeconds"`
	SessionAcceleration      float64  `json:"sessionAcceleration"`
	GapReduction             float64  `json:"gapReduction"`
	FinishBurst              bool     `json:"finishBurst"`
}

type CompletionRacePoint struct {
	BookID       int64   `json:"bookId"`
	BookTitle    string  `json:"bookTitle"`
	SessionDate  string  `json:"sessionDate"`
	EndProgress  float64 `json:"endProgress"`
}

type RatingBucket struct {
	Rating int   `json:"rating"`
	Count  int64 `json:"count"`
}

type StatusBucket struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type ProgressBucket struct {
	Range string `json:"range"`
	Min   int    `json:"min"`
	Max   int    `json:"max"`
	Count int64  `json:"count"`
}

type BookDistributions struct {
	RatingDistribution   []RatingBucket   `json:"ratingDistribution"`
	StatusDistribution   []StatusBucket   `json:"statusDistribution"`
	ProgressDistribution []ProgressBucket `json:"progressDistribution"`
}

type SessionScatter struct {
	HourOfDay       float64 `json:"hourOfDay"`
	DurationMinutes float64 `json:"durationMinutes"`
	DayOfWeek       int     `json:"dayOfWeek"`
}

type StreakDay struct {
	Date   string `json:"date"`
	Active bool   `json:"active"`
}

type Streak struct {
	CurrentStreak   int         `json:"currentStreak"`
	LongestStreak   int         `json:"longestStreak"`
	TotalReadingDays int        `json:"totalReadingDays"`
	Last52Weeks     []StreakDay `json:"last52Weeks"`
}

type BookTimeline struct {
	BookID               int64   `json:"bookId"`
	Title                string  `json:"title"`
	PageCount            int     `json:"pageCount"`
	FirstSessionDate     string  `json:"firstSessionDate"`
	LastSessionDate      string  `json:"lastSessionDate"`
	TotalSessions        int     `json:"totalSessions"`
	TotalDurationSeconds int64   `json:"totalDurationSeconds"`
	MaxProgress          float64 `json:"maxProgress"`
	ReadStatus           string  `json:"readStatus"`
}

type WeeklyTrend struct {
	Year                 int   `json:"year"`
	Week                 int   `json:"week"`
	TotalDurationSeconds int64 `json:"totalDurationSeconds"`
	Sessions             int64 `json:"sessions"`
}

type AudiobookCompletionEntry struct {
	BookID                  int64   `json:"bookId"`
	Title                   string  `json:"title"`
	ProgressPercent         float64 `json:"progressPercent"`
	TotalDurationSeconds    int64   `json:"totalDurationSeconds"`
	ListenedDurationSeconds int64   `json:"listenedDurationSeconds"`
}

type ListeningCompletion struct {
	TotalAudiobooks int                      `json:"totalAudiobooks"`
	Completed       int                      `json:"completed"`
	InProgressCount int                      `json:"inProgressCount"`
	InProgress      []AudiobookCompletionEntry `json:"inProgress"`
}

type MonthlyPace struct {
	Year                 int   `json:"year"`
	Month                int   `json:"month"`
	BooksCompleted       int64 `json:"booksCompleted"`
	TotalListeningSeconds int64 `json:"totalListeningSeconds"`
}

type FinishFunnel struct {
	TotalStarted int `json:"totalStarted"`
	Reached25    int `json:"reached25"`
	Reached50    int `json:"reached50"`
	Reached75    int `json:"reached75"`
	Completed    int `json:"completed"`
}

type ListeningAuthor struct {
	Author               string `json:"author"`
	BookCount            int64  `json:"bookCount"`
	TotalSessions        int64  `json:"totalSessions"`
	TotalDurationSeconds int64  `json:"totalDurationSeconds"`
}

type LongestAudiobook struct {
	BookID                  int64   `json:"bookId"`
	Title                   string  `json:"title"`
	TotalDurationSeconds    int64   `json:"totalDurationSeconds"`
	ListenedDurationSeconds int64   `json:"listenedDurationSeconds"`
	ProgressPercent         float64 `json:"progressPercent"`
}

// bookTitle resolves a book title: metadata title, else first file name, else "Unknown Book".
func (s *Store) bookTitle(ctx context.Context, bookID int64) string {
	var title sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT title FROM book_metadata WHERE book_id=?`, bookID).Scan(&title); err == nil && title.Valid && strings.TrimSpace(title.String) != "" {
		return title.String
	}
	var fn sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT file_name FROM book_file WHERE book_id=? ORDER BY id LIMIT 1`, bookID).Scan(&fn); err == nil && fn.Valid && fn.String != "" {
		return fn.String
	}
	return "Unknown Book"
}

// --- Statistics ---

func (s *Store) UserStatsHeatmap(ctx context.Context, userID int64, year, month int, allTime bool) ([]HeatmapDay, error) {
	var start, end time.Time
	if allTime {
		// no bounds
	} else if month > 0 {
		start, end = monthBounds(year, month)
	} else {
		start, end = yearBounds(year)
	}
	reading := false
	sessions, err := s.fetchSessions(ctx, userID, &reading, start, end, 0)
	if err != nil {
		return nil, err
	}
	counts := map[string]int64{}
	for _, rs := range sessions {
		if rs.StartedAt.IsZero() {
			continue
		}
		d := localDate(rs.StartedAt).Format("2006-01-02")
		counts[d]++
	}
	out := make([]HeatmapDay, 0, len(counts))
	for d, c := range counts {
		out = append(out, HeatmapDay{Date: d, Count: c})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func (s *Store) UserStatsTimelineWeek(ctx context.Context, userID int64, year, week int) ([]TimelineEntry, error) {
	// ISO week: find the Monday of the given ISO week.
	jan4 := time.Date(year, 1, 4, 0, 0, 0, 0, time.UTC)
	isoYear, isoWeek := jan4.ISOWeek()
	_ = isoWeek
	// Monday of week 1 of isoYear
	week1Monday := jan4.AddDate(0, 0, -int(jan4.Weekday())+1)
	if jan4.Weekday() == time.Sunday {
		week1Monday = jan4.AddDate(0, 0, 1)
	}
	_ = isoYear
	monday := week1Monday.AddDate(0, 0, (week-1)*7)
	start := time.Date(monday.Year(), monday.Month(), monday.Day(), 0, 0, 0, 0, time.Local)
	end := start.AddDate(0, 0, 7)
	reading := false
	sessions, err := s.fetchSessions(ctx, userID, &reading, start, end, 0)
	if err != nil {
		return nil, err
	}
	out := make([]TimelineEntry, 0, len(sessions))
	for _, rs := range sessions {
		out = append(out, TimelineEntry{
			BookID:               rs.BookID,
			BookTitle:            s.bookTitle(ctx, rs.BookID),
			BookType:             rs.BookType,
			StartDate:            rs.StartedAt.In(time.Local).Format("2006-01-02T15:04:05"),
			EndDate:              rs.EndedAt.In(time.Local).Format("2006-01-02T15:04:05"),
			TotalSessions:        1,
			TotalDurationSeconds: rs.Duration,
		})
	}
	return out, nil
}

func (s *Store) UserStatsSpeed(ctx context.Context, userID int64, year int) ([]SpeedPoint, error) {
	start, end := yearBounds(year)
	// speed groups by created_at date (record creation day), not session day
	q := `SELECT COALESCE(created_at, started_at), duration_seconds, progress_delta
		FROM reading_sessions WHERE user_id=? AND COALESCE(book_type,'')!='AUDIOBOOK'
		AND duration_seconds>0 AND progress_delta>0
		AND COALESCE(created_at, started_at) >= ? AND COALESCE(created_at, started_at) < ?`
	args := []any{userID, start.UTC().Format("2006-01-02 15:04:05"), end.UTC().Format("2006-01-02 15:04:05")}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type agg struct {
		sum   float64
		count int
	}
	byDate := map[string]*agg{}
	for rows.Next() {
		var created string
		var dur int64
		var pd float64
		if err := rows.Scan(&created, &dur, &pd); err != nil {
			return nil, err
		}
		t := parseSessionTime(created)
		if t.IsZero() {
			continue
		}
		d := localDate(t).Format("2006-01-02")
		a := byDate[d]
		if a == nil {
			a = &agg{}
			byDate[d] = a
		}
		a.sum += pd / (float64(dur) / 60.0)
		a.count++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]SpeedPoint, 0, len(byDate))
	for d, a := range byDate {
		out = append(out, SpeedPoint{Date: d, AvgProgressPerMinute: round2(a.sum / float64(a.count)), TotalSessions: a.count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func (s *Store) UserStatsPeakHours(ctx context.Context, userID int64, year, month int, listening bool) ([]PeakHours, error) {
	var start, end time.Time
	if year > 0 {
		if month > 0 {
			start, end = monthBounds(year, month)
		} else {
			start, end = yearBounds(year)
		}
	}
	sessions, err := s.fetchSessions(ctx, userID, &listening, start, end, 0)
	if err != nil {
		return nil, err
	}
	byHour := map[int]*PeakHours{}
	for _, rs := range sessions {
		if rs.StartedAt.IsZero() {
			continue
		}
		h := rs.StartedAt.In(time.Local).Hour()
		p := byHour[h]
		if p == nil {
			p = &PeakHours{HourOfDay: h}
			byHour[h] = p
		}
		p.SessionCount++
		p.TotalDurationSeconds += rs.Duration
	}
	out := make([]PeakHours, 0, len(byHour))
	for _, p := range byHour {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].HourOfDay < out[j].HourOfDay })
	return out, nil
}

var dayNames = []string{"", "Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

func (s *Store) UserStatsFavoriteDays(ctx context.Context, userID int64, year, month int, listening bool) ([]FavoriteDay, error) {
	var start, end time.Time
	if year > 0 {
		if month > 0 {
			start, end = monthBounds(year, month)
		} else {
			start, end = yearBounds(year)
		}
	}
	sessions, err := s.fetchSessions(ctx, userID, &listening, start, end, 0)
	if err != nil {
		return nil, err
	}
	byDay := map[int]*FavoriteDay{}
	for _, rs := range sessions {
		if rs.StartedAt.IsZero() {
			continue
		}
		wd := rs.StartedAt.In(time.Local).Weekday()
		// Sunday-first numbering: 1=Sunday .. 7=Saturday
		d := int(wd)%7 + 1
		p := byDay[d]
		if p == nil {
			name := dayNames[int(wd)]
			p = &FavoriteDay{DayOfWeek: d, DayName: name}
			byDay[d] = p
		}
		p.SessionCount++
		p.TotalDurationSeconds += rs.Duration
	}
	out := make([]FavoriteDay, 0, len(byDay))
	for _, p := range byDay {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DayOfWeek < out[j].DayOfWeek })
	return out, nil
}

func (s *Store) UserStatsGenres(ctx context.Context, userID int64, listening bool) ([]GenreStat, error) {
	q := `SELECT c.name, COUNT(DISTINCT rs.book_id), COUNT(rs.id), COALESCE(SUM(rs.duration_seconds),0)
		FROM reading_sessions rs
		JOIN book_metadata_category_mapping m ON m.book_id = rs.book_id
		JOIN category c ON c.id = m.category_id
		WHERE rs.user_id=?`
	args := []any{userID}
	if listening {
		q += ` AND COALESCE(rs.book_type,'')='AUDIOBOOK'`
	}
	q += ` GROUP BY c.name`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GenreStat
	for rows.Next() {
		var g GenreStat
		if err := rows.Scan(&g.Genre, &g.BookCount, &g.TotalSessions, &g.TotalDurationSeconds); err != nil {
			return nil, err
		}
		if g.BookCount > 0 {
			g.AverageSessionsPerBook = round2(float64(g.TotalSessions) / float64(g.BookCount))
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if listening {
		sort.Slice(out, func(i, j int) bool { return out[i].TotalDurationSeconds > out[j].TotalDurationSeconds })
	} else {
		sort.Slice(out, func(i, j int) bool { return out[i].TotalSessions > out[j].TotalSessions })
	}
	if out == nil {
		out = []GenreStat{}
	}
	return out, nil
}

func (s *Store) UserStatsCompletionTimeline(ctx context.Context, userID int64, year int) ([]CompletionTimeline, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT read_status, COALESCE(date_finished, read_status_modified, last_read_time), COUNT(*)
		FROM user_book_progress WHERE user_id=? AND read_status IS NOT NULL AND read_status NOT IN ('UNSET','UNREAD')
		AND strftime('%Y', COALESCE(date_finished, read_status_modified, last_read_time)) = ?
		GROUP BY read_status, strftime('%Y-%m', COALESCE(date_finished, read_status_modified, last_read_time))`,
		userID, itoa(year))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type key struct{ y, m int }
	byMonth := map[key]*CompletionTimeline{}
	for rows.Next() {
		var status, ts string
		var count int64
		if err := rows.Scan(&status, &ts, &count); err != nil {
			return nil, err
		}
		t := parseSessionTime(ts)
		if t.IsZero() {
			continue
		}
		k := key{t.Year(), int(t.Month())}
		ct := byMonth[k]
		if ct == nil {
			ct = &CompletionTimeline{Year: k.y, Month: k.m, StatusBreakdown: map[string]int64{}}
			byMonth[k] = ct
		}
		ct.StatusBreakdown[status] = count
		ct.TotalBooks += count
		if status == "READ" {
			ct.FinishedBooks += count
		}
	}
	out := make([]CompletionTimeline, 0, len(byMonth))
	for _, ct := range byMonth {
		if ct.TotalBooks > 0 {
			ct.CompletionRate = round2(float64(ct.FinishedBooks) / float64(ct.TotalBooks) * 100)
		}
		out = append(out, *ct)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Year != out[j].Year {
			return out[i].Year > out[j].Year
		}
		return out[i].Month > out[j].Month
	})
	return out, rows.Err()
}

func (s *Store) UserStatsBookCompletionHeatmap(ctx context.Context, userID int64) ([]BookCompletionHeatmap, error) {
	now := time.Now().In(time.Local)
	minYear := now.Year() - 9
	rows, err := s.DB.QueryContext(ctx, `SELECT CAST(strftime('%Y', date_finished) AS INTEGER), CAST(strftime('%m', date_finished) AS INTEGER), COUNT(*)
		FROM user_book_progress WHERE user_id=? AND date_finished IS NOT NULL
		AND CAST(strftime('%Y', date_finished) AS INTEGER) BETWEEN ? AND ?
		GROUP BY 1, 2 ORDER BY 1, 2`, userID, minYear, now.Year())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BookCompletionHeatmap{}
	for rows.Next() {
		var b BookCompletionHeatmap
		if err := rows.Scan(&b.Year, &b.Month, &b.Count); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func linearSlope(ys []float64) float64 {
	n := len(ys)
	if n < 2 {
		return 0
	}
	var sx, sy, sxy, sxx float64
	for i, y := range ys {
		x := float64(i)
		sx += x
		sy += y
		sxy += x * y
		sxx += x * x
	}
	den := float64(n)*sxx - sx*sx
	if den == 0 {
		return 0
	}
	return (float64(n)*sxy - sx*sy) / den
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func itoa(i int) string {
	return strings.TrimSpace(strings.Replace(strings.Trim(strings.Repeat(" ", 0), " "), " ", "", -1)) + intToStr(i)
}

func intToStr(i int) string {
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

func (s *Store) UserStatsPageTurner(ctx context.Context, userID int64) ([]PageTurnerScore, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT rs.book_id, rs.started_at, COALESCE(rs.ended_at,''), COALESCE(rs.duration_seconds,0)
		FROM reading_sessions rs
		JOIN user_book_progress ubp ON ubp.user_id=rs.user_id AND ubp.book_id=rs.book_id AND ubp.read_status='READ'
		WHERE rs.user_id=? AND COALESCE(rs.book_type,'')!='AUDIOBOOK'
		ORDER BY rs.book_id, rs.started_at`, userID)
	if err != nil {
		return nil, err
	}
	type sess struct {
		start, end time.Time
		dur        float64
	}
	byBook := map[int64][]sess{}
	var order []int64
	for rows.Next() {
		var bookID int64
		var started, ended string
		var dur int64
		if err := rows.Scan(&bookID, &started, &ended, &dur); err != nil {
			rows.Close()
			return nil, err
		}
		if _, ok := byBook[bookID]; !ok {
			order = append(order, bookID)
		}
		byBook[bookID] = append(byBook[bookID], sess{parseSessionTime(started), parseSessionTime(ended), float64(dur)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []PageTurnerScore{}
	for _, bookID := range order {
		ss := byBook[bookID]
		if len(ss) < 2 {
			continue
		}
		durs := make([]float64, len(ss))
		for i, x := range ss {
			durs[i] = x.dur
		}
		accel := linearSlope(durs)
		var gaps []float64
		for i := 1; i < len(ss); i++ {
			if ss[i-1].end.IsZero() || ss[i].start.IsZero() {
				continue
			}
			gaps = append(gaps, ss[i].start.Sub(ss[i-1].end).Hours())
		}
		gap := linearSlope(gaps)
		avg := 0.0
		for _, d := range durs {
			avg += d
		}
		avg /= float64(len(durs))
		burst := false
		n := len(durs)
		split := n - n/4
		if split > 0 && n-split > 0 {
			var headSum, tailSum float64
			for i := 0; i < split; i++ {
				headSum += durs[i]
			}
			for i := split; i < n; i++ {
				tailSum += durs[i]
			}
			burst = (tailSum / float64(n-split)) > (headSum / float64(split))
		}
		accelScore := clamp01((accel + 50) / 100)
		gapScore := clamp01((-gap + 50) / 100)
		burstScore := 0.0
		if burst {
			burstScore = 1
		}
		grip := int(math.Round(clamp01(accelScore*35+gapScore*35+burstScore*30) * 100 / 100))
		if grip > 100 {
			grip = 100
		}
		var pageCount int
		var rating sql.NullInt64
		_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE((SELECT page_count FROM book_metadata WHERE book_id=?),0), personal_rating FROM user_book_progress WHERE user_id=? AND book_id=?`, bookID, userID, bookID).Scan(&pageCount, &rating)
		cats := s.bookCategories(ctx, bookID)
		out = append(out, PageTurnerScore{
			BookID:                    bookID,
			BookTitle:                 s.bookTitle(ctx, bookID),
			Categories:                cats,
			PageCount:                 pageCount,
			PersonalRating:            int(rating.Int64),
			GripScore:                 grip,
			TotalSessions:             int64(len(ss)),
			AvgSessionDurationSeconds: round2(avg),
			SessionAcceleration:       round2(accel),
			GapReduction:              round2(gap),
			FinishBurst:               burst,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GripScore > out[j].GripScore })
	return out, nil
}

func (s *Store) bookCategories(ctx context.Context, bookID int64) []string {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.name FROM book_metadata_category_mapping m JOIN category c ON c.id=m.category_id WHERE m.book_id=? ORDER BY c.name`, bookID)
	if err != nil {
		return []string{}
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (s *Store) UserStatsCompletionRace(ctx context.Context, userID int64, year int) ([]CompletionRacePoint, error) {
	start, end := yearBounds(year)
	// books read in the given year
	bookRows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT book_id FROM user_book_progress
		WHERE user_id=? AND read_status='READ'
		AND strftime('%Y', COALESCE(date_finished, read_status_modified, last_read_time))=?`, userID, itoa(year))
	if err != nil {
		return nil, err
	}
	readBooks := map[int64]bool{}
	for bookRows.Next() {
		var id int64
		if err := bookRows.Scan(&id); err == nil {
			readBooks[id] = true
		}
	}
	bookRows.Close()
	listening := false
	sessions, err := s.fetchSessions(ctx, userID, &listening, start, end, 0)
	if err != nil {
		return nil, err
	}
	byBook := map[int64][]sessionRow{}
	var order []int64
	for _, rs := range sessions {
		if !readBooks[rs.BookID] || rs.EndProgress == nil {
			continue
		}
		if _, ok := byBook[rs.BookID]; !ok {
			order = append(order, rs.BookID)
		}
		byBook[rs.BookID] = append(byBook[rs.BookID], rs)
	}
	// keep only the last 10 finished books (by order of first session)
	if len(order) > 10 {
		order = order[len(order)-10:]
	}
	out := []CompletionRacePoint{}
	for _, bookID := range order {
		for _, rs := range byBook[bookID] {
			out = append(out, CompletionRacePoint{
				BookID:      bookID,
				BookTitle:   s.bookTitle(ctx, bookID),
				SessionDate: rs.StartedAt.UTC().Format(time.RFC3339),
				EndProgress: *rs.EndProgress,
			})
		}
	}
	return out, nil
}

var progressBuckets = []struct {
	name string
	min  int
	max  int
}{
	{"Not Started", 0, 0},
	{"Just Started", 1, 25},
	{"Getting Into It", 26, 50},
	{"Halfway Through", 51, 75},
	{"Almost Done", 76, 99},
	{"Completed", 100, 100},
}

func (s *Store) UserStatsBookDistributions(ctx context.Context, userID int64) (BookDistributions, error) {
	out := BookDistributions{
		RatingDistribution:   []RatingBucket{},
		StatusDistribution:   []StatusBucket{},
		ProgressDistribution: []ProgressBucket{},
	}
	// rating
	rows, err := s.DB.QueryContext(ctx, `SELECT personal_rating, COUNT(*) FROM user_book_progress WHERE user_id=? AND personal_rating IS NOT NULL GROUP BY personal_rating ORDER BY personal_rating`, userID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var r RatingBucket
		if err := rows.Scan(&r.Rating, &r.Count); err == nil {
			out.RatingDistribution = append(out.RatingDistribution, r)
		}
	}
	rows.Close()
	// status
	rows, err = s.DB.QueryContext(ctx, `SELECT read_status, COUNT(*) FROM user_book_progress WHERE user_id=? AND read_status IS NOT NULL AND read_status!='UNSET' GROUP BY read_status`, userID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var st StatusBucket
		if err := rows.Scan(&st.Status, &st.Count); err == nil {
			out.StatusDistribution = append(out.StatusDistribution, st)
		}
	}
	rows.Close()
	// progress: max of the per-source percentages, bucketed
	rows, err = s.DB.QueryContext(ctx, `SELECT COALESCE(progress_percent,0) FROM user_book_progress WHERE user_id=?`, userID)
	if err != nil {
		return out, err
	}
	counts := make([]int64, len(progressBuckets))
	for rows.Next() {
		var pct float64
		if err := rows.Scan(&pct); err != nil {
			continue
		}
		p := int(math.Round(pct * 100))
		for i, b := range progressBuckets {
			if p >= b.min && p <= b.max {
				counts[i]++
				break
			}
		}
	}
	rows.Close()
	for i, b := range progressBuckets {
		out.ProgressDistribution = append(out.ProgressDistribution, ProgressBucket{Range: b.name, Min: b.min, Max: b.max, Count: counts[i]})
	}
	return out, nil
}

func (s *Store) UserStatsSessionScatter(ctx context.Context, userID int64, year int, listening bool) ([]SessionScatter, error) {
	var start, end time.Time
	if year > 0 && !listening {
		start, end = yearBounds(year)
	}
	q := `SELECT started_at, COALESCE(duration_seconds,0) FROM reading_sessions WHERE user_id=?`
	args := []any{userID}
	if listening {
		q += ` AND COALESCE(book_type,'')='AUDIOBOOK'`
	} else {
		q += ` AND COALESCE(book_type,'')!='AUDIOBOOK'`
	}
	if !start.IsZero() {
		q += ` AND started_at >= ? AND started_at < ?`
		args = append(args, start.UTC().Format("2006-01-02 15:04:05"), end.UTC().Format("2006-01-02 15:04:05"))
	}
	q += ` ORDER BY started_at DESC LIMIT 500`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SessionScatter{}
	for rows.Next() {
		var started string
		var dur int64
		if err := rows.Scan(&started, &dur); err != nil {
			return nil, err
		}
		t := parseSessionTime(started)
		if t.IsZero() {
			continue
		}
		l := t.In(time.Local)
		out = append(out, SessionScatter{
			HourOfDay:       float64(l.Hour()) + float64(l.Minute())/60.0,
			DurationMinutes: float64(dur) / 60.0,
			DayOfWeek:       int(l.Weekday())%7 + 1,
		})
	}
	return out, rows.Err()
}

func (s *Store) UserStatsStreak(ctx context.Context, userID int64) (Streak, error) {
	reading := false
	sessions, err := s.fetchSessions(ctx, userID, &reading, time.Time{}, time.Time{}, 0)
	if err != nil {
		return Streak{}, err
	}
	daySet := map[string]bool{}
	for _, rs := range sessions {
		if rs.StartedAt.IsZero() {
			continue
		}
		daySet[localDate(rs.StartedAt).Format("2006-01-02")] = true
	}
	days := make([]string, 0, len(daySet))
	for d := range daySet {
		days = append(days, d)
	}
	sort.Strings(days)
	// longest streak
	longest := 0
	cur := 0
	var prev time.Time
	for _, d := range days {
		t, _ := time.ParseInLocation("2006-01-02", d, time.Local)
		if !prev.IsZero() && t.Sub(prev).Hours() == 24 {
			cur++
		} else {
			cur = 1
		}
		if cur > longest {
			longest = cur
		}
		prev = t
	}
	// current streak: from today, or from yesterday if today has no reading yet
	today := localDate(time.Now())
	current := 0
	startDay := today
	if !daySet[today.Format("2006-01-02")] {
		startDay = today.AddDate(0, 0, -1)
	}
	for d := startDay; daySet[d.Format("2006-01-02")]; d = d.AddDate(0, 0, -1) {
		current++
	}
	// last 52 weeks: 365 days ending today
	weeks := make([]StreakDay, 0, 365)
	for i := 364; i >= 0; i-- {
		d := today.AddDate(0, 0, -i)
		ds := d.Format("2006-01-02")
		weeks = append(weeks, StreakDay{Date: ds, Active: daySet[ds]})
	}
	return Streak{
		CurrentStreak:    current,
		LongestStreak:    longest,
		TotalReadingDays: len(daySet),
		Last52Weeks:      weeks,
	}, nil
}

func (s *Store) UserStatsBookTimeline(ctx context.Context, userID int64, year int) ([]BookTimeline, error) {
	start, end := yearBounds(year)
	// all session types (reading + listening mixed, per upstream)
	sessions, err := s.fetchSessions(ctx, userID, nil, start, end, 0)
	if err != nil {
		return nil, err
	}
	type agg struct {
		first, last     time.Time
		count           int
		dur             int64
		maxProgress     float64
	}
	byBook := map[int64]*agg{}
	var order []int64
	for _, rs := range sessions {
		a := byBook[rs.BookID]
		if a == nil {
			a = &agg{first: rs.StartedAt, last: rs.EndedAt}
			byBook[rs.BookID] = a
			order = append(order, rs.BookID)
		}
		if rs.StartedAt.Before(a.first) {
			a.first = rs.StartedAt
		}
		if !rs.EndedAt.IsZero() && rs.EndedAt.After(a.last) {
			a.last = rs.EndedAt
		}
		a.count++
		a.dur += rs.Duration
		if rs.EndProgress != nil && *rs.EndProgress > a.maxProgress {
			a.maxProgress = *rs.EndProgress
		}
	}
	out := make([]BookTimeline, 0, len(order))
	for _, bookID := range order {
		a := byBook[bookID]
		var status sql.NullString
		var pages int
		_ = s.DB.QueryRowContext(ctx, `SELECT ubp.read_status, COALESCE(bm.page_count,0) FROM user_book_progress ubp LEFT JOIN book_metadata bm ON bm.book_id=ubp.book_id WHERE ubp.user_id=? AND ubp.book_id=?`, userID, bookID).Scan(&status, &pages)
		last := a.last
		if last.IsZero() {
			last = a.first
		}
		out = append(out, BookTimeline{
			BookID:               bookID,
			Title:                s.bookTitle(ctx, bookID),
			PageCount:            pages,
			FirstSessionDate:     localDate(a.first).Format("2006-01-02"),
			LastSessionDate:      localDate(last).Format("2006-01-02"),
			TotalSessions:        a.count,
			TotalDurationSeconds: a.dur,
			MaxProgress:          a.maxProgress / 100.0,
			ReadStatus:           status.String,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].FirstSessionDate < out[j].FirstSessionDate
	})
	return out, nil
}

func (s *Store) UserStatsListeningHeatmapMonth(ctx context.Context, userID int64, year, month int) ([]ListeningHeatmapDay, error) {
	start, end := monthBounds(year, month)
	listening := true
	sessions, err := s.fetchSessions(ctx, userID, &listening, start, end, 0)
	if err != nil {
		return nil, err
	}
	type agg struct {
		sessions int64
		dur      int64
	}
	byDate := map[string]*agg{}
	for _, rs := range sessions {
		if rs.StartedAt.IsZero() {
			continue
		}
		d := localDate(rs.StartedAt).Format("2006-01-02")
		a := byDate[d]
		if a == nil {
			a = &agg{}
			byDate[d] = a
		}
		a.sessions++
		a.dur += rs.Duration
	}
	out := make([]ListeningHeatmapDay, 0, len(byDate))
	for d, a := range byDate {
		out = append(out, ListeningHeatmapDay{Date: d, Sessions: a.sessions, DurationMinutes: int64(math.Round(float64(a.dur) / 60.0))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func (s *Store) UserStatsWeeklyTrend(ctx context.Context, userID int64, weeks int) ([]WeeklyTrend, error) {
	if weeks <= 0 {
		weeks = 26
	}
	start := time.Now().AddDate(0, 0, -weeks*7)
	listening := true
	sessions, err := s.fetchSessions(ctx, userID, &listening, start, time.Time{}, 0)
	if err != nil {
		return nil, err
	}
	type key struct{ y, w int }
	byWeek := map[key]*WeeklyTrend{}
	var order []key
	for _, rs := range sessions {
		if rs.StartedAt.IsZero() {
			continue
		}
		y, w := rs.StartedAt.In(time.Local).ISOWeek()
		k := key{y, w}
		t := byWeek[k]
		if t == nil {
			t = &WeeklyTrend{Year: y, Week: w}
			byWeek[k] = t
			order = append(order, k)
		}
		t.TotalDurationSeconds += rs.Duration
		t.Sessions++
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].y != order[j].y {
			return order[i].y < order[j].y
		}
		return order[i].w < order[j].w
	})
	out := make([]WeeklyTrend, 0, len(order))
	for _, k := range order {
		out = append(out, *byWeek[k])
	}
	return out, nil
}

// audiobookProgress aggregates per-book listening progress.
func (s *Store) audiobookProgress(ctx context.Context, userID int64) (map[int64]struct {
	maxProgress float64
	listened    int64
	totalDur    int64
}, error) {
	listening := true
	sessions, err := s.fetchSessions(ctx, userID, &listening, time.Time{}, time.Time{}, 0)
	if err != nil {
		return nil, err
	}
	type agg struct {
		maxProgress float64
		listened    int64
		totalDur    int64
	}
	byBook := map[int64]*agg{}
	for _, rs := range sessions {
		a := byBook[rs.BookID]
		if a == nil {
			a = &agg{}
			byBook[rs.BookID] = a
		}
		if rs.EndProgress != nil && *rs.EndProgress > a.maxProgress {
			a.maxProgress = *rs.EndProgress
		}
		a.listened += rs.Duration
	}
	// audio file durations
	rows, err := s.DB.QueryContext(ctx, `SELECT book_id, COALESCE(MAX(duration_seconds),0) FROM book_file WHERE COALESCE(book_type,'')='AUDIOBOOK' GROUP BY book_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var bookID int64
		var dur int64
		if err := rows.Scan(&bookID, &dur); err == nil {
			if a := byBook[bookID]; a != nil {
				a.totalDur = dur
			} else {
				byBook[bookID] = &agg{totalDur: dur}
			}
		}
	}
	out := map[int64]struct {
		maxProgress float64
		listened    int64
		totalDur    int64
	}{}
	for k, v := range byBook {
		out[k] = struct {
			maxProgress float64
			listened    int64
			totalDur    int64
		}{v.maxProgress, v.listened, v.totalDur}
	}
	return out, nil
}

func (s *Store) UserStatsListeningCompletion(ctx context.Context, userID int64) (ListeningCompletion, error) {
	prog, err := s.audiobookProgress(ctx, userID)
	if err != nil {
		return ListeningCompletion{}, err
	}
	out := ListeningCompletion{InProgress: []AudiobookCompletionEntry{}}
	type entry struct {
		bookID   int64
		progress float64
		listened int64
		total    int64
	}
	var inProgress []entry
	for bookID, a := range prog {
		if a.listened == 0 && a.maxProgress == 0 {
			continue
		}
		out.TotalAudiobooks++
		if a.maxProgress >= 0.98 {
			out.Completed++
		} else if a.maxProgress > 0 {
			out.InProgressCount++
			inProgress = append(inProgress, entry{bookID, a.maxProgress, a.listened, a.totalDur})
		}
	}
	sort.Slice(inProgress, func(i, j int) bool { return inProgress[i].listened > inProgress[j].listened })
	if len(inProgress) > 10 {
		inProgress = inProgress[:10]
	}
	for _, e := range inProgress {
		out.InProgress = append(out.InProgress, AudiobookCompletionEntry{
			BookID:                  e.bookID,
			Title:                   s.bookTitle(ctx, e.bookID),
			ProgressPercent:         math.Round(e.progress*1000) / 10,
			TotalDurationSeconds:    e.total,
			ListenedDurationSeconds: e.listened,
		})
	}
	return out, nil
}

func (s *Store) UserStatsMonthlyPace(ctx context.Context, userID int64, months int) ([]MonthlyPace, error) {
	if months <= 0 {
		months = 12
	}
	// completed audiobooks per month (read_status=READ and has AUDIOBOOK sessions)
	rows, err := s.DB.QueryContext(ctx, `SELECT strftime('%Y', COALESCE(date_finished, read_status_modified)), strftime('%m', COALESCE(date_finished, read_status_modified)), COUNT(DISTINCT ubp.book_id)
		FROM user_book_progress ubp
		WHERE ubp.user_id=? AND ubp.read_status='READ'
		AND EXISTS (SELECT 1 FROM reading_sessions rs WHERE rs.user_id=ubp.user_id AND rs.book_id=ubp.book_id AND COALESCE(rs.book_type,'')='AUDIOBOOK')
		GROUP BY 1, 2 ORDER BY 1 DESC, 2 DESC LIMIT ?`, userID, months)
	if err != nil {
		return nil, err
	}
	type key struct{ y, m string }
	completed := map[key]int64{}
	var order []key
	for rows.Next() {
		var y, m string
		var c int64
		if err := rows.Scan(&y, &m, &c); err == nil {
			k := key{y, m}
			completed[k] = c
			order = append(order, k)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// listening duration per local month
	listening := true
	sessions, err := s.fetchSessions(ctx, userID, &listening, time.Time{}, time.Time{}, 0)
	if err != nil {
		return nil, err
	}
	durByMonth := map[key]int64{}
	for _, rs := range sessions {
		if rs.StartedAt.IsZero() {
			continue
		}
		l := rs.StartedAt.In(time.Local)
		k := key{intToStr(l.Year()), pad2(int(l.Month()))}
		durByMonth[k] += rs.Duration
	}
	out := make([]MonthlyPace, 0, len(order))
	for _, k := range order {
		y, _ := atoi(k.y)
		m, _ := atoi(k.m)
		out = append(out, MonthlyPace{Year: y, Month: m, BooksCompleted: completed[k], TotalListeningSeconds: durByMonth[k]})
	}
	return out, nil
}

func pad2(n int) string {
	if n < 10 {
		return "0" + intToStr(n)
	}
	return intToStr(n)
}

func atoi(s string) (int, error) {
	n := 0
	neg := false
	for i, c := range s {
		if i == 0 && c == '-' {
			neg = true
			continue
		}
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		n = -n
	}
	return n, nil
}

func (s *Store) UserStatsFinishFunnel(ctx context.Context, userID int64) (FinishFunnel, error) {
	prog, err := s.audiobookProgress(ctx, userID)
	if err != nil {
		return FinishFunnel{}, err
	}
	var out FinishFunnel
	for _, a := range prog {
		if a.maxProgress > 0 {
			out.TotalStarted++
		}
		if a.maxProgress >= 0.25 {
			out.Reached25++
		}
		if a.maxProgress >= 0.50 {
			out.Reached50++
		}
		if a.maxProgress >= 0.75 {
			out.Reached75++
		}
		if a.maxProgress >= 0.98 {
			out.Completed++
		}
	}
	return out, nil
}

func (s *Store) UserStatsListeningAuthors(ctx context.Context, userID int64) ([]ListeningAuthor, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.name, COUNT(DISTINCT rs.book_id), COUNT(rs.id), COALESCE(SUM(rs.duration_seconds),0)
		FROM reading_sessions rs
		JOIN book_metadata_author_mapping m ON m.book_id = rs.book_id
		JOIN author a ON a.id = m.author_id
		WHERE rs.user_id=? AND COALESCE(rs.book_type,'')='AUDIOBOOK'
		GROUP BY a.name ORDER BY 4 DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ListeningAuthor{}
	for rows.Next() {
		var a ListeningAuthor
		if err := rows.Scan(&a.Author, &a.BookCount, &a.TotalSessions, &a.TotalDurationSeconds); err == nil {
			out = append(out, a)
		}
	}
	return out, rows.Err()
}

func (s *Store) UserStatsLongestBooks(ctx context.Context, userID int64) ([]LongestAudiobook, error) {
	prog, err := s.audiobookProgress(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := []LongestAudiobook{}
	for bookID, a := range prog {
		if a.totalDur <= 0 {
			continue
		}
		out = append(out, LongestAudiobook{
			BookID:                  bookID,
			Title:                   s.bookTitle(ctx, bookID),
			TotalDurationSeconds:    a.totalDur,
			ListenedDurationSeconds: a.listened,
			ProgressPercent:         math.Round(a.maxProgress*1000) / 10,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TotalDurationSeconds > out[j].TotalDurationSeconds })
	if len(out) > 10 {
		out = out[:10]
	}
	return out, nil
}
