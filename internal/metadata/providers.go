package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/metadata/douban"
	"github.com/x6ufeng/grimmory-go/internal/metadata/goodreads"
	"github.com/x6ufeng/grimmory-go/internal/metadata/kobo"
)

// SearchOptions configures per-request metadata provider parameters.
type SearchOptions struct {
	KoboStore      string
	GoogleAPIKey   string
	GoogleLanguage string
}

var httpClient = &http.Client{Timeout: 15 * time.Second}

// KoboFetcherURL, when set, is the kobo-fetcher sidecar base URL.
var KoboFetcherURL string

// DefaultKoboStore is used when settings do not pick a store.
var DefaultKoboStore = kobo.DefaultStore

// Search queries built-in providers (Google Books, Open Library, Goodreads, Douban, Kobo Store).
func Search(title, author, isbn, provider string) ([]Info, error) {
	return SearchWithOptions(context.Background(), title, author, isbn, provider, SearchOptions{})
}

// SearchCtx is Search with a context and optional Kobo store path (e.g. "tw/zh").
func SearchCtx(ctx context.Context, title, author, isbn, provider, koboStore string) ([]Info, error) {
	return SearchWithOptions(ctx, title, author, isbn, provider, SearchOptions{KoboStore: koboStore})
}

// SearchWithOptions queries the requested metadata provider with optional API key / locale settings.
func SearchWithOptions(ctx context.Context, title, author, isbn, provider string, opts SearchOptions) ([]Info, error) {
	provider = strings.ToUpper(strings.TrimSpace(provider))
	switch provider {
	case "KOBO", "KOBO_STORE", "KOBOSTORE":
		return SearchKobo(ctx, title, author, isbn, opts.KoboStore)
	case "GOODREADS", "GOOD_READS", "GOODREADS.COM":
		return SearchGoodreads(ctx, title, author, isbn)
	case "DOUBAN":
		return SearchDouban(ctx, title, author, isbn)
	case "GOOGLE", "GOOGLE_BOOKS", "":
		items, err := SearchGoogleWithOptions(ctx, title, author, isbn, opts)
		if err != nil && provider != "" {
			return nil, err
		}
		if len(items) > 0 || provider != "" {
			return items, err
		}
		return SearchOpenLibraryWithContext(ctx, title, author, isbn)
	case "OPENLIB", "OPEN_LIBRARY", "OPENLIBRARY":
		return SearchOpenLibraryWithContext(ctx, title, author, isbn)
	default:
		// Cut/unsupported providers (Amazon, Hardcover, ComicVine, Lubimyczytac, RanobeDB, Audible, AppleBooks)
		// return empty rather than silently faking Google Books results.
		return []Info{}, nil
	}
}

func SearchGoogle(title, author, isbn string) ([]Info, error) {
	return SearchGoogleWithOptions(context.Background(), title, author, isbn, SearchOptions{})
}

func SearchGoogleWithOptions(ctx context.Context, title, author, isbn string, opts SearchOptions) ([]Info, error) {
	q := ""
	if isbn != "" {
		q = "isbn:" + isbn
	} else {
		parts := []string{}
		if title != "" {
			parts = append(parts, "intitle:"+title)
		}
		if author != "" {
			parts = append(parts, "inauthor:"+author)
		}
		q = strings.Join(parts, "+")
	}
	if q == "" {
		return nil, nil
	}
	u := "https://www.googleapis.com/books/v1/volumes?maxResults=10&q=" + url.QueryEscape(q)
	if strings.TrimSpace(opts.GoogleLanguage) != "" {
		u += "&langRestrict=" + url.QueryEscape(strings.TrimSpace(opts.GoogleLanguage))
	}
	if strings.TrimSpace(opts.GoogleAPIKey) != "" {
		u += "&key=" + url.QueryEscape(strings.TrimSpace(opts.GoogleAPIKey))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("google books: %s: %s", resp.Status, b)
	}
	var payload struct {
		Items []struct {
			ID         string `json:"id"`
			VolumeInfo struct {
				Title       string   `json:"title"`
				Subtitle    string   `json:"subtitle"`
				Authors     []string `json:"authors"`
				Publisher   string   `json:"publisher"`
				Published   string   `json:"publishedDate"`
				Description string   `json:"description"`
				PageCount   int      `json:"pageCount"`
				Language    string   `json:"language"`
				Categories  []string `json:"categories"`
				Industry    []struct {
					Type       string `json:"type"`
					Identifier string `json:"identifier"`
				} `json:"industryIdentifiers"`
				ImageLinks struct {
					Thumbnail string `json:"thumbnail"`
					Small     string `json:"smallThumbnail"`
				} `json:"imageLinks"`
			} `json:"volumeInfo"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	var out []Info
	for _, it := range payload.Items {
		v := it.VolumeInfo
		info := Info{
			Title: v.Title, Subtitle: v.Subtitle, Authors: v.Authors, Publisher: v.Publisher,
			PublishedDate: trimDate(v.Published), Description: v.Description, Language: v.Language,
			Subjects: v.Categories, GoogleID: it.ID, Provider: "Google",
		}
		if v.PageCount > 0 {
			pc := v.PageCount
			info.PageCount = &pc
		}
		for _, id := range v.Industry {
			assignISBN(&info, id.Identifier)
		}
		coverURL := v.ImageLinks.Thumbnail
		if coverURL == "" {
			coverURL = v.ImageLinks.Small
		}
		if coverURL != "" {
			coverURL = strings.Replace(coverURL, "http://", "https://", 1)
			coverURL = strings.Replace(coverURL, "&edge=curl", "", 1)
			info.ThumbnailURL = coverURL
		}
		out = append(out, info)
	}
	if out == nil {
		out = []Info{}
	}
	return out, nil
}

func SearchOpenLibrary(title, author, isbn string) ([]Info, error) {
	return SearchOpenLibraryWithContext(context.Background(), title, author, isbn)
}

func SearchOpenLibraryWithContext(ctx context.Context, title, author, isbn string) ([]Info, error) {
	q := url.Values{}
	// ISBN alone is the most reliable OL query; combining title/author AND isbn often returns zero.
	if isbn != "" {
		q.Set("isbn", isbn)
	} else {
		if title != "" {
			q.Set("title", title)
		}
		if author != "" {
			q.Set("author", author)
		}
	}
	q.Set("limit", "10")
	u := "https://openlibrary.org/search.json?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("open library: %s", resp.Status)
	}
	var payload struct {
		Docs []struct {
			Key        string   `json:"key"`
			Title      string   `json:"title"`
			AuthorName []string `json:"author_name"`
			Publisher  []string `json:"publisher"`
			FirstPub   int      `json:"first_publish_year"`
			ISBN       []string `json:"isbn"`
			Language   []string `json:"language"`
			CoverID    int      `json:"cover_i"`
			Subject    []string `json:"subject"`
			Pages      int      `json:"number_of_pages_median"`
		} `json:"docs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	var out []Info
	for _, d := range payload.Docs {
		info := Info{Title: d.Title, Authors: d.AuthorName, Subjects: firstN(d.Subject, 8), OpenLibraryID: d.Key, Provider: "OpenLibrary"}
		if len(d.Publisher) > 0 {
			info.Publisher = d.Publisher[0]
		}
		if d.FirstPub > 0 {
			info.PublishedDate = fmt.Sprintf("%d-01-01", d.FirstPub)
		}
		if len(d.Language) > 0 {
			info.Language = d.Language[0]
		}
		if d.Pages > 0 {
			pc := d.Pages
			info.PageCount = &pc
		}
		for _, id := range d.ISBN {
			assignISBN(&info, id)
			if info.ISBN13 != "" && info.ISBN10 != "" {
				break
			}
		}
		if d.CoverID > 0 {
			info.ThumbnailURL = fmt.Sprintf("https://covers.openlibrary.org/b/id/%d-L.jpg", d.CoverID)
		}
		out = append(out, info)
	}
	if out == nil {
		out = []Info{}
	}
	return out, nil
}

func fetchBytes(u string) []byte {
	resp, err := httpClient.Get(u)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return b
}

func firstN(in []string, n int) []string {
	if len(in) > n {
		return in[:n]
	}
	return in
}

// SearchKobo looks up a title/author/ISBN on the configured Kobo Store.
func SearchKobo(ctx context.Context, title, author, isbn, store string) ([]Info, error) {
	if store == "" {
		store = DefaultKoboStore
	}
	c := kobo.Client{
		Store:   store,
		Fetcher: kobo.Fetcher{FetcherURL: KoboFetcherURL, Store: store},
	}
	hits, err := c.Search(ctx, title, author, isbn, 0)
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(hits))
	for _, h := range hits {
		out = append(out, koboToInfo(h))
	}
	return out, nil
}

func koboToInfo(h kobo.Result) Info {
	return Info{
		Title:         h.Title,
		Subtitle:      h.Subtitle,
		Authors:       h.Authors,
		Publisher:     h.Publisher,
		PublishedDate: h.PublishedDate,
		Description:   h.Description,
		Language:      h.Language,
		ISBN13:        h.ISBN13,
		SeriesName:    h.SeriesName,
		SeriesNumber:  h.SeriesNumber,
		PageCount:     h.PageCount,
		Subjects:      h.Categories,
		Provider:      "Kobo",
		ExternalURL:   h.ExternalURL,
		ThumbnailURL:  h.ThumbnailURL,
	}
}

// SearchDouban looks up a title/author/ISBN on Douban Book.
func SearchDouban(ctx context.Context, title, author, isbn string) ([]Info, error) {
	c := douban.Client{}
	hits, err := c.Search(ctx, title, author, isbn)
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(hits))
	for _, h := range hits {
		out = append(out, Info{
			Title:             h.Title,
			Subtitle:          h.Subtitle,
			Authors:           h.Authors,
			Publisher:         h.Publisher,
			PublishedDate:     h.PublishedDate,
			Description:       h.Description,
			Language:          h.Language,
			ISBN13:            h.ISBN13,
			ISBN10:            h.ISBN10,
			SeriesName:        h.SeriesName,
			PageCount:         h.PageCount,
			Subjects:          h.Categories,
			Provider:          "Douban",
			ExternalURL:       h.ExternalURL,
			ThumbnailURL:      h.ThumbnailURL,
			DoubanID:          h.DoubanID,
			DoubanRating:      h.Rating,
			DoubanReviewCount: h.ReviewCount,
		})
	}
	return out, nil
}

// SearchGoodreads looks up a title/ISBN on Goodreads (unofficial public endpoints).
func SearchGoodreads(ctx context.Context, title, author, isbn string) ([]Info, error) {
	c := goodreads.Client{Cache: true}
	hits, err := c.Search(ctx, title, author, isbn)
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(hits))
	for _, h := range hits {
		out = append(out, Info{
			Title:         h.Title,
			Subtitle:      h.Subtitle,
			Authors:       h.Authors,
			Publisher:     h.Publisher,
			PublishedDate: h.PublishedDate,
			Description:   h.Description,
			Language:      h.Language,
			ISBN13:        h.ISBN13,
			ISBN10:        h.ISBN10,
			SeriesName:    h.SeriesName,
			SeriesNumber:  h.SeriesNumber,
			PageCount:     h.PageCount,
			Subjects:      h.Categories,
			Provider:      "GoodReads",
			ExternalURL:   h.ExternalURL,
			ThumbnailURL:  h.ThumbnailURL,
			GoodreadsID:   h.GoodreadsID,
			Rating:        h.Rating,
			ReviewCount:   h.ReviewCount,
		})
	}
	return out, nil
}
