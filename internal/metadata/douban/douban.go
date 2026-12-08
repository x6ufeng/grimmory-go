// Package douban implements a Douban Book metadata provider matching upstream
// Grimmory's DoubanBookParser (search via window.__DATA__ + HTML detail page).
package douban

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"
)

const (
	defaultSearchBaseURL = "https://search.douban.com/book/subject_search?search_text="
	defaultBookBaseURL   = "https://book.douban.com/subject/"
	userAgent            = "Mozilla/5.0 (X11; Linux x86_64; rv:154.0) Gecko/20100101 Firefox/154.0"
	detailFetchLimit     = 3
)

var subjectIDRe = regexp.MustCompile(`/subject/(\d+)`)

// Result is a Douban Book metadata hit.
type Result struct {
	Provider      string
	DoubanID      string
	Title         string
	Subtitle      string
	Authors       []string
	Publisher     string
	PublishedDate string
	Description   string
	SeriesName    string
	ISBN13        string
	ISBN10        string
	Language      string
	PageCount     *int
	Categories    []string
	ThumbnailURL  string
	ExternalURL   string
	Rating        *float64 // 0-5 scale (Douban 0-10 divided by 2)
	ReviewCount   *int
}

// Client queries Douban Book search and subject detail pages.
type Client struct {
	HTTP          *http.Client
	SearchBaseURL string
	BookBaseURL   string
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *Client) searchBase() string {
	if c.SearchBaseURL != "" {
		return c.SearchBaseURL
	}
	return defaultSearchBaseURL
}

func (c *Client) bookBase() string {
	if c.BookBaseURL != "" {
		return c.BookBaseURL
	}
	return defaultBookBaseURL
}

func (c *Client) fetchHTML(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("douban HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// Search queries Douban Book and enriches up to 3 top results from detail pages.
func (c *Client) Search(ctx context.Context, title, author, isbn string) ([]Result, error) {
	term := buildQueryTerm(title, author, isbn)
	if term == "" {
		return []Result{}, nil
	}
	u := c.searchBase() + url.QueryEscape(term)
	body, err := c.fetchHTML(ctx, u)
	if err != nil {
		return nil, err
	}
	hits := ParseSearchHTML(body)
	if len(hits) == 0 {
		return []Result{}, nil
	}
	out := make([]Result, 0, minInt(len(hits), detailFetchLimit))
	for i := 0; i < len(hits) && i < detailFetchLimit; i++ {
		h := hits[i]
		if h.DoubanID != "" {
			if det, err := c.FetchID(ctx, h.DoubanID); err == nil && det != nil {
				mergeResult(det, &h)
				out = append(out, *det)
				continue
			}
		}
		out = append(out, h)
	}
	return out, nil
}

// FetchID loads and parses a single Douban subject page.
func (c *Client) FetchID(ctx context.Context, doubanID string) (*Result, error) {
	doubanID = strings.TrimSpace(doubanID)
	if doubanID == "" {
		return nil, fmt.Errorf("empty douban id")
	}
	body, err := c.fetchHTML(ctx, c.bookBase()+doubanID+"/")
	if err != nil {
		return nil, err
	}
	return ParseDetailHTML(body, doubanID)
}

func mergeResult(dst, fallback *Result) {
	if dst.ThumbnailURL == "" {
		dst.ThumbnailURL = fallback.ThumbnailURL
	}
	if len(dst.Authors) == 0 {
		dst.Authors = fallback.Authors
	}
	if dst.Publisher == "" {
		dst.Publisher = fallback.Publisher
	}
	if dst.PublishedDate == "" {
		dst.PublishedDate = fallback.PublishedDate
	}
	if dst.Rating == nil {
		dst.Rating = fallback.Rating
	}
}

func buildQueryTerm(title, author, isbn string) string {
	d := digitsOnly(isbn)
	if len(d) == 10 || len(d) == 13 {
		return d
	}
	parts := []string{}
	if t := strings.TrimSpace(title); t != "" {
		parts = append(parts, t)
	}
	if a := strings.TrimSpace(author); a != "" {
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// ParseSearchHTML extracts search results from window.__DATA__ in Douban's search HTML.
func ParseSearchHTML(body []byte) []Result {
	idx := bytes.Index(body, []byte("window.__DATA__"))
	if idx < 0 {
		return nil
	}
	rest := body[idx:]
	eq := bytes.IndexByte(rest, '=')
	if eq < 0 {
		return nil
	}
	rest = bytes.TrimSpace(rest[eq+1:])
	var payload struct {
		Items []struct {
			Title    string `json:"title"`
			URL      string `json:"url"`
			CoverURL string `json:"cover_url"`
			Abstract string `json:"abstract"`
			Rating   *struct {
				Value float64 `json:"value"`
			} `json:"rating"`
		} `json:"items"`
	}
	dec := json.NewDecoder(bytes.NewReader(rest))
	if err := dec.Decode(&payload); err != nil {
		return nil
	}
	out := make([]Result, 0, len(payload.Items))
	for _, it := range payload.Items {
		title := strings.TrimSpace(it.Title)
		id := ""
		if m := subjectIDRe.FindStringSubmatch(it.URL); len(m) == 2 {
			id = m[1]
		}
		if title == "" || id == "" {
			continue
		}
		r := Result{
			Provider:     "Douban",
			DoubanID:     id,
			Title:        title,
			ThumbnailURL: httpsURL(it.CoverURL),
			ExternalURL:  defaultBookBaseURL + id,
		}
		if it.Abstract != "" {
			parts := strings.Split(it.Abstract, " / ")
			if len(parts) >= 4 {
				for _, a := range parts[:len(parts)-3] {
					if a = strings.TrimSpace(a); a != "" {
						r.Authors = append(r.Authors, a)
					}
				}
				r.Publisher = strings.TrimSpace(parts[len(parts)-3])
				r.PublishedDate = normalizeDate(parts[len(parts)-2])
			} else if len(parts) >= 2 {
				if a := strings.TrimSpace(parts[0]); a != "" {
					r.Authors = []string{a}
				}
				if len(parts) >= 3 {
					r.Publisher = strings.TrimSpace(parts[1])
				}
			}
		}
		if it.Rating != nil && it.Rating.Value > 0 {
			v := it.Rating.Value / 2.0
			r.Rating = &v
		}
		out = append(out, r)
	}
	return out
}

// ParseDetailHTML parses a Douban subject page HTML into Result.
func ParseDetailHTML(body []byte, doubanID string) (*Result, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r := &Result{
		Provider:    "Douban",
		DoubanID:    doubanID,
		ExternalURL: defaultBookBaseURL + doubanID,
	}

	if wrapper := findByID(doc, "wrapper"); wrapper != nil {
		if h1 := findFirstTag(wrapper, "h1"); h1 != nil {
			r.Title = strings.TrimSpace(textContent(h1))
		}
	}
	if mainpic := findByID(doc, "mainpic"); mainpic != nil {
		if img := findFirstTag(mainpic, "img"); img != nil {
			r.ThumbnailURL = httpsURL(attrVal(img, "src"))
		}
	}

	if infoEl := findByID(doc, "info"); infoEl != nil {
		parseInfoBlock(infoEl, r)
	}

	if linkReport := findByID(doc, "link-report"); linkReport != nil {
		if intro := findFirstClass(linkReport, "intro"); intro != nil {
			r.Description = strings.TrimSpace(textContent(intro))
		}
	}

	if rn := findFirstTagAndClass(doc, "strong", "rating_num"); rn != nil {
		if f, err := strconv.ParseFloat(strings.TrimSpace(textContent(rn)), 64); err == nil && f > 0 {
			v := f / 2.0
			r.Rating = &v
		}
	}
	if votes := findFirstAttr(doc, "span", "property", "v:votes"); votes != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(textContent(votes))); err == nil && n >= 0 {
			r.ReviewCount = &n
		}
	}

	if tagsEl := findByID(doc, "db-tags-section"); tagsEl != nil {
		seen := map[string]bool{}
		for _, a := range findAllClass(tagsEl, "tag") {
			t := strings.TrimSpace(textContent(a))
			if t != "" && !seen[strings.ToLower(t)] {
				seen[strings.ToLower(t)] = true
				r.Categories = append(r.Categories, t)
				if len(r.Categories) >= 8 {
					break
				}
			}
		}
	}

	if r.Title == "" {
		return nil, nil
	}
	return r, nil
}

func parseInfoBlock(infoEl *html.Node, r *Result) {
	// Walk top-level children of #info to pair labels (<span class="pl">Label:</span>) with values.
	var label string
	var buf strings.Builder
	var links []string

	flush := func() {
		lbl := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(label, ":"), "："))
		val := strings.Join(strings.Fields(buf.String()), " ")
		switch lbl {
		case "作者", "译者":
			if len(links) > 0 {
				r.Authors = append(r.Authors, links...)
			} else if val != "" {
				r.Authors = append(r.Authors, val)
			}
		case "出版社":
			if r.Publisher == "" {
				if len(links) > 0 {
					r.Publisher = links[0]
				} else {
					r.Publisher = val
				}
			}
		case "副标题":
			if r.Subtitle == "" {
				r.Subtitle = val
			}
		case "出版年":
			if r.PublishedDate == "" {
				r.PublishedDate = normalizeDate(val)
			}
		case "页数":
			if r.PageCount == nil {
				if n, err := strconv.Atoi(digitsOnly(val)); err == nil && n > 0 {
					r.PageCount = &n
				}
			}
		case "ISBN":
			d := digitsOnly(val)
			if len(d) == 13 {
				r.ISBN13 = d
			} else if len(d) == 10 {
				r.ISBN10 = d
			}
		case "丛书":
			if r.SeriesName == "" {
				if len(links) > 0 {
					r.SeriesName = links[0]
				} else {
					r.SeriesName = val
				}
			}
		}
		label = ""
		buf.Reset()
		links = nil
	}

	for c := infoEl.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "br" {
			if label != "" {
				flush()
			}
			continue
		}
		if c.Type == html.ElementNode && c.Data == "span" && hasClass(c, "pl") {
			if label != "" {
				flush()
			}
			label = textContent(c)
			continue
		}
		if label == "" {
			continue
		}
		if c.Type == html.ElementNode && c.Data == "a" {
			if t := strings.TrimSpace(textContent(c)); t != "" {
				links = append(links, t)
			}
		}
		buf.WriteString(textContent(c))
	}
	if label != "" {
		flush()
	}
}

func normalizeDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.NewReplacer("/", "-", "年", "-", "月", "-", "日", "").Replace(s)
	parts := strings.Split(strings.Trim(s, "-"), "-")
	if len(parts) == 0 || len(parts[0]) != 4 {
		return ""
	}
	if _, err := strconv.Atoi(parts[0]); err != nil {
		return ""
	}
	m, d := "01", "01"
	if len(parts) >= 2 && parts[1] != "" {
		if v, err := strconv.Atoi(parts[1]); err == nil && v >= 1 && v <= 12 {
			m = fmt.Sprintf("%02d", v)
		}
	}
	if len(parts) >= 3 && parts[2] != "" {
		if v, err := strconv.Atoi(parts[2]); err == nil && v >= 1 && v <= 31 {
			d = fmt.Sprintf("%02d", v)
		}
	}
	return parts[0] + "-" + m + "-" + d
}

func httpsURL(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

func digitsOnly(s string) string {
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func findByID(n *html.Node, id string) *html.Node {
	if n.Type == html.ElementNode && attrVal(n, "id") == id {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if res := findByID(c, id); res != nil {
			return res
		}
	}
	return nil
}

func findFirstTag(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if res := findFirstTag(c, tag); res != nil {
			return res
		}
	}
	return nil
}

func findFirstClass(n *html.Node, cls string) *html.Node {
	if n.Type == html.ElementNode && hasClass(n, cls) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if res := findFirstClass(c, cls); res != nil {
			return res
		}
	}
	return nil
}

func findFirstTagAndClass(n *html.Node, tag, cls string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag && hasClass(n, cls) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if res := findFirstTagAndClass(c, tag, cls); res != nil {
			return res
		}
	}
	return nil
}

func findFirstAttr(n *html.Node, tag, key, val string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag && attrVal(n, key) == val {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if res := findFirstAttr(c, tag, key, val); res != nil {
			return res
		}
	}
	return nil
}

func findAllClass(n *html.Node, cls string) []*html.Node {
	var out []*html.Node
	if n.Type == html.ElementNode && hasClass(n, cls) {
		out = append(out, n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, findAllClass(c, cls)...)
	}
	return out
}

func attrVal(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, cls string) bool {
	for _, c := range strings.Fields(attrVal(n, "class")) {
		if c == cls {
			return true
		}
	}
	return false
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}
