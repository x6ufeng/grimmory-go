package kobo

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const safariUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"

// Page is a fetched kobo.com document (possibly after redirects).
type Page struct {
	Status     int
	URL        string
	Body       string
	Challenged bool
}

// Fetcher retrieves kobo.com pages. When FetcherURL is set, traffic goes
// through the kobo-fetcher sidecar (curl_cffi Safari fingerprints). A
// direct Go client is used only as a fallback and is usually rejected
// by Cloudflare with 403.
type Fetcher struct {
	FetcherURL string
	Store      string
	HTTP       *http.Client
}

func (f *Fetcher) lang() string {
	store := NormalizeStore(f.Store)
	if len(store) >= 5 {
		return store[3:]
	}
	return "en"
}

func (f *Fetcher) client() *http.Client {
	if f.HTTP != nil {
		return f.HTTP
	}
	return &http.Client{Timeout: 25 * time.Second}
}

// Get fetches url and follows redirects. Empty Body + error on hard failure.
func (f *Fetcher) Get(ctx context.Context, pageURL string) (*Page, error) {
	if strings.TrimSpace(f.FetcherURL) != "" {
		return f.getViaFetcher(ctx, pageURL)
	}
	return f.getDirect(ctx, pageURL)
}

func (f *Fetcher) getViaFetcher(ctx context.Context, pageURL string) (*Page, error) {
	base := strings.TrimRight(f.FetcherURL, "/")
	u := base + "/fetch?url=" + url.QueryEscape(pageURL)
	if lang := f.lang(); lang != "" {
		u += "&lang=" + url.QueryEscape(lang)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("kobo-fetcher: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	final := resp.Header.Get("X-Final-Url")
	if final == "" {
		final = pageURL
	}
	text := string(body)
	ch := resp.Header.Get("X-Kobo-Challenged") == "1" || isChallenge(resp.StatusCode, text)
	if ch {
		return &Page{Status: resp.StatusCode, URL: final, Body: text, Challenged: true},
			fmt.Errorf("kobo-fetcher answered 403 (Cloudflare challenge) for %s", pageURL)
	}
	if resp.StatusCode != 200 {
		return &Page{Status: resp.StatusCode, URL: final, Body: text},
			fmt.Errorf("kobo-fetcher: HTTP %d for %s", resp.StatusCode, pageURL)
	}
	return &Page{Status: resp.StatusCode, URL: final, Body: text}, nil
}

func (f *Fetcher) getDirect(ctx context.Context, pageURL string) (*Page, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", safariUA)
	req.Header.Set("Accept-Language", f.lang())
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := f.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	text := string(body)
	final := pageURL
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	if isChallenge(resp.StatusCode, text) {
		return &Page{Status: resp.StatusCode, URL: final, Body: text, Challenged: true},
			fmt.Errorf("kobo.com answered 403 (Cloudflare challenge) for %s; set KOBO_FETCHER_URL to the kobo-fetcher sidecar", pageURL)
	}
	if resp.StatusCode != 200 {
		return &Page{Status: resp.StatusCode, URL: final, Body: text},
			fmt.Errorf("kobo.com: HTTP %d for %s", resp.StatusCode, pageURL)
	}
	return &Page{Status: 200, URL: final, Body: text}, nil
}

func isChallenge(status int, text string) bool {
	if status != 403 && status != 429 && status != 503 {
		return false
	}
	head := text
	if len(head) > 5000 {
		head = head[:5000]
	}
	return strings.Contains(head, "Challenged") || strings.Contains(head, "challenge-platform") || strings.Contains(head, "cf-chl")
}
