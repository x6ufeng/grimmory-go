package kobo

import (
	"context"
	"log/slog"
	"strings"
)

// Client looks up books on a Kobo Store (tw/zh, jp/ja, us/en, …).
type Client struct {
	Fetcher Fetcher
	Store   string
}

// Search looks up by ISBN first (exact product or exact ISBN on a listing),
// then by "title author" and title-only, matching the Java KoboParser flow.
func (c *Client) Search(ctx context.Context, title, author, isbn string, enrichLimit int) ([]Result, error) {
	if enrichLimit <= 0 {
		enrichLimit = detailLimit
	}
	store := NormalizeStore(firstNonEmpty(c.Store, c.Fetcher.Store))
	c.Fetcher.Store = store

	isbn = CleanISBN(isbn)
	if len(isbn) == 13 || len(isbn) == 10 {
		slog.Info("kobo: searching by ISBN", "store", store, "isbn", isbn)
		page, err := c.Fetcher.Get(ctx, SearchURL(store, isbn))
		if err == nil && page != nil {
			if product := ParseProductPage(page.Body, page.URL); product != nil {
				return []Result{*product}, nil
			}
			var exact []Result
			for _, m := range ParseSearchPage(page.Body, store) {
				if m.ISBN13 == isbn {
					exact = append(exact, m)
				}
			}
			if len(exact) > 0 {
				return c.enrich(ctx, exact, enrichLimit), nil
			}
		} else if err != nil {
			slog.Warn("kobo: ISBN fetch failed", "err", err)
		}
	}

	title, author = strings.TrimSpace(title), strings.TrimSpace(author)
	if title == "" && author == "" {
		return nil, nil
	}
	var queries []string
	if title != "" && author != "" {
		queries = append(queries, title+" "+author)
	}
	if title != "" {
		queries = append(queries, title)
	} else {
		queries = append(queries, author)
	}
	for _, q := range queries {
		slog.Info("kobo: searching", "store", store, "query", q)
		page, err := c.Fetcher.Get(ctx, SearchURL(store, q))
		if err != nil || page == nil {
			if err != nil {
				return nil, err
			}
			return nil, nil
		}
		if product := ParseProductPage(page.Body, page.URL); product != nil {
			return []Result{*product}, nil
		}
		results := ParseSearchPage(page.Body, store)
		if len(results) > 0 {
			if len(results) > maxResults {
				results = results[:maxResults]
			}
			return c.enrich(ctx, results, enrichLimit), nil
		}
	}
	return nil, nil
}

func (c *Client) enrich(ctx context.Context, results []Result, detailLimit int) []Result {
	out := make([]Result, 0, len(results))
	for i, summary := range results {
		if i < detailLimit && summary.ExternalURL != "" {
			page, err := c.Fetcher.Get(ctx, summary.ExternalURL)
			if err == nil && page != nil {
				if d := ParseProductPage(page.Body, page.URL); d != nil {
					out = append(out, Merge(*d, summary))
					continue
				}
			}
		}
		out = append(out, summary)
	}
	return out
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}
