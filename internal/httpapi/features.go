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

func (s *Server) koboStore(ctx context.Context) string {
	store := s.Cfg.KoboStore
	settings, err := s.Store.ListAppSettings(ctx)
	if err != nil {
		return metadata.DefaultKoboStore
	}
	if mps, ok := settings["metadataProviderSettings"].(map[string]any); ok {
		if k, ok := mps["kobo"].(map[string]any); ok {
			if s, ok := k["store"].(string); ok && s != "" {
				store = s
			}
		}
	}
	if store == "" {
		store = metadata.DefaultKoboStore
	}
	return store
}

func (s *Server) searchMetadata(ctx context.Context, title, author, isbn, provider string) ([]metadata.Info, error) {
	return metadata.SearchCtx(ctx, title, author, isbn, provider, s.koboStore(ctx))
}

func (s *Server) enrichAppSettings(ctx context.Context, settings map[string]any) map[string]any {
	if settings == nil {
		settings = map[string]any{}
	}
	mps, _ := settings["metadataProviderSettings"].(map[string]any)
	if mps == nil {
		mps = map[string]any{}
	}
	kobo, _ := mps["kobo"].(map[string]any)
	if kobo == nil {
		kobo = map[string]any{}
	}
	if _, ok := kobo["enabled"]; !ok {
		kobo["enabled"] = s.Cfg.KoboFetcherURL != ""
	}
	if store, _ := kobo["store"].(string); store == "" {
		if s.Cfg.KoboStore != "" {
			kobo["store"] = s.Cfg.KoboStore
		} else {
			kobo["store"] = "us/en"
		}
	}
	mps["kobo"] = kobo
	if _, ok := mps["goodReads"]; !ok {
		if _, ok2 := mps["goodreads"]; !ok2 {
			mps["goodReads"] = map[string]any{"enabled": true}
		}
	}
	if _, ok := mps["google"]; !ok {
		mps["google"] = map[string]any{"enabled": true}
	}
	if _, ok := mps["openLibrary"]; !ok {
		mps["openLibrary"] = map[string]any{"enabled": true}
	}
	settings["metadataProviderSettings"] = mps
	return settings
}
