package httpapi

import (
	"net/http"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/auth"
	"github.com/x6ufeng/grimmory-go/internal/ws"
)

func (s *Server) ensureHub() *ws.Hub {
	s.hubMu.Lock()
	defer s.hubMu.Unlock()
	if s.Hub == nil {
		h := ws.NewHub()
		if len(s.Cfg.AllowedOrigins) > 0 {
			h.OriginPatterns = s.Cfg.AllowedOrigins
		}
		s.Hub = h
	}
	return s.Hub
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	hub := s.ensureHub()
	hub.ServeHTTP(w, r, func(headers map[string]string) (int64, bool) {
		tok := headers["authorization"]
		tok = strings.TrimSpace(strings.TrimPrefix(tok, "Bearer"))
		tok = strings.TrimSpace(strings.TrimPrefix(tok, "bearer"))
		if tok == "" {
			tok = headers["login"] // some clients put token in login
		}
		if tok == "" {
			return 0, false
		}
		claims, err := auth.ParseAccessToken(s.Secret, tok)
		if err != nil {
			return 0, false
		}
		if s.Store != nil {
			if _, err := s.Store.GetUserByID(r.Context(), claims.UserID); err != nil {
				return 0, false
			}
		}
		return claims.UserID, true
	})
}
