// Package rules evaluates magic (dynamic) shelf GroupRule trees against books.
package rules

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

// Node is either a group (type=group, join=and|or, nested rules) or a leaf rule.
type Node struct {
	Type       string `json:"type"`
	Join       string `json:"join,omitempty"`
	Name       string `json:"name,omitempty"`
	Field      string `json:"field,omitempty"`
	Operator   string `json:"operator,omitempty"`
	Value      any    `json:"value,omitempty"`
	ValueStart any    `json:"valueStart,omitempty"`
	ValueEnd   any    `json:"valueEnd,omitempty"`
	Rules      []Node `json:"rules,omitempty"`
}

// ParseFilter accepts the Angular filterJson string or a raw object.
func ParseFilter(raw string) (Node, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Node{Type: "group", Join: "and"}, nil
	}
	var n Node
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		return Node{}, err
	}
	return n, nil
}

// Matches reports whether book satisfies the filter. An empty/invalid tree matches all.
func Matches(book model.Book, raw string) bool {
	n, err := ParseFilter(raw)
	if err != nil {
		return false
	}
	idx := buildSeriesIndex([]model.Book{book})
	return matchNode(book, n, idx)
}

// Filter keeps books that match raw filterJson.
func Filter(books []model.Book, raw string) []model.Book {
	if strings.TrimSpace(raw) == "" || raw == "{}" || raw == "null" {
		return books
	}
	n, err := ParseFilter(raw)
	if err != nil {
		return nil
	}
	idx := buildSeriesIndex(books)
	out := make([]model.Book, 0, len(books))
	for _, b := range books {
		if matchNode(b, n, idx) {
			out = append(out, b)
		}
	}
	return out
}

type seriesStats struct {
	books       []model.Book
	numbers     []float64
	hasDup      bool
	hasGap      bool
	missingFirst bool
	missingLast bool
	status      string
}

type seriesIndex map[string]*seriesStats

func buildSeriesIndex(books []model.Book) seriesIndex {
	idx := seriesIndex{}
	for _, b := range books {
		if b.Metadata == nil || strings.TrimSpace(b.Metadata.SeriesName) == "" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(b.Metadata.SeriesName))
		st := idx[key]
		if st == nil {
			st = &seriesStats{}
			idx[key] = st
		}
		st.books = append(st.books, b)
		if b.Metadata.SeriesNumber != nil {
			st.numbers = append(st.numbers, *b.Metadata.SeriesNumber)
		}
	}
	for _, st := range idx {
		// Status calculation
		allRead := len(st.books) > 0
		anyStarted := false
		var seriesTotal int
		for _, b := range st.books {
			rs := ""
			if b.ReadStatus != nil {
				rs = strings.ToUpper(*b.ReadStatus)
			}
			if rs != "READ" {
				allRead = false
			}
			if rs == "READING" || rs == "RE_READING" || rs == "PAUSED" || rs == "PARTIALLY_READ" || rs == "READ" {
				anyStarted = true
			}
			if b.Metadata != nil && b.Metadata.SeriesTotal != nil && *b.Metadata.SeriesTotal > seriesTotal {
				seriesTotal = *b.Metadata.SeriesTotal
			}
		}
		switch {
		case allRead && seriesTotal > 0 && len(st.books) >= seriesTotal:
			st.status = "completed"
		case allRead:
			st.status = "fully_read"
		case anyStarted:
			st.status = "reading"
		case seriesTotal > 0 && len(st.books) < seriesTotal:
			st.status = "ongoing"
		default:
			st.status = "not_started"
		}

		// Gaps calculation over integer positions
		seen := map[int]int{}
		minNum, maxNum := 0, 0
		for _, num := range st.numbers {
			n := int(num)
			if float64(n) != num || n <= 0 {
				continue
			}
			seen[n]++
			if seen[n] > 1 {
				st.hasDup = true
			}
			if minNum == 0 || n < minNum {
				minNum = n
			}
			if n > maxNum {
				maxNum = n
			}
		}
		if minNum > 1 {
			st.missingFirst = true
			st.hasGap = true
		}
		if seriesTotal > 0 && maxNum < seriesTotal {
			st.missingLast = true
			st.hasGap = true
		}
		for i := 1; i <= maxNum; i++ {
			if seen[i] == 0 {
				st.hasGap = true
				break
			}
		}
	}
	return idx
}

func matchNode(b model.Book, n Node, idx seriesIndex) bool {
	t := strings.ToLower(strings.TrimSpace(n.Type))
	if t == "" && n.Field != "" {
		t = "rule"
	}
	if t == "group" || (t == "" && len(n.Rules) > 0) {
		join := strings.ToLower(strings.TrimSpace(n.Join))
		if join == "" {
			join = "and"
		}
		if len(n.Rules) == 0 {
			return true
		}
		if join == "or" {
			for _, r := range n.Rules {
				if matchNode(b, r, idx) {
					return true
				}
			}
			return false
		}
		for _, r := range n.Rules {
			if !matchNode(b, r, idx) {
				return false
			}
		}
		return true
	}
	return matchRule(b, n, idx)
}

func matchRule(b model.Book, n Node, idx seriesIndex) bool {
	op := strings.ToLower(strings.TrimSpace(n.Operator))
	vals := fieldValues(b, n.Field, idx)
	switch op {
	case "is_empty":
		return allEmpty(vals)
	case "is_not_empty":
		return !allEmpty(vals)
	case "equals":
		want := stringify(n.Value)
		for _, v := range vals {
			if cmpText(v, want) == 0 {
				return true
			}
		}
		return false
	case "not_equals":
		want := stringify(n.Value)
		for _, v := range vals {
			if cmpText(v, want) == 0 {
				return false
			}
		}
		return true
	case "contains":
		want := strings.ToLower(stringify(n.Value))
		if want == "" {
			return false
		}
		for _, v := range vals {
			if strings.Contains(strings.ToLower(v), want) {
				return true
			}
		}
		return false
	case "does_not_contain":
		want := strings.ToLower(stringify(n.Value))
		for _, v := range vals {
			if strings.Contains(strings.ToLower(v), want) {
				return false
			}
		}
		return true
	case "starts_with":
		want := strings.ToLower(stringify(n.Value))
		for _, v := range vals {
			if strings.HasPrefix(strings.ToLower(v), want) {
				return true
			}
		}
		return false
	case "ends_with":
		want := strings.ToLower(stringify(n.Value))
		for _, v := range vals {
			if strings.HasSuffix(strings.ToLower(v), want) {
				return true
			}
		}
		return false
	case "includes_any":
		wants := asList(n.Value)
		for _, w := range wants {
			for _, v := range vals {
				if cmpText(v, w) == 0 {
					return true
				}
			}
		}
		return false
	case "includes_all":
		wants := asList(n.Value)
		for _, w := range wants {
			ok := false
			for _, v := range vals {
				if cmpText(v, w) == 0 {
					ok = true
					break
				}
			}
			if !ok {
				return false
			}
		}
		return len(wants) > 0
	case "excludes_all":
		wants := asList(n.Value)
		for _, w := range wants {
			for _, v := range vals {
				if cmpText(v, w) == 0 {
					return false
				}
			}
		}
		return true
	case "greater_than", "greater_than_equal_to", "less_than", "less_than_equal_to":
		target := firstNumber(vals)
		want, ok := asNumber(n.Value)
		if !ok || target == nil {
			// try date compare
			return cmpDateOp(firstNonEmpty(vals), stringify(n.Value), op)
		}
		switch op {
		case "greater_than":
			return *target > want
		case "greater_than_equal_to":
			return *target >= want
		case "less_than":
			return *target < want
		default:
			return *target <= want
		}
	case "in_between":
		target := firstNumber(vals)
		a, okA := asNumber(n.ValueStart)
		c, okC := asNumber(n.ValueEnd)
		if okA && okC && target != nil {
			return *target >= a && *target <= c
		}
		s := firstNonEmpty(vals)
		return dateInRange(s, stringify(n.ValueStart), stringify(n.ValueEnd))
	case "within_last", "older_than", "this_period":
		return matchRelativeDate(firstNonEmpty(vals), op, n.Value, n.ValueEnd)
	default:
		// Unknown operator: do not exclude the book.
		return true
	}
}

func fieldValues(b model.Book, field string, idx seriesIndex) []string {
	m := b.Metadata
	if m == nil {
		m = &model.BookMetadata{Title: b.Title}
	}
	switch strings.TrimSpace(field) {
	case "library":
		return []string{strconv.FormatInt(b.LibraryID, 10), b.LibraryName}
	case "shelf":
		var out []string
		for _, s := range b.Shelves {
			out = append(out, s.Name, strconv.FormatInt(s.ID, 10))
		}
		return out
	case "title":
		return []string{m.Title, b.Title}
	case "subtitle":
		return []string{m.Subtitle}
	case "authors":
		return m.Authors
	case "categories", "genre":
		return m.Categories
	case "publisher":
		return []string{m.Publisher}
	case "publishedDate":
		if m.PublishedDate != nil {
			return []string{*m.PublishedDate}
		}
	case "seriesName":
		return []string{m.SeriesName}
	case "seriesNumber":
		if m.SeriesNumber != nil {
			return []string{strconv.FormatFloat(*m.SeriesNumber, 'f', -1, 64)}
		}
	case "seriesTotal":
		if m.SeriesTotal != nil {
			return []string{strconv.Itoa(*m.SeriesTotal)}
		}
	case "pageCount":
		if m.PageCount != nil {
			return []string{strconv.Itoa(*m.PageCount)}
		}
	case "language":
		return []string{m.Language}
	case "isbn13":
		return []string{m.Isbn13}
	case "isbn10":
		return []string{m.Isbn10}
	case "personalRating":
		if b.PersonalRating != nil {
			return []string{strconv.Itoa(*b.PersonalRating)}
		}
	case "fileType":
		if b.PrimaryFile != nil {
			return []string{b.PrimaryFile.BookType, b.PrimaryFile.Extension}
		}
	case "fileSize":
		if b.PrimaryFile != nil && b.PrimaryFile.FileSizeKb != nil {
			return []string{strconv.FormatInt(*b.PrimaryFile.FileSizeKb, 10)}
		}
	case "readStatus":
		if b.ReadStatus != nil {
			return []string{*b.ReadStatus}
		}
	case "readingProgress":
		pct := maxBookProgress(b)
		if pct != nil {
			return []string{strconv.FormatFloat(*pct, 'f', -1, 64)}
		}
	case "dateFinished":
		if b.DateFinished != nil {
			return []string{*b.DateFinished}
		}
	case "lastReadTime":
		if b.LastReadTime != nil {
			return []string{*b.LastReadTime}
		}
	case "tags":
		return m.Tags
	case "moods":
		return m.Moods
	case "description":
		return []string{m.Description}
	case "narrator":
		return []string{m.Narrator}
	case "addedOn":
		if b.AddedOn != nil {
			return []string{*b.AddedOn}
		}
	case "isPhysical":
		if b.IsPhysical != nil && *b.IsPhysical {
			return []string{"true"}
		}
		return []string{"false"}
	case "abridged":
		if m.Abridged != nil && *m.Abridged {
			return []string{"true"}
		}
		return []string{"false"}
	case "ageRating":
		if m.AgeRating != nil {
			return []string{strconv.Itoa(*m.AgeRating)}
		}
	case "contentRating":
		return []string{m.ContentRating}
	case "metadataScore":
		if b.MetadataMatchScore != nil {
			return []string{strconv.FormatFloat(*b.MetadataMatchScore, 'f', -1, 64)}
		}
	case "amazonRating":
		if m.AmazonRating != nil {
			return []string{strconv.FormatFloat(*m.AmazonRating, 'f', -1, 64)}
		}
	case "amazonReviewCount":
		if m.AmazonReviews != nil {
			return []string{strconv.Itoa(*m.AmazonReviews)}
		}
	case "asin":
		return []string{m.Asin}
	case "goodreadsRating":
		if m.GoodreadsRating != nil {
			return []string{strconv.FormatFloat(*m.GoodreadsRating, 'f', -1, 64)}
		}
	case "goodreadsReviewCount":
		if m.GoodreadsReviews != nil {
			return []string{strconv.Itoa(*m.GoodreadsReviews)}
		}
	case "goodreadsId":
		return []string{m.GoodreadsID}
	case "googleId":
		return []string{m.GoogleID}
	case "openlibraryId":
		return []string{m.OpenlibraryID}
	case "doubanRating":
		if m.DoubanRating != nil {
			return []string{strconv.FormatFloat(*m.DoubanRating, 'f', -1, 64)}
		}
	case "doubanReviewCount":
		if m.DoubanReviews != nil {
			return []string{strconv.Itoa(*m.DoubanReviews)}
		}
	case "doubanId":
		return []string{m.DoubanID}
	case "metadataPresence":
		return metadataPresenceFields(b, m)
	case "seriesStatus":
		if st := idx[strings.ToLower(strings.TrimSpace(m.SeriesName))]; st != nil {
			return []string{st.status}
		}
	case "seriesGaps":
		if st := idx[strings.ToLower(strings.TrimSpace(m.SeriesName))]; st != nil {
			var out []string
			if st.hasGap {
				out = append(out, "any_gap")
			}
			if st.missingFirst {
				out = append(out, "missing_first")
			}
			if st.missingLast {
				out = append(out, "missing_latest")
			}
			if st.hasDup {
				out = append(out, "duplicate_number")
			}
			return out
		}
	case "seriesPosition":
		if st := idx[strings.ToLower(strings.TrimSpace(m.SeriesName))]; st != nil && m.SeriesNumber != nil {
			return seriesPositions(b, st)
		}
	}
	return nil
}

func maxBookProgress(b model.Book) *float64 {
	var best *float64
	for _, p := range []any{b.EpubProgress, b.PdfProgress, b.CbxProgress, b.KoboProgress, b.KoreaderProgress} {
		mp, ok := p.(map[string]any)
		if !ok || mp == nil {
			continue
		}
		if pct, ok := asNumber(mp["percentage"]); ok {
			if best == nil || pct > *best {
				v := pct
				best = &v
			}
		}
	}
	if best == nil && b.ReadStatus != nil && strings.EqualFold(*b.ReadStatus, "READ") {
		v := 100.0
		return &v
	}
	return best
}

func metadataPresenceFields(b model.Book, m *model.BookMetadata) []string {
	var out []string
	if strings.TrimSpace(m.Title) != "" {
		out = append(out, "title")
	}
	if strings.TrimSpace(m.Subtitle) != "" {
		out = append(out, "subtitle")
	}
	if strings.TrimSpace(m.Description) != "" {
		out = append(out, "description")
	}
	if strings.TrimSpace(m.ThumbnailURL) != "" {
		out = append(out, "thumbnailUrl")
	}
	if strings.TrimSpace(m.Publisher) != "" {
		out = append(out, "publisher")
	}
	if m.PublishedDate != nil && strings.TrimSpace(*m.PublishedDate) != "" {
		out = append(out, "publishedDate")
	}
	if strings.TrimSpace(m.Language) != "" {
		out = append(out, "language")
	}
	if m.PageCount != nil && *m.PageCount > 0 {
		out = append(out, "pageCount")
	}
	if len(m.Authors) > 0 {
		out = append(out, "authors")
	}
	if len(m.Categories) > 0 {
		out = append(out, "categories")
	}
	if len(m.Moods) > 0 {
		out = append(out, "moods")
	}
	if len(m.Tags) > 0 {
		out = append(out, "tags")
	}
	if strings.TrimSpace(m.SeriesName) != "" {
		out = append(out, "seriesName")
	}
	if m.SeriesNumber != nil {
		out = append(out, "seriesNumber")
	}
	if m.SeriesTotal != nil {
		out = append(out, "seriesTotal")
	}
	if strings.TrimSpace(m.Isbn13) != "" {
		out = append(out, "isbn13")
	}
	if strings.TrimSpace(m.Isbn10) != "" {
		out = append(out, "isbn10")
	}
	if m.AgeRating != nil {
		out = append(out, "ageRating")
	}
	if strings.TrimSpace(m.ContentRating) != "" {
		out = append(out, "contentRating")
	}
	if b.PersonalRating != nil {
		out = append(out, "personalRating")
	}
	if strings.TrimSpace(m.Narrator) != "" {
		out = append(out, "narrator")
	}
	if m.Abridged != nil {
		out = append(out, "abridged")
	}
	if strings.TrimSpace(m.GoodreadsID) != "" {
		out = append(out, "goodreadsId")
	}
	if strings.TrimSpace(m.GoogleID) != "" {
		out = append(out, "googleId")
	}
	if strings.TrimSpace(m.OpenlibraryID) != "" {
		out = append(out, "openlibraryId")
	}
	if strings.TrimSpace(m.DoubanID) != "" {
		out = append(out, "doubanId")
	}
	if strings.TrimSpace(m.Asin) != "" {
		out = append(out, "asin")
	}
	return out
}

func seriesPositions(b model.Book, st *seriesStats) []string {
	if b.Metadata == nil || b.Metadata.SeriesNumber == nil {
		return nil
	}
	cur := *b.Metadata.SeriesNumber
	var minNum, maxNum float64
	first := true
	var nextUnread *float64
	for _, sb := range st.books {
		if sb.Metadata == nil || sb.Metadata.SeriesNumber == nil {
			continue
		}
		n := *sb.Metadata.SeriesNumber
		if first {
			minNum, maxNum = n, n
			first = false
		} else {
			if n < minNum {
				minNum = n
			}
			if n > maxNum {
				maxNum = n
			}
		}
		rs := ""
		if sb.ReadStatus != nil {
			rs = strings.ToUpper(*sb.ReadStatus)
		}
		if rs != "READ" {
			if nextUnread == nil || n < *nextUnread {
				v := n
				nextUnread = &v
			}
		}
	}
	var out []string
	if !first && cur == minNum {
		out = append(out, "first_in_series")
	}
	if !first && cur == maxNum {
		out = append(out, "last_in_series")
	}
	if nextUnread != nil && cur == *nextUnread {
		out = append(out, "next_unread")
	}
	return out
}

func allEmpty(vals []string) bool {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

func stringify(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		b, _ := json.Marshal(v)
		s := strings.Trim(string(b), `"`)
		return s
	}
}

func asList(v any) []string {
	switch t := v.(type) {
	case []any:
		var out []string
		for _, x := range t {
			if s := stringify(x); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return t
	default:
		s := stringify(v)
		if s == "" {
			return nil
		}
		if strings.Contains(s, ",") {
			var out []string
			for _, p := range strings.Split(s, ",") {
				p = strings.TrimSpace(p)
				if p != "" {
					out = append(out, p)
				}
			}
			return out
		}
		return []string{s}
	}
}

func asNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func firstNumber(vals []string) *float64 {
	for _, v := range vals {
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return &f
		}
	}
	return nil
}

func firstNonEmpty(vals []string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func cmpText(a, b string) int {
	return strings.Compare(strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b)))
}

func parseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		time.RFC3339, time.RFC3339Nano, "2006-01-02", "2006-01-02 15:04:05", "2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func cmpDateOp(have, want, op string) bool {
	a, okA := parseDate(have)
	c, okC := parseDate(want)
	if !okA || !okC {
		return false
	}
	switch op {
	case "greater_than":
		return a.After(c)
	case "greater_than_equal_to":
		return !a.Before(c)
	case "less_than":
		return a.Before(c)
	case "less_than_equal_to":
		return !a.After(c)
	}
	return false
}

func dateInRange(have, start, end string) bool {
	t, ok := parseDate(have)
	if !ok {
		return false
	}
	if s, ok := parseDate(start); ok && t.Before(s) {
		return false
	}
	if e, ok := parseDate(end); ok && t.After(e) {
		return false
	}
	return true
}

// value for within_last / older_than is typically value=amount, valueEnd=unit (days/weeks/months/years),
// or legacy {"amount":30,"unit":"days"} / "30d".
func matchRelativeDate(have, op string, value, valueEnd any) bool {
	t, ok := parseDate(have)
	if !ok {
		return false
	}
	now := time.Now()
	if op == "this_period" {
		u := strings.ToLower(strings.TrimSpace(stringify(value)))
		if u == "" {
			u = "year"
		}
		switch u {
		case "year":
			return t.Year() == now.Year()
		case "month":
			return t.Year() == now.Year() && t.Month() == now.Month()
		case "week":
			yearHave, weekHave := t.ISOWeek()
			yearNow, weekNow := now.ISOWeek()
			return yearHave == yearNow && weekHave == weekNow
		default:
			return t.Year() == now.Year()
		}
	}

	amount, unit := relative(value, valueEnd)
	var cutoff time.Time
	switch strings.ToLower(unit) {
	case "day", "days", "d":
		cutoff = now.Add(-time.Duration(amount) * 24 * time.Hour)
	case "week", "weeks", "w":
		cutoff = now.Add(-time.Duration(amount) * 7 * 24 * time.Hour)
	case "month", "months", "m":
		cutoff = now.AddDate(0, -amount, 0)
	case "year", "years", "y":
		cutoff = now.AddDate(-amount, 0, 0)
	case "hour", "hours", "h":
		cutoff = now.Add(-time.Duration(amount) * time.Hour)
	default:
		cutoff = now.Add(-time.Duration(amount) * 24 * time.Hour)
	}
	switch op {
	case "within_last":
		return !t.Before(cutoff)
	case "older_than":
		return t.Before(cutoff)
	}
	return false
}

func relative(v, vEnd any) (int, string) {
	unitOverride := strings.TrimSpace(stringify(vEnd))
	var amount int
	var unit string
	switch t := v.(type) {
	case map[string]any:
		n, _ := asNumber(t["amount"])
		unit = stringify(t["unit"])
		if unit == "" {
			unit = stringify(t["period"])
		}
		amount = int(n)
	case float64:
		amount = int(t)
	case string:
		s := strings.TrimSpace(t)
		i := 0
		for i < len(s) && (s[i] >= '0' && s[i] <= '9') {
			i++
		}
		if i > 0 {
			amount, _ = strconv.Atoi(s[:i])
		}
		unit = strings.TrimSpace(s[i:])
	default:
		if n, ok := asNumber(v); ok {
			amount = int(n)
		}
	}
	if unitOverride != "" {
		unit = unitOverride
	}
	if unit == "" {
		unit = "days"
	}
	return amount, unit
}
