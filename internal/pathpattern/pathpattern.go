// Package pathpattern resolves Grimmory library file naming patterns
// ({title}/{authors}/… and optional <…> blocks) for move-after-metadata.
package pathpattern

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	optionalBlock = regexp.MustCompile(`<([^<>]*)>`)
	placeholder   = regexp.MustCompile(`\{([^}:]+)(?::([^}]+))?\}`)
	invalidChars  = regexp.MustCompile(`[\\/:*?"<>|]`)
	controlChars  = regexp.MustCompile(`[\x00-\x1f]`)
)

// Input is the metadata used to fill placeholders.
type Input struct {
	Title           string
	Subtitle        string
	Authors         []string
	SeriesName      string
	SeriesNumber    *float64
	PublishedDate   string // YYYY-MM-DD preferred
	Language        string
	Publisher       string
	ISBN13          string
	ISBN10          string
	CurrentFilename string
	FolderBased     bool
}

// Resolve turns pattern into a relative path (may include directories).
// Empty/blank pattern falls back to {currentFilename}.
func Resolve(pattern string, in Input) string {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		pattern = "{currentFilename}"
	}
	if strings.HasSuffix(pattern, "/") || strings.HasSuffix(pattern, "\\") {
		pattern += "{currentFilename}"
	}

	filename := strings.TrimSpace(in.CurrentFilename)
	filenameBase := filename
	ext := ""
	if !in.FolderBased {
		if i := strings.LastIndex(filename, "."); i > 0 {
			filenameBase = filename[:i]
			ext = sanitize(filename[i+1:])
		}
	}
	title := sanitize(in.Title)
	if title == "" {
		title = sanitize(filenameBase)
	}
	authors := sanitize(strings.Join(in.Authors, ", "))
	year := ""
	if len(in.PublishedDate) >= 4 {
		year = sanitize(in.PublishedDate[:4])
	}
	seriesIndex := ""
	if in.SeriesNumber != nil {
		n := *in.SeriesNumber
		if n == float64(int64(n)) {
			seriesIndex = sanitize(pad2(int(n)))
		} else {
			seriesIndex = sanitize(formatSeriesFloat(n))
		}
	}
	isbn := in.ISBN13
	if isbn == "" {
		isbn = in.ISBN10
	}
	values := map[string]string{
		"authors":         authors,
		"title":           truncate(title, 200),
		"subtitle":        truncate(sanitize(in.Subtitle), 200),
		"year":            year,
		"series":          truncate(sanitize(in.SeriesName), 200),
		"seriesIndex":     seriesIndex,
		"language":        sanitize(in.Language),
		"publisher":       truncate(sanitize(in.Publisher), 200),
		"isbn":            sanitize(isbn),
		"currentFilename": filename,
		"extension":       ext,
	}

	resolved := expandOptional(pattern, values)
	resolved = expandPlaceholders(resolved, values)
	if strings.TrimSpace(resolved) == "" || isExtensionOnly(resolved) {
		resolved = values["currentFilename"]
		if resolved == "" {
			resolved = "untitled"
		}
	} else if !in.FolderBased && !strings.Contains(pattern, "{extension}") &&
		!strings.Contains(pattern, "{currentFilename}") && ext != "" {
		resolved += "." + ext
	}
	cleaned := filepath.ToSlash(filepath.Clean(resolved))
	cleaned = strings.TrimLeft(cleaned, "/")
	for strings.HasPrefix(cleaned, "../") || cleaned == ".." {
		cleaned = strings.TrimPrefix(cleaned, "../")
		cleaned = strings.TrimPrefix(cleaned, "..")
	}
	if cleaned == "" || cleaned == "." {
		return "untitled"
	}
	return cleaned
}

// SafeJoin joins rel onto root and verifies the resulting path stays within root.
func SafeJoin(root, rel string) (string, error) {
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", err
	}
	target := filepath.Join(absRoot, filepath.FromSlash(rel))
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if absTarget != absRoot && !strings.HasPrefix(absTarget, absRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes root %q", rel, root)
	}
	return absTarget, nil
}

func expandOptional(pattern string, values map[string]string) string {
	return optionalBlock.ReplaceAllStringFunc(pattern, func(block string) string {
		inner := block[1 : len(block)-1]
		primary, fallback, hasFallback := strings.Cut(inner, "|")
		if allPresent(primary, values) {
			return expandPlaceholders(primary, values)
		}
		if hasFallback {
			return expandPlaceholders(fallback, values)
		}
		return ""
	})
}

func expandPlaceholders(s string, values map[string]string) string {
	return placeholder.ReplaceAllStringFunc(s, func(m string) string {
		sub := placeholder.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		name := sub[1]
		val, ok := values[name]
		if !ok {
			return m
		}
		if len(sub) > 2 && sub[2] != "" {
			val = applyModifier(val, sub[2])
		}
		return val
	})
}

func allPresent(block string, values map[string]string) bool {
	matches := placeholder.FindAllStringSubmatch(block, -1)
	if len(matches) == 0 {
		return true
	}
	for _, m := range matches {
		if strings.TrimSpace(values[m[1]]) == "" {
			return false
		}
	}
	return true
}

func applyModifier(val, mod string) string {
	mod = strings.ToLower(strings.TrimSpace(mod))
	switch mod {
	case "upper":
		return strings.ToUpper(val)
	case "lower":
		return strings.ToLower(val)
	case "first":
		parts := splitAuthors(val)
		if len(parts) > 0 {
			return parts[0]
		}
		return val
	}
	return val
}

func splitAuthors(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func sanitize(s string) string {
	s = strings.TrimSpace(s)
	s = controlChars.ReplaceAllString(s, "")
	s = invalidChars.ReplaceAllString(s, "_")
	s = strings.ReplaceAll(s, "..", "_")
	s = strings.Join(strings.Fields(s), " ")
	return s
}

func truncate(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for len(s) > maxBytes {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return strings.TrimSpace(s)
}

func pad2(n int) string {
	if n < 10 && n >= 0 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func formatSeriesFloat(n float64) string {
	intPart := int(n)
	s := strconv.FormatFloat(n, 'f', -1, 64)
	dot := strings.IndexByte(s, '.')
	dec := ""
	if dot >= 0 {
		dec = s[dot:]
	}
	return pad2(intPart) + dec
}

func isExtensionOnly(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, ".") && !strings.Contains(s[1:], "/") && !strings.Contains(s[1:], ".")
}
