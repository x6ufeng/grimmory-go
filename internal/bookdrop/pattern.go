// Package bookdrop implements BookDrop filename pattern extraction
// compatible with the original Grimmory FilenamePatternExtractor.
package bookdrop

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

var (
	placeholderRE = regexp.MustCompile(`\{(\w+)(?::(.*?))?\}|\*`)
	authorSplitRE = regexp.MustCompile(`[,;&]`)
)

type placeholderCfg struct {
	regex string
	field string
}

var placeholderConfigs = map[string]placeholderCfg{
	"SeriesName":   {`(.+?)`, "seriesName"},
	"Title":        {`(.+?)`, "title"},
	"Subtitle":     {`(.+?)`, "subtitle"},
	"Authors":      {`(.+?)`, "authors"},
	"SeriesNumber": {`(\d+(?:\.\d+)?)`, "seriesNumber"},
	"Published":    {`(.+?)`, "publishedDate"},
	"Publisher":    {`(.+?)`, "publisher"},
	"Language":     {`([a-zA-Z]+)`, "language"},
	"SeriesTotal":  {`(\d+)`, "seriesTotal"},
	"ISBN10":       {`(\d{9}[0-9Xx])`, "isbn10"},
	"ISBN13":       {`([0-9]{13})`, "isbn13"},
	"ASIN":         {`(B[A-Za-z0-9]{9}|\d{9}[0-9Xx])`, "asin"},
}

type parsedPattern struct {
	re    *regexp.Regexp
	order []string // placeholder names, possibly with :format
}

// ExtractFromFilename parses basename with a Grimmory-style pattern.
// Returns nil metadata when the pattern does not match.
func ExtractFromFilename(filename, pattern string) (*model.BookMetadata, error) {
	parsed, err := parsePattern(pattern)
	if err != nil || parsed == nil {
		return nil, err
	}
	baseName := filepath.Base(filename)
	base := strings.TrimSuffix(baseName, filepath.Ext(baseName))
	m := parsed.re.FindStringSubmatch(base)
	if m == nil {
		return nil, nil
	}
	md := &model.BookMetadata{}
	for i, nameFmt := range parsed.order {
		if i+1 >= len(m) {
			break
		}
		name, format, _ := strings.Cut(nameFmt, ":")
		if name == "*" {
			continue
		}
		val := strings.TrimSpace(m[i+1])
		if val == "" {
			continue
		}
		applyPlaceholder(md, name, val, format)
	}
	return md, nil
}

func parsePattern(pattern string) (*parsedPattern, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil, nil
	}
	matches := placeholderRE.FindAllStringSubmatchIndex(pattern, -1)
	if len(matches) == 0 {
		// literal-only: require exact match of quoted pattern
		re, err := regexp.Compile("^" + regexp.QuoteMeta(pattern) + "$")
		if err != nil {
			return nil, err
		}
		return &parsedPattern{re: re}, nil
	}
	var b strings.Builder
	b.WriteString("^")
	order := make([]string, 0, len(matches))
	last := 0
	for i, loc := range matches {
		// loc: full start/end, group1 start/end, group2 start/end
		start, end := loc[0], loc[1]
		b.WriteString(regexp.QuoteMeta(pattern[last:start]))
		full := pattern[start:end]
		name := "*"
		format := ""
		if full != "*" {
			name = pattern[loc[2]:loc[3]]
			if loc[4] >= 0 {
				format = pattern[loc[4]:loc[5]]
			}
		}
		isLast := i == len(matches)-1
		hasAfter := end < len(pattern)
		greedy := isLast && !hasAfter
		var piece string
		switch {
		case name == "*":
			if greedy {
				piece = "(.+)"
			} else {
				piece = "(.+?)"
			}
		case name == "Published" && format != "":
			piece = "(" + dateFormatRegex(format) + ")"
		default:
			cfg, ok := placeholderConfigs[name]
			if !ok {
				if greedy {
					piece = "(.+)"
				} else {
					piece = "(.+?)"
				}
			} else if greedy && cfg.regex == `(.+?)` {
				piece = "(.+)"
			} else {
				piece = cfg.regex
			}
		}
		b.WriteString(piece)
		if format != "" {
			order = append(order, name+":"+format)
		} else {
			order = append(order, name)
		}
		last = end
	}
	b.WriteString(regexp.QuoteMeta(pattern[last:]))
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, err
	}
	return &parsedPattern{re: re, order: order}, nil
}

func dateFormatRegex(format string) string {
	var b strings.Builder
	i := 0
	for i < len(format) {
		switch {
		case strings.HasPrefix(format[i:], "yyyy"):
			b.WriteString(`\d{4}`)
			i += 4
		case strings.HasPrefix(format[i:], "yy"):
			b.WriteString(`\d{2}`)
			i += 2
		case strings.HasPrefix(format[i:], "MM"):
			b.WriteString(`\d{2}`)
			i += 2
		case format[i] == 'M':
			b.WriteString(`\d{1,2}`)
			i++
		case strings.HasPrefix(format[i:], "dd"):
			b.WriteString(`\d{2}`)
			i += 2
		case format[i] == 'd':
			b.WriteString(`\d{1,2}`)
			i++
		default:
			b.WriteString(regexp.QuoteMeta(string(format[i])))
			i++
		}
	}
	return b.String()
}

func applyPlaceholder(md *model.BookMetadata, name, value, format string) {
	switch name {
	case "SeriesName":
		md.SeriesName = value
	case "Title":
		md.Title = value
	case "Subtitle":
		md.Subtitle = value
	case "Authors":
		md.Authors = splitAuthors(value)
	case "SeriesNumber":
		if f, err := strconv.ParseFloat(value, 64); err == nil {
			md.SeriesNumber = &f
		}
	case "Published":
		if d := parsePublished(value, format); d != "" {
			md.PublishedDate = &d
		}
	case "Publisher":
		md.Publisher = value
	case "Language":
		md.Language = value
	case "SeriesTotal":
		if n, err := strconv.Atoi(value); err == nil {
			md.SeriesTotal = &n
		}
	case "ISBN10":
		md.Isbn10 = value
	case "ISBN13":
		md.Isbn13 = value
	case "ASIN":
		md.Asin = value
	}
}

func splitAuthors(value string) []string {
	parts := authorSplitRE.Split(value, -1)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parsePublished(value, format string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if format == "" {
		if len(value) == 4 && isAllDigits(value) {
			return value + "-01-01"
		}
		for _, layout := range []string{"2006-01-02", "2006/01/02", "20060102", "01-02-2006", "02-01-2006", "2006-01", "2006/01"} {
			if t, err := time.Parse(layout, value); err == nil {
				if layout == "2006-01" || layout == "2006/01" {
					return t.Format("2006-01") + "-01"
				}
				return t.Format("2006-01-02")
			}
		}
		return ""
	}
	// Limited format support for common tokens.
	goLayout := strings.NewReplacer("yyyy", "2006", "yy", "06", "MM", "01", "M", "1", "dd", "02", "d", "2").Replace(format)
	if t, err := time.Parse(goLayout, value); err == nil {
		if !strings.Contains(format, "d") && !strings.Contains(format, "D") {
			return t.Format("2006-01") + "-01"
		}
		return t.Format("2006-01-02")
	}
	return ""
}

func isAllDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// MergeMetadata copies non-empty fields from src into dst (BookDrop pattern/bulk semantics).
func MergeMetadata(dst, src *model.BookMetadata) {
	if dst == nil || src == nil {
		return
	}
	if src.SeriesName != "" {
		dst.SeriesName = src.SeriesName
	}
	if src.Title != "" {
		dst.Title = src.Title
	}
	if src.Subtitle != "" {
		dst.Subtitle = src.Subtitle
	}
	if len(src.Authors) > 0 {
		dst.Authors = append([]string{}, src.Authors...)
	}
	if src.SeriesNumber != nil {
		dst.SeriesNumber = src.SeriesNumber
	}
	if src.PublishedDate != nil {
		dst.PublishedDate = src.PublishedDate
	}
	if src.Publisher != "" {
		dst.Publisher = src.Publisher
	}
	if src.Language != "" {
		dst.Language = src.Language
	}
	if src.SeriesTotal != nil {
		dst.SeriesTotal = src.SeriesTotal
	}
	if src.Isbn10 != "" {
		dst.Isbn10 = src.Isbn10
	}
	if src.Isbn13 != "" {
		dst.Isbn13 = src.Isbn13
	}
	if src.Asin != "" {
		dst.Asin = src.Asin
	}
	if len(src.Categories) > 0 {
		dst.Categories = append([]string{}, src.Categories...)
	}
	if len(src.Moods) > 0 {
		dst.Moods = append([]string{}, src.Moods...)
	}
	if len(src.Tags) > 0 {
		dst.Tags = append([]string{}, src.Tags...)
	}
}
