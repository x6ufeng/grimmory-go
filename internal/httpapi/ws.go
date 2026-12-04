package httpapi

import (
	"net/http"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/auth"
	"github.com/x6ufeng/grimmory-go/internal/ws"
)

func (s *Server) ensureHub() *ws.Hub {
	if s.Hub == nil {
		s.Hub = ws.NewHub()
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
		return claims.UserID, true
	})
}
