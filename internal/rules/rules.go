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
	return matchNode(book, n)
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
	out := make([]model.Book, 0, len(books))
	for _, b := range books {
		if matchNode(b, n) {
			out = append(out, b)
		}
	}
	return out
}

func matchNode(b model.Book, n Node) bool {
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
				if matchNode(b, r) {
					return true
				}
			}
			return false
		}
		for _, r := range n.Rules {
			if !matchNode(b, r) {
				return false
			}
		}
		return true
	}
	return matchRule(b, n)
}

func matchRule(b model.Book, n Node) bool {
	op := strings.ToLower(strings.TrimSpace(n.Operator))
	vals := fieldValues(b, n.Field)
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
				if cmpText(v, w) == 0 || strings.Contains(strings.ToLower(v), strings.ToLower(w)) {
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
				if cmpText(v, w) == 0 || strings.Contains(strings.ToLower(v), strings.ToLower(w)) {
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
				if cmpText(v, w) == 0 || strings.Contains(strings.ToLower(v), strings.ToLower(w)) {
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
		return matchRelativeDate(firstNonEmpty(vals), op, n.Value)
	default:
		// Unknown operator: do not exclude the book.
		return true
	}
}

func fieldValues(b model.Book, field string) []string {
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
	case "amazonRating":
		if m.AmazonRating != nil {
			return []string{strconv.FormatFloat(*m.AmazonRating, 'f', -1, 64)}
		}
	}
	return nil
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

// value for within_last / older_than is typically {"amount":30,"unit":"days"} or "30d".
func matchRelativeDate(have, op string, value any) bool {
	t, ok := parseDate(have)
	if !ok {
		return false
	}
	now := time.Now()
	amount, unit := relative(value)
	var d time.Duration
	switch strings.ToLower(unit) {
	case "day", "days":
		d = time.Duration(amount) * 24 * time.Hour
	case "week", "weeks":
		d = time.Duration(amount) * 7 * 24 * time.Hour
	case "month", "months":
		d = time.Duration(amount) * 30 * 24 * time.Hour
	case "year", "years":
		d = time.Duration(amount) * 365 * 24 * time.Hour
	case "hour", "hours":
		d = time.Duration(amount) * time.Hour
	default:
		d = time.Duration(amount) * 24 * time.Hour
	}
	switch op {
	case "within_last":
		return !t.Before(now.Add(-d))
	case "older_than":
		return t.Before(now.Add(-d))
	case "this_period":
		u := strings.ToLower(stringify(value))
		switch u {
		case "year":
			return t.Year() == now.Year()
		case "month":
			return t.Year() == now.Year() && t.Month() == now.Month()
		default:
			_, weekHave := t.ISOWeek()
			_, weekNow := now.ISOWeek()
			return t.Year() == now.Year() && weekHave == weekNow
		}
	}
	return false
}

func relative(v any) (int, string) {
	switch t := v.(type) {
	case map[string]any:
		n, _ := asNumber(t["amount"])
		unit := stringify(t["unit"])
		if unit == "" {
			unit = stringify(t["period"])
		}
		if unit == "" {
			unit = "days"
		}
		return int(n), unit
	case float64:
		return int(t), "days"
	case string:
		s := strings.TrimSpace(t)
		i := 0
		for i < len(s) && (s[i] >= '0' && s[i] <= '9') {
			i++
		}
		n := 0
		if i > 0 {
			n, _ = strconv.Atoi(s[:i])
		}
		unit := strings.TrimSpace(s[i:])
		if unit == "" {
			unit = "days"
		}
		return n, unit
	default:
		if n, ok := asNumber(v); ok {
			return int(n), "days"
		}
		return 0, "days"
	}
}
