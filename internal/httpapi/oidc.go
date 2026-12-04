package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/store"
)

func (s *Server) oidcEnabled() bool {
	return !s.Cfg.OIDC.ForceDisable && s.Cfg.OIDC.Issuer != "" && s.Cfg.OIDC.ClientID != ""
}

func (s *Server) oidcState(w http.ResponseWriter, r *http.Request) {
	if !s.oidcEnabled() {
		writeErr(w, 400, "OIDC is not configured")
		return
	}
	disc, err := s.oidcDiscovery()
	if err != nil {
		writeErr(w, 502, "OIDC discovery failed: "+err.Error())
		return
	}
	state := randomB64(16)
	nonce := randomB64(16)
	verifier := randomB64(32)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	exp := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
	if err := s.Store.SaveOIDCSession(r.Context(), store.OIDCSession{
		State: state, Nonce: nonce, CodeVerifier: verifier, ExpiresAt: exp,
	}); err != nil {
		storeErr(w, err)
		return
	}
	redirect := firstNonEmpty(r.URL.Query().Get("redirect_uri"), s.Cfg.OIDC.RedirectURL)
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", s.Cfg.OIDC.ClientID)
	if redirect != "" {
		q.Set("redirect_uri", redirect)
	}
	q.Set("scope", "openid profile email")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	writeJSON(w, 200, map[string]any{
		"state":            state,
		"nonce":            nonce,
		"authorizationUrl": strings.TrimRight(disc.AuthURL, "?") + "?" + q.Encode(),
		"codeChallenge":    challenge,
		"redirectUri":      redirect,
	})
}

func (s *Server) oidcRedirect(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeErr(w, 400, "Invalid request")
		return
	}
	code := firstNonEmpty(r.FormValue("code"), r.URL.Query().Get("code"))
	state := firstNonEmpty(r.FormValue("state"), r.URL.Query().Get("state"))
	redirect := firstNonEmpty(r.FormValue("redirect_uri"), r.URL.Query().Get("redirect_uri"), s.Cfg.OIDC.RedirectURL)
	u, err := s.completeOIDC(r, code, state, redirect, "")
	if err != nil {
		writeErr(w, 401, err.Error())
		return
	}
	s.loginWith(w, r, u)
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code         string `json:"code"`
		State        string `json:"state"`
		RedirectURI  string `json:"redirectUri"`
		CodeVerifier string `json:"codeVerifier"`
	}
	if err := readJSON(r, &body); err != nil || body.Code == "" {
		writeErr(w, 400, "code is required")
		return
	}
	u, err := s.completeOIDC(r, body.Code, body.State, firstNonEmpty(body.RedirectURI, s.Cfg.OIDC.RedirectURL), body.CodeVerifier)
	if err != nil {
		writeErr(w, 401, err.Error())
		return
	}
	s.loginWith(w, r, u)
}

func (s *Server) oidcMobileCallback(w http.ResponseWriter, r *http.Request) {
	s.oidcCallback(w, r)
}

func (s *Server) completeOIDC(r *http.Request, code, state, redirect, verifier string) (*store.UserRow, error) {
	if !s.oidcEnabled() {
		return nil, errOIDC("OIDC is not configured")
	}
	if state != "" {
		sess, err := s.Store.TakeOIDCSession(r.Context(), state)
		if err != nil {
			return nil, errOIDC("invalid or expired OIDC state")
		}
		if verifier == "" {
			verifier = sess.CodeVerifier
		}
	}
	disc, err := s.oidcDiscovery()
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("client_id", s.Cfg.OIDC.ClientID)
	if s.Cfg.OIDC.ClientSecret != "" {
		form.Set("client_secret", s.Cfg.OIDC.ClientSecret)
	}
	if redirect != "" {
		form.Set("redirect_uri", redirect)
	}
	if verifier != "" {
		form.Set("code_verifier", verifier)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, disc.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, errOIDC("token endpoint HTTP " + resp.Status)
	}
	var tok struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.IDToken == "" {
		return nil, errOIDC("no id_token in token response")
	}
	claims, err := parseJWTClaims(tok.IDToken)
	if err != nil {
		return nil, err
	}
	iss, _ := claims["iss"].(string)
	sub, _ := claims["sub"].(string)
	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)
	preferred, _ := claims["preferred_username"].(string)
	if iss == "" {
		iss = s.Cfg.OIDC.Issuer
	}
	return s.Store.FindOrCreateOIDCUser(r.Context(), iss, sub, email, name, preferred)
}

type oidcDisc struct {
	AuthURL  string
	TokenURL string
}

func (s *Server) oidcDiscovery() (oidcDisc, error) {
	issuer := strings.TrimRight(s.Cfg.OIDC.Issuer, "/")
	resp, err := http.Get(issuer + "/.well-known/openid-configuration")
	if err != nil {
		return oidcDisc{}, err
	}
	defer resp.Body.Close()
	var doc struct {
		Auth  string `json:"authorization_endpoint"`
		Token string `json:"token_endpoint"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return oidcDisc{}, err
	}
	return oidcDisc{AuthURL: doc.Auth, TokenURL: doc.Token}, nil
}

func parseJWTClaims(tok string) (map[string]any, error) {
	parts := strings.Split(tok, ".")
	if len(parts) < 2 {
		return nil, errOIDC("malformed id_token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		// some providers pad
		payload, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return nil, errOIDC("id_token payload")
		}
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, err
	}
	return claims, nil
}

type oidcError string

func (e oidcError) Error() string { return string(e) }
func errOIDC(s string) error      { return oidcError(s) }

func randomB64(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
