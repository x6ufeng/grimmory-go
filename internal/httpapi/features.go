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
	settings, err := s.loadAppSettings(ctx)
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
