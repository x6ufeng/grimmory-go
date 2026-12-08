package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/metadata"
)

// magicFilter returns the GroupRule JSON for facet=shelf:magic:N or magicShelfId=.
func (s *Server) magicFilter(r *http.Request, userID int64) string {
	q := r.URL.Query()
	var id int64
	if v := q.Get("magicShelfId"); v != "" {
		id, _ = strconv.ParseInt(v, 10, 64)
	}
	if id == 0 {
		for _, facet := range q["facet"] {
			facet = strings.TrimSpace(facet)
			if strings.HasPrefix(facet, "shelf:magic:") {
				id, _ = strconv.ParseInt(strings.TrimPrefix(facet, "shelf:magic:"), 10, 64)
			}
		}
	}
	if id == 0 {
		return ""
	}
	m, err := s.Store.GetMagicShelf(r.Context(), id, userID)
	if err != nil || m == nil {
		return ""
	}
	return string(m.FilterJson)
}

func (s *Server) searchOptions(ctx context.Context) metadata.SearchOptions {
	opts := metadata.SearchOptions{
		KoboStore: firstNonEmpty(s.Cfg.KoboStore, metadata.DefaultKoboStore),
	}
	settings, err := s.loadAppSettings(ctx)
	if err != nil {
		return opts
	}
	if mps, ok := settings["metadataProviderSettings"].(map[string]any); ok {
		if k, ok := mps["kobo"].(map[string]any); ok {
			if st, ok := k["store"].(string); ok && st != "" {
				opts.KoboStore = st
			}
		}
		if g, ok := mps["google"].(map[string]any); ok {
			if key, ok := g["apiKey"].(string); ok {
				opts.GoogleAPIKey = key
			}
			if lang, ok := g["language"].(string); ok {
				opts.GoogleLanguage = lang
			}
		}
	}
	return opts
}

func (s *Server) enabledMetadataProviders(ctx context.Context) []string {
	settings, err := s.loadAppSettings(ctx)
	if err != nil {
		return []string{"Google", "OpenLibrary"}
	}
	mps, _ := settings["metadataProviderSettings"].(map[string]any)
	if mps == nil {
		return []string{"Google", "OpenLibrary"}
	}
	order := []struct {
		key string
		id  string
	}{
		{"google", "Google"},
		{"openLibrary", "OpenLibrary"},
		{"goodReads", "GoodReads"},
		{"douban", "Douban"},
		{"kobo", "Kobo"},
	}
	var out []string
	for _, p := range order {
		if cfg, ok := mps[p.key].(map[string]any); ok {
			if en, ok := cfg["enabled"].(bool); ok && en {
				out = append(out, p.id)
			}
		}
	}
	if len(out) == 0 {
		return []string{"Google", "OpenLibrary"}
	}
	return out
}

func (s *Server) koboStore(ctx context.Context) string {
	return s.searchOptions(ctx).KoboStore
}

func (s *Server) searchMetadata(ctx context.Context, title, author, isbn, provider string) ([]metadata.Info, error) {
	return metadata.SearchWithOptions(ctx, title, author, isbn, provider, s.searchOptions(ctx))
}
