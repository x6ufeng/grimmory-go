// Package kobo implements the Kobo Store metadata provider.
//
// Page fetching usually goes through the kobo-fetcher sidecar (Python +
// curl_cffi Safari TLS fingerprints) because kobo.com's Cloudflare bot
// management rejects ordinary Go/Java/curl TLS clients with 403.
// HTML/JSON parsing is done here, ported from the user's Grimmory
// KoboParser (v3.5.1 fork).
package kobo

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	BaseURL      = "https://www.kobo.com/"
	DefaultStore = "us/en"
	coverBase    = "https://cdn.kobo.com/book-images/"
	maxResults   = 10
	detailLimit  = 3
)

var (
	storePattern     = regexp.MustCompile(`^[a-z]{2}/[a-z]{2}$`)
	numberPattern    = regexp.MustCompile(`(\d+(?:[.,]\d+)?)`)
	coverSizePattern = regexp.MustCompile(`(book-images/[0-9a-fA-F-]+)/\d+/\d+(?:/\d+)?/(?:True|False)/`)
	nextDataPattern  = regexp.MustCompile(`(?s)<script id="__NEXT_DATA__" type="application/json">(.*?)</script>`)
	isbn13Pattern    = regexp.MustCompile(`^97[89]\d{10}$`)
)

// Result is a Kobo Store metadata hit, mapped onto Grimmory fields.
type Result struct {
	Provider      string
	Title         string
	Subtitle      string
	Authors       []string
	Publisher     string
	PublishedDate string
	Description   string
	SeriesName    string
	SeriesNumber  *float64
	ISBN13        string
	Language      string
	PageCount     *int
	Categories    []string
	ThumbnailURL  string
	ExternalURL   string
}

// NormalizeStore returns a "{country}/{language}" store path, or DefaultStore.
func NormalizeStore(store string) string {
	s := strings.ToLower(strings.TrimSpace(store))
	if storePattern.MatchString(s) {
		return s
	}
	return DefaultStore
}

// SearchURL builds a Kobo store search URL (spaces as %20, fcmedia=Book).
func SearchURL(store, query string) string {
	store = NormalizeStore(store)
	q := url.QueryEscape(query)
	q = strings.ReplaceAll(q, "+", "%20")
	return BaseURL + store + "/search?query=" + q + "&fcmedia=Book"
}

// ParseSearchPage reads Next.js __NEXT_DATA__ items from a search listing.
func ParseSearchPage(htmlPage, store string) []Result {
	if htmlPage == "" {
		return nil
	}
	m := nextDataPattern.FindStringSubmatch(htmlPage)
	if m == nil {
		return nil
	}
	var root any
	if err := json.Unmarshal([]byte(m[1]), &root); err != nil {
		return nil
	}
	items := dig(root, "props", "pageProps", "searchResultSSR", "Items")
	arr, _ := items.([]any)
	store = NormalizeStore(store)
	var out []Result
	for _, item := range arr {
		obj, _ := item.(map[string]any)
		if obj == nil {
			continue
		}
		book, _ := obj["Book"].(map[string]any)
		if book == nil {
			continue
		}
		if md := fromSearchBook(book, store); md != nil {
			out = append(out, *md)
		}
	}
	return out
}

func fromSearchBook(b map[string]any, store string) *Result {
	title := textMap(b, "Title")
	slug := textMap(b, "Slug")
	if title == "" || slug == "" {
		return nil
	}
	var authors []string
	if roles, ok := b["ContributorRoles"].([]any); ok {
		for _, r := range roles {
			rm, _ := r.(map[string]any)
			name := textMap(rm, "Name")
			role := textMap(rm, "Role")
			if name != "" && (role == "" || strings.EqualFold(role, "Author")) && !containsFold(authors, name) {
				authors = append(authors, name)
			}
		}
	}
	if len(authors) == 0 {
		if c := textMap(b, "Contributors"); c != "" {
			for _, a := range strings.Split(c, ",") {
				a = strings.TrimSpace(a)
				if a != "" {
					authors = append(authors, a)
				}
			}
		}
	}
	subtitle := textMap(b, "Subtitle")
	if subtitle == title {
		subtitle = ""
	}
	var seriesNumber *float64
	if v, ok := b["SeriesNumberFloat"]; ok {
		if f, ok := asFloat(v); ok {
			seriesNumber = &f
		}
	}
	if seriesNumber == nil {
		seriesNumber = parseNumber(textMap(b, "SeriesNumber"))
	}
	desc := cleanHTML(textMap(b, "Description"))
	imageID := textMap(b, "ImageId")
	isbn := textMap(b, "ISBN")
	seriesName := textMap(b, "SeriesName")
	if seriesName == "" {
		seriesNumber = nil
	}
	md := &Result{
		Provider:      "Kobo",
		Title:         title,
		Subtitle:      subtitle,
		Authors:       authors,
		Publisher:     textMap(b, "PublisherName"),
		PublishedDate: parseDate(textMap(b, "PublicationDate")),
		Description:   desc,
		SeriesName:    seriesName,
		SeriesNumber:  seriesNumber,
		ISBN13:        isbn13OrEmpty(isbn),
		Language:      normalizeLanguage(textMap(b, "Language")),
		ExternalURL:   BaseURL + store + "/ebook/" + slug,
	}
	if imageID != "" {
		md.ThumbnailURL = coverBase + imageID + "/" + slug + ".jpg"
	}
	return md
}

// ParseProductPage handles both the classic (schema.org + HTML) layout and
// the newer Next.js RSC layout used first on the Japanese store.
func ParseProductPage(htmlPage, pageURL string) *Result {
	if htmlPage == "" {
		return nil
	}
	if strings.Contains(htmlPage, `data-testid="book-title"`) && strings.Contains(htmlPage, "self.__next_f.push") {
		if md := parseNextProductPage(htmlPage, pageURL); md != nil {
			return md
		}
	}
	if !strings.Contains(htmlPage, "data-kobo-gizmo-config") {
		return nil
	}
	return parseClassicProductPage(htmlPage, pageURL)
}

func parseClassicProductPage(htmlPage, pageURL string) *Result {
	cfg := extractGizmoConfig(htmlPage)
	if cfg == "" {
		return nil
	}
	var wrap map[string]any
	if err := json.Unmarshal([]byte(cfg), &wrap); err != nil {
		return nil
	}
	var book map[string]any
	switch g := wrap["googleBook"].(type) {
	case string:
		if err := json.Unmarshal([]byte(g), &book); err != nil {
			return nil
		}
	case map[string]any:
		book = g
	default:
		return nil
	}
	if book == nil {
		return nil
	}
	work, _ := book["workExample"].(map[string]any)
	if work == nil {
		work = map[string]any{}
	}

	title := textBetween(htmlPage, `<h1 class="title product-field">`, `</h1>`)
	if title == "" {
		title = innerText(htmlPage, `<h1 class="title product-field">`, `</h1>`)
	}
	if title == "" {
		title = textMap(book, "name")
	}
	if title == "" {
		return nil
	}

	subtitle := textBetween(htmlPage, `class="subtitle product-field">`, `</`)
	if subtitle == "" {
		subtitle = textMap(work, "alternativeHeadline")
	}
	if subtitle == title {
		subtitle = ""
	}

	authors := contributorLinks(htmlPage, `class="visible-contributors"`)
	if len(authors) == 0 {
		authors = jsonAuthors(book["author"])
	}

	var seriesName string
	var seriesNumber *float64
	if i := strings.Index(htmlPage, `class="series product-field"`); i >= 0 {
		chunk := htmlPage[i:]
		if j := strings.Index(chunk, `</span></span>`); j > 0 && j < 2000 {
			chunk = chunk[:j+len(`</span></span>`)]
		}
		if k := strings.Index(chunk, `class="product-sequence-field"`); k >= 0 {
			seriesName = firstAnchorText(chunk[k:])
		}
		if k := strings.Index(chunk, `class="sequenced-name-prefix"`); k >= 0 {
			end := strings.Index(chunk[k:], "</span>")
			if end > 0 {
				seriesNumber = parseNumber(stripTags(chunk[k : k+end]))
			}
		}
	}

	var desc string
	if i := strings.Index(htmlPage, `data-full-synopsis`); i >= 0 {
		rest := htmlPage[i:]
		gt := strings.Index(rest, ">")
		if gt >= 0 {
			rest = rest[gt+1:]
			if end := strings.Index(strings.ToLower(rest), "</div>"); end >= 0 {
				desc = cleanHTML(rest[:end])
			}
		}
	}
	if desc == "" {
		desc = textMap(work, "description")
	}

	var categories []string
	if g, ok := book["genre"].([]any); ok {
		for _, x := range g {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				categories = append(categories, strings.TrimSpace(s))
			}
		}
	}

	var pages *int
	if v, ok := book["numberOfPages"]; ok {
		if f, ok := asFloat(v); ok && f > 0 {
			n := int(f)
			pages = &n
		}
	}

	cover := textMap(work, "image")
	if cover == "" {
		cover = metaContent(htmlPage, "og:image")
	}
	cover = unsizedCover(cover)

	ext := metaContent(htmlPage, "og:url")
	if ext == "" {
		ext = textMap(book, "url")
	}
	if ext == "" && pageURL != "" {
		ext = stripQuery(pageURL)
	}

	pub, _ := book["publisher"].(map[string]any)
	return &Result{
		Provider:      "Kobo",
		Title:         title,
		Subtitle:      subtitle,
		Authors:       authors,
		Publisher:     textMap(pub, "name"),
		PublishedDate: parseDate(textMap(work, "datePublished")),
		Description:   desc,
		SeriesName:    seriesName,
		SeriesNumber:  ifName(seriesName, seriesNumber),
		ISBN13:        isbn13OrEmpty(textMap(work, "isbn")),
		PageCount:     pages,
		Language:      normalizeLanguage(textMap(book, "inLanguage")),
		Categories:    categories,
		ThumbnailURL:  cover,
		ExternalURL:   ext,
	}
}

func parseNextProductPage(htmlPage, pageURL string) *Result {
	payload := collectNextPayload(htmlPage)
	if payload == "" {
		return nil
	}
	rows := textRows(payload)
	var details map[string]any
	idx := 0
	for {
		i := strings.Index(payload[idx:], `"itemDetails":`)
		if i < 0 {
			break
		}
		i += idx + len(`"itemDetails":`)
		for i < len(payload) && unicode.IsSpace(rune(payload[i])) {
			i++
		}
		end := matchingBracket(payload, i)
		idx = i
		if end < 0 {
			continue
		}
		var n map[string]any
		if err := json.Unmarshal([]byte(payload[i:end+1]), &n); err != nil {
			continue
		}
		if meta, ok := n["metadata"].(map[string]any); ok && meta != nil {
			details = n
			break
		}
	}
	if details == nil {
		return nil
	}
	meta, _ := details["metadata"].(map[string]any)
	title := resolve(textMap(meta, "title"), rows)
	if title == "" {
		title = attrTaggedText(htmlPage, `data-testid="book-title"`)
	}
	if title == "" {
		return nil
	}
	subtitle := resolve(textMap(meta, "subtitle"), rows)
	if subtitle == title {
		subtitle = ""
	}
	var authors []string
	if contrib, ok := details["contributors"].([]any); ok {
		for _, c := range contrib {
			cm, _ := c.(map[string]any)
			name := textMap(cm, "name")
			typ := textMap(cm, "type")
			if name != "" && (typ == "" || strings.EqualFold(typ, "Author")) && !containsFold(authors, name) {
				authors = append(authors, name)
			}
		}
	}
	series, _ := meta["series"].(map[string]any)
	seriesName := textMap(series, "name")
	var seriesNumber *float64
	if seriesName != "" {
		seriesNumber = parseNumber(textMap(series, "number"))
	}
	desc := resolve(textMap(meta, "description"), rows)
	if desc != "" {
		desc = cleanHTML(desc)
	}
	locale := strings.ToLower(htmlLang(htmlPage))
	var categories []string
	if paths, ok := details["browseCategories"].([]any); ok {
		for _, p := range paths {
			pm, _ := p.(map[string]any)
			cats, _ := pm["categories"].([]any)
			for _, cat := range cats {
				cm, _ := cat.(map[string]any)
				name, _ := cm["name"].(map[string]any)
				if n := localisedName(name, locale); n != "" {
					categories = append(categories, n)
				}
			}
		}
	}
	image, _ := meta["image"].(map[string]any)
	var cover string
	if textMap(image, "imageId") != "" && textMap(image, "imageFile") != "" {
		cover = coverBase + textMap(image, "imageId") + "/" + textMap(image, "imageFile")
	}
	ext := ""
	if pageURL != "" {
		ext = stripQuery(pageURL)
	}
	if ext == "" {
		ext = canonicalHref(htmlPage)
	}
	pub, _ := details["publisher"].(map[string]any)
	return &Result{
		Provider:      "Kobo",
		Title:         title,
		Subtitle:      subtitle,
		Authors:       authors,
		Publisher:     textMap(pub, "publisher"),
		PublishedDate: parseDate(textMap(meta, "publicationDate")),
		Description:   desc,
		SeriesName:    seriesName,
		SeriesNumber:  seriesNumber,
		ISBN13:        isbn13OrEmpty(textMap(meta, "isbn")),
		Language:      normalizeLanguage(textMap(meta, "languageCode")),
		Categories:    categories,
		ThumbnailURL:  cover,
		ExternalURL:   ext,
	}
}

func collectNextPayload(htmlPage string) string {
	var b strings.Builder
	from := 0
	const needle = "self.__next_f.push("
	for {
		i := strings.Index(htmlPage[from:], needle)
		if i < 0 {
			break
		}
		start := from + i + len(needle)
		end := matchingBracket(htmlPage, start)
		from = start
		if end < 0 {
			break
		}
		var chunk []any
		if err := json.Unmarshal([]byte(htmlPage[start:end+1]), &chunk); err != nil {
			from = end
			continue
		}
		if len(chunk) > 1 {
			if n, ok := asFloat(chunk[0]); ok && int(n) == 1 {
				if s, ok := chunk[1].(string); ok {
					b.WriteString(s)
				}
			}
		}
		from = end
	}
	return b.String()
}

// textRows parses RSC rows of the form "<hex id>:T<hex byte length>,<text>".
func textRows(payload string) map[string]string {
	data := []byte(payload)
	rows := map[string]string{}
	pos := 0
	for pos < len(data) {
		p := pos
		for p < len(data) && isHex(data[p]) {
			p++
		}
		if p > pos && p+1 < len(data) && data[p] == ':' && data[p+1] == 'T' {
			q := p + 2
			for q < len(data) && isHex(data[q]) {
				q++
			}
			if q > p+2 && q < len(data) && data[q] == ',' {
				n, err := strconv.ParseInt(string(data[p+2:q]), 16, 64)
				if err == nil {
					end := q + 1 + int(n)
					if end > len(data) {
						end = len(data)
					}
					rows[string(data[pos:p])] = string(data[q+1 : end])
					pos = end
					continue
				}
			}
		}
		nl := pos
		for nl < len(data) && data[nl] != '\n' {
			nl++
		}
		pos = nl + 1
	}
	return rows
}

func resolve(value string, rows map[string]string) string {
	if value == "" || !strings.HasPrefix(value, "$") {
		return value
	}
	if strings.HasPrefix(value, "$$") {
		return value[1:]
	}
	v := rows[value[1:]]
	if strings.TrimSpace(v) == "" {
		return ""
	}
	return v
}

func localisedName(name map[string]any, locale string) string {
	if name == nil {
		return ""
	}
	tr, _ := name["translations"].(map[string]any)
	lang := locale
	if i := strings.Index(locale, "-"); i >= 0 {
		lang = locale[:i]
	}
	lower := map[string]string{}
	for k, v := range tr {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			lower[strings.ToLower(k)] = s
		}
	}
	if locale != "" && lower[locale] != "" {
		return lower[locale]
	}
	if lang != "" && lower[lang] != "" {
		return lower[lang]
	}
	if lang != "" {
		for k, v := range lower {
			if strings.HasPrefix(k, lang+"-") {
				return v
			}
		}
	}
	return textMap(name, "default")
}

// MatchingBracket returns the index of the bracket that closes the JSON
// array or object starting at start, string-aware; -1 if none.
func MatchingBracket(s string, start int) int { return matchingBracket(s, start) }

func matchingBracket(s string, start int) int {
	if start >= len(s) || (s[start] != '[' && s[start] != '{') {
		return -1
	}
	depth := 0
	inString := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			if c == '\\' {
				i++
			} else if c == '"' {
				inString = false
			}
		} else if c == '"' {
			inString = true
		} else if c == '[' || c == '{' {
			depth++
		} else if c == ']' || c == '}' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func Merge(detail, summary Result) Result {
	if detail.Title == "" {
		detail.Title = summary.Title
	}
	if detail.Subtitle == "" {
		detail.Subtitle = summary.Subtitle
	}
	if len(detail.Authors) == 0 {
		detail.Authors = summary.Authors
	}
	if detail.Publisher == "" {
		detail.Publisher = summary.Publisher
	}
	if detail.PublishedDate == "" {
		detail.PublishedDate = summary.PublishedDate
	}
	if detail.Description == "" {
		detail.Description = summary.Description
	}
	if detail.SeriesName == "" {
		detail.SeriesName = summary.SeriesName
		detail.SeriesNumber = summary.SeriesNumber
	} else if detail.SeriesNumber == nil && detail.SeriesName == summary.SeriesName {
		detail.SeriesNumber = summary.SeriesNumber
	}
	if detail.ISBN13 == "" {
		detail.ISBN13 = summary.ISBN13
	}
	if detail.Language == "" {
		detail.Language = summary.Language
	}
	if detail.ThumbnailURL == "" {
		detail.ThumbnailURL = summary.ThumbnailURL
	}
	if detail.ExternalURL == "" {
		detail.ExternalURL = summary.ExternalURL
	}
	if len(detail.Categories) == 0 {
		detail.Categories = summary.Categories
	}
	if detail.PageCount == nil {
		detail.PageCount = summary.PageCount
	}
	return detail
}

func extractGizmoConfig(htmlPage string) string {
	const key = "data-kobo-gizmo-config="
	i := strings.Index(htmlPage, key)
	if i < 0 {
		return ""
	}
	rest := htmlPage[i+len(key):]
	if rest == "" {
		return ""
	}
	quote := rest[0]
	if quote != '"' && quote != '\'' {
		return ""
	}
	rest = rest[1:]
	j := strings.IndexByte(rest, quote)
	if j < 0 {
		return ""
	}
	return html.UnescapeString(rest[:j])
}

func contributorLinks(htmlPage, marker string) []string {
	i := strings.Index(htmlPage, marker)
	if i < 0 {
		return nil
	}
	chunk := htmlPage[i:]
	// Restrict to this span so series/other links are not collected as authors.
	if end := strings.Index(chunk, "</span>"); end > 0 {
		return allAnchorTexts(chunk[:end])
	}
	return allAnchorTexts(chunk)
}

func allAnchorTexts(s string) []string {
	var out []string
	lower := s
	for {
		i := strings.Index(strings.ToLower(lower), "<a ")
		if i < 0 {
			i = strings.Index(strings.ToLower(lower), "<a>")
		}
		if i < 0 {
			break
		}
		rest := lower[i:]
		gt := strings.Index(rest, ">")
		if gt < 0 {
			break
		}
		end := strings.Index(strings.ToLower(rest[gt+1:]), "</a>")
		if end < 0 {
			break
		}
		name := strings.TrimSpace(stripTags(rest[gt+1 : gt+1+end]))
		if name != "" && !containsFold(out, name) {
			out = append(out, name)
		}
		lower = rest[gt+1+end+4:]
	}
	return out
}

func firstAnchorText(s string) string {
	as := allAnchorTexts(s)
	if len(as) == 0 {
		return ""
	}
	return as[0]
}

func jsonAuthors(v any) []string {
	var out []string
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			if m, ok := x.(map[string]any); ok {
				if n := textMap(m, "name"); n != "" {
					out = append(out, n)
				}
			}
		}
	case map[string]any:
		if n := textMap(t, "name"); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func textBetween(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	rest := s[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		return ""
	}
	return strings.TrimSpace(stripTags(rest[:j]))
}

func innerText(s, start, end string) string { return textBetween(s, start, end) }

func metaContent(htmlPage, prop string) string {
	// <meta property="og:url" content="...">
	for _, pat := range []string{
		`property="` + prop + `"`,
		`property='` + prop + `'`,
		`name="` + prop + `"`,
	} {
		i := strings.Index(htmlPage, pat)
		if i < 0 {
			continue
		}
		window := htmlPage
		// find the enclosing tag
		lt := strings.LastIndex(htmlPage[:i], "<")
		gt := strings.Index(htmlPage[i:], ">")
		if lt >= 0 && gt >= 0 {
			window = htmlPage[lt : i+gt]
		}
		for _, q := range []string{`content="`, `content='`} {
			j := strings.Index(window, q)
			if j >= 0 {
				rest := window[j+len(q):]
				if k := strings.IndexByte(rest, q[len(q)-1]); k >= 0 {
					return html.UnescapeString(rest[:k])
				}
			}
		}
	}
	return ""
}

func canonicalHref(htmlPage string) string {
	i := strings.Index(strings.ToLower(htmlPage), `rel="canonical"`)
	if i < 0 {
		i = strings.Index(strings.ToLower(htmlPage), `rel='canonical'`)
	}
	if i < 0 {
		return ""
	}
	lt := strings.LastIndex(htmlPage[:i], "<")
	gt := strings.Index(htmlPage[i:], ">")
	if lt < 0 || gt < 0 {
		return ""
	}
	tag := htmlPage[lt : i+gt]
	for _, q := range []string{`href="`, `href='`} {
		j := strings.Index(tag, q)
		if j >= 0 {
			rest := tag[j+len(q):]
			if k := strings.IndexByte(rest, q[len(q)-1]); k >= 0 {
				return html.UnescapeString(rest[:k])
			}
		}
	}
	return ""
}

func htmlLang(htmlPage string) string {
	i := strings.Index(strings.ToLower(htmlPage), "<html")
	if i < 0 {
		return ""
	}
	gt := strings.Index(htmlPage[i:], ">")
	if gt < 0 {
		return ""
	}
	tag := htmlPage[i : i+gt]
	for _, q := range []string{`lang="`, `lang='`} {
		j := strings.Index(tag, q)
		if j >= 0 {
			rest := tag[j+len(q):]
			if k := strings.IndexByte(rest, q[len(q)-1]); k >= 0 {
				return rest[:k]
			}
		}
	}
	return ""
}

func attrTaggedText(htmlPage, attr string) string {
	i := strings.Index(htmlPage, attr)
	if i < 0 {
		return ""
	}
	gt := strings.Index(htmlPage[i:], ">")
	if gt < 0 {
		return ""
	}
	rest := htmlPage[i+gt+1:]
	end := strings.Index(rest, "</")
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(stripTags(rest[:end]))
}

func unsizedCover(cover string) string {
	if strings.TrimSpace(cover) == "" {
		return ""
	}
	return coverSizePattern.ReplaceAllString(cover, "$1/")
}

func stripQuery(u string) string {
	if i := strings.Index(u, "?"); i >= 0 {
		return u[:i]
	}
	return u
}

func cleanHTML(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	// Drop script/style and keep a basic tag set, close enough to Jsoup Safelist.basic().
	s = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`).ReplaceAllString(s, "")
	s = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`).ReplaceAllString(s, "")
	s = regexp.MustCompile(`(?is)</?(?:html|head|body|div|span|section|article)[^>]*>`).ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return s
}

func stripTags(s string) string {
	s = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(s)
}

func parseNumber(s string) *float64 {
	if s == "" {
		return nil
	}
	m := numberPattern.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
	if err != nil {
		return nil
	}
	return &f
}

func isbn13OrEmpty(s string) string {
	s = strings.TrimSpace(s)
	if isbn13Pattern.MatchString(s) {
		return s
	}
	return ""
}

func normalizeLanguage(lang string) string {
	if lang == "" {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(lang))
}

func parseDate(s string) string {
	if s == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.Format("2006-01-02")
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Format("2006-01-02")
	}
	// 2003-08-26T00:00:00.0000000Z has 7 fractional digits; trim to date.
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		if _, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return s[:10]
		}
	}
	return ""
}

func ifName(name string, n *float64) *float64 {
	if name == "" {
		return nil
	}
	return n
}

func textMap(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case json.Number:
		return t.String()
	case float64:
		return strings.TrimSpace(strconv.FormatFloat(t, 'f', -1, 64))
	default:
		return ""
	}
}

func asFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(t, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func dig(v any, keys ...string) any {
	cur := v
	for _, k := range keys {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[k]
	}
	return cur
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func isHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// CleanISBN keeps digits (and X for ISBN-10).
func CleanISBN(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) || r == 'X' || r == 'x' {
			if r == 'x' {
				r = 'X'
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}
