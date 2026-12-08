// Package goodreads implements a Goodreads metadata provider the same way
// upstream Grimmory does: public autocomplete + ISBN redirect, then an
// unofficial AppSync GraphQL query used by the Goodreads website.
//
// There is no supported official Goodreads API for this use. The GraphQL
// endpoint and key may change without notice, and requests can be rate
// limited or blocked. Results are cached briefly. Ratings and review
// counts are copied only when the response includes them; nothing is invented.
package goodreads

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	externalURL     = "https://www.goodreads.com/book/show/"
	graphqlEndpoint = "https://kxbwmqov6jgg3daaamb744ycu4.appsync-api.us-east-1.amazonaws.com/graphql"
	// Same public AppSync key the Goodreads site (and upstream Grimmory) uses.
	apiKey           = "da2-qadjawzt4vafhfci5we3sf65pe"
	autocompleteURL  = "https://www.goodreads.com/book/auto_complete?format=json&q="
	isbnURL          = "https://www.goodreads.com/book/isbn/"
	detailFetchLimit = 3
	cacheTTL         = 15 * time.Minute
	userAgent        = "Mozilla/5.0 (X11; Linux x86_64; rv:154.0) Gecko/20100101 Firefox/154.0"
)

const graphqlQuery = `query getBookPageData($legacyBookId: Int!) {
  getBookByLegacyId(legacyId: $legacyBookId) {
    title
    description
    imageUrl
    primaryContributorEdge { node { name } }
    secondaryContributorEdges { node { name } }
    bookSeries { userPosition series { title } }
    bookGenres { genre { name } }
    details {
      numPages
      publicationTime
      publisher
      isbn
      isbn13
      language { name }
    }
    work {
      stats { averageRating ratingsCount }
    }
  }
}`

var idInPath = regexp.MustCompile(`/book/show/([0-9]+)`)

// Result is a Goodreads metadata hit.
type Result struct {
	Provider      string
	GoodreadsID   string
	Title         string
	Subtitle      string
	Authors       []string
	Publisher     string
	PublishedDate string
	Description   string
	SeriesName    string
	SeriesNumber  *float64
	ISBN13        string
	ISBN10        string
	Language      string
	PageCount     *int
	Categories    []string
	ThumbnailURL  string
	ExternalURL   string
	Rating        *float64
	ReviewCount   *int
}

type cacheEntry struct {
	at   time.Time
	hits []Result
}

var (
	cacheMu sync.Mutex
	cache   = map[string]cacheEntry{}
)

// Client talks to Goodreads public endpoints. Tests may swap HTTP and disable cache.
type Client struct {
	HTTP            *http.Client
	Now             func() time.Time
	Cache           bool
	GraphQLEndpoint string
	AutocompleteURL string
	ISBNURL         string
}

func (c *Client) graphqlURL() string {
	if c.GraphQLEndpoint != "" {
		return c.GraphQLEndpoint
	}
	return graphqlEndpoint
}

func (c *Client) autocompleteBase() string {
	if c.AutocompleteURL != "" {
		return c.AutocompleteURL
	}
	return autocompleteURL
}

func (c *Client) isbnBase() string {
	if c.ISBNURL != "" {
		return c.ISBNURL
	}
	return isbnURL
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Search looks up by ISBN first, then title autocomplete (up to 3 detailed hits).
func (c *Client) Search(ctx context.Context, title, author, isbn string) ([]Result, error) {
	isbn = digits(isbn)
	key := "q:" + isbn + "|" + strings.ToLower(strings.TrimSpace(title)) + "|" + strings.ToLower(strings.TrimSpace(author))
	if c.Cache || c.HTTP == nil {
		if hits, ok := cacheGet(key, c.now()); ok {
			return hits, nil
		}
	}

	var out []Result
	seen := map[string]bool{}
	if len(isbn) == 10 || len(isbn) == 13 {
		if id, err := c.resolveISBN(ctx, isbn); err == nil && id != "" {
			if r, err := c.FetchID(ctx, id); err == nil && r != nil {
				out = append(out, *r)
				seen[id] = true
			} else if err != nil {
				slog.Warn("goodreads: ISBN detail failed, falling back to title search", "err", err)
			}
		} else if err != nil {
			slog.Warn("goodreads: ISBN lookup failed", "err", err)
		}
	}

	term := strings.TrimSpace(title)
	if term != "" {
		ids, err := c.autocomplete(ctx, term)
		if err != nil && len(out) == 0 {
			return nil, err
		}
		for _, id := range ids {
			if len(out) >= detailFetchLimit {
				break
			}
			if seen[id] {
				continue
			}
			r, err := c.FetchID(ctx, id)
			if err != nil {
				slog.Warn("goodreads: detail fetch failed", "id", id, "err", err)
				continue
			}
			if r != nil {
				out = append(out, *r)
				seen[id] = true
			}
		}
	}
	if (c.Cache || c.HTTP == nil) && len(out) > 0 {
		cachePut(key, out, c.now())
	}
	return out, nil
}

// FetchID loads one book by numeric Goodreads legacy id.
func (c *Client) FetchID(ctx context.Context, id string) (*Result, error) {
	id = numericID(id)
	if id == "" {
		return nil, fmt.Errorf("invalid Goodreads id")
	}
	ck := "id:" + id
	if c.Cache || c.HTTP == nil {
		if hits, ok := cacheGet(ck, c.now()); ok && len(hits) == 1 {
			return &hits[0], nil
		}
	}
	legacy, err := strconv.Atoi(id)
	if err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(map[string]any{
		"operationName": "getBookPageData",
		"variables":     map[string]any{"legacyBookId": legacy},
		"query":         graphqlQuery,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.graphqlURL(), strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 399 {
		return nil, fmt.Errorf("goodreads graphql HTTP %d", resp.StatusCode)
	}
	r, err := ParseGraphQL(body, id)
	if err != nil {
		return nil, err
	}
	if r != nil && (c.Cache || c.HTTP == nil) {
		cachePut(ck, []Result{*r}, c.now())
	}
	return r, nil
}

func (c *Client) resolveISBN(ctx context.Context, isbn string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.isbnBase()+isbn, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	u := ""
	if resp.Request != nil && resp.Request.URL != nil {
		u = resp.Request.URL.Path
	}
	if loc := resp.Header.Get("Location"); loc != "" && u == "" {
		u = loc
	}
	m := idInPath.FindStringSubmatch(u)
	if m == nil {
		return "", fmt.Errorf("isbn %s did not resolve to a Goodreads book", isbn)
	}
	return m[1], nil
}

func (c *Client) autocomplete(ctx context.Context, term string) ([]string, error) {
	u := c.autocompleteBase() + url.QueryEscape(term)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 399 {
		return nil, fmt.Errorf("goodreads autocomplete HTTP %d", resp.StatusCode)
	}
	return ParseAutocomplete(body), nil
}

// ParseAutocomplete extracts book IDs from the public autocomplete JSON.
func ParseAutocomplete(body []byte) []string {
	var entries []struct {
		BookID string `json:"bookId"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil
	}
	var ids []string
	for _, e := range entries {
		if id := numericID(e.BookID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// ParseGraphQL maps a getBookByLegacyId response onto Result. No fields are invented.
func ParseGraphQL(body []byte, id string) (*Result, error) {
	var root struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
		Data struct {
			Book json.RawMessage `json:"getBookByLegacyId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, err
	}
	if len(root.Errors) > 0 {
		return nil, fmt.Errorf("goodreads graphql: %s", root.Errors[0].Message)
	}
	if len(root.Data.Book) == 0 || string(root.Data.Book) == "null" {
		return nil, nil
	}
	return parseBookNode(root.Data.Book, id)
}

func parseBookNode(raw json.RawMessage, id string) (*Result, error) {
	var n map[string]any
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, err
	}
	full := text(n["title"])
	title, subtitle := splitTitle(full)
	r := &Result{
		Provider:     "Goodreads",
		GoodreadsID:  numericID(id),
		Title:        title,
		Subtitle:     subtitle,
		Description:  text(n["description"]),
		ThumbnailURL: text(n["imageUrl"]),
		ExternalURL:  externalURL + numericID(id),
		Authors:      authorsOf(n),
		Categories:   genresOf(n),
	}
	if series, num := seriesOf(n); series != "" {
		r.SeriesName = series
		r.SeriesNumber = num
	}
	if d, ok := n["details"].(map[string]any); ok {
		r.Publisher = text(d["publisher"])
		r.ISBN10 = text(d["isbn"])
		r.ISBN13 = text(d["isbn13"])
		if p := intText(d["numPages"]); p != nil {
			r.PageCount = p
		}
		r.PublishedDate = pubDate(d["publicationTime"])
		if lang, ok := d["language"].(map[string]any); ok {
			r.Language = normalizeLang(text(lang["name"]))
		}
	}
	if work, ok := n["work"].(map[string]any); ok {
		if stats, ok := work["stats"].(map[string]any); ok {
			if f, ok := floatText(stats["averageRating"]); ok {
				r.Rating = &f
			}
			if c := intText(stats["ratingsCount"]); c != nil {
				r.ReviewCount = c
			}
		}
	}
	if r.Title == "" {
		return nil, nil
	}
	return r, nil
}

func authorsOf(n map[string]any) []string {
	var out []string
	if edge, ok := n["primaryContributorEdge"].(map[string]any); ok {
		if node, ok := edge["node"].(map[string]any); ok {
			if name := text(node["name"]); name != "" {
				out = append(out, name)
			}
		}
	}
	if edges, ok := n["secondaryContributorEdges"].([]any); ok {
		for _, e := range edges {
			em, _ := e.(map[string]any)
			node, _ := em["node"].(map[string]any)
			if name := text(node["name"]); name != "" {
				out = append(out, name)
			}
		}
	}
	return out
}

func genresOf(n map[string]any) []string {
	arr, _ := n["bookGenres"].([]any)
	var out []string
	for _, g := range arr {
		gm, _ := g.(map[string]any)
		genre, _ := gm["genre"].(map[string]any)
		if name := text(genre["name"]); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func seriesOf(n map[string]any) (string, *float64) {
	arr, _ := n["bookSeries"].([]any)
	if len(arr) == 0 {
		return "", nil
	}
	first, _ := arr[0].(map[string]any)
	series, _ := first["series"].(map[string]any)
	name := text(series["title"])
	var num *float64
	if f, ok := floatText(first["userPosition"]); ok {
		num = &f
	}
	return name, num
}

func splitTitle(full string) (string, string) {
	full = strings.TrimSpace(full)
	if full == "" || full == "null" {
		return "", ""
	}
	if i := strings.Index(full, ":"); i >= 0 {
		return strings.TrimSpace(full[:i]), strings.TrimSpace(full[i+1:])
	}
	return full, ""
}

func pubDate(v any) string {
	var millis int64
	switch t := v.(type) {
	case float64:
		millis = int64(t)
	case json.Number:
		f, err := t.Float64()
		if err != nil {
			return ""
		}
		millis = int64(f)
	case string:
		if t == "" || t == "null" {
			return ""
		}
		f, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return ""
		}
		millis = int64(f)
	default:
		return ""
	}
	if millis <= 0 {
		return ""
	}
	return time.UnixMilli(millis).UTC().Format("2006-01-02")
}

func normalizeLang(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	switch strings.ToLower(s) {
	case "english", "en":
		return "en"
	case "chinese", "chinese, simplified", "simplified chinese", "mandarin", "zh", "zh-cn", "zh_cn":
		return "zh"
	case "chinese, traditional", "traditional chinese", "zh-tw", "zh_tw", "zh-hant":
		return "zh-TW"
	case "japanese", "ja", "jp":
		return "ja"
	case "french", "fr":
		return "fr"
	case "german", "de":
		return "de"
	case "spanish", "es":
		return "es"
	case "korean", "ko":
		return "ko"
	default:
		return s
	}
}

func text(v any) string {
	if v == nil {
		return ""
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	if s == "<nil>" || s == "null" {
		return ""
	}
	return s
}

func intText(v any) *int {
	f, ok := floatText(v)
	if !ok {
		return nil
	}
	n := int(f)
	return &n
}

func floatText(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case string:
		t = strings.TrimSpace(t)
		if t == "" || t == "null" {
			return 0, false
		}
		f, err := strconv.ParseFloat(t, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func numericID(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.Split(s, "-")[0]
	s = strings.Split(s, ".")[0]
	if _, err := strconv.ParseInt(s, 10, 64); err != nil {
		return ""
	}
	return s
}

func digits(s string) string {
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

func cacheGet(key string, now time.Time) ([]Result, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	e, ok := cache[key]
	if !ok || now.Sub(e.at) > cacheTTL {
		return nil, false
	}
	return e.hits, true
}

func cachePut(key string, hits []Result, now time.Time) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if len(cache) > 500 {
		cache = map[string]cacheEntry{}
	}
	cache[key] = cacheEntry{at: now, hits: hits}
}
