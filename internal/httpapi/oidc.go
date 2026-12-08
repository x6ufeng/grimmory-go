package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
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
	if strings.TrimSpace(state) == "" {
		return nil, errOIDC("invalid or expired OIDC state")
	}
	sess, err := s.Store.TakeOIDCSession(r.Context(), state)
	if err != nil {
		return nil, errOIDC("invalid or expired OIDC state")
	}
	if verifier == "" {
		verifier = sess.CodeVerifier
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
	claims, err := s.verifyIDToken(r.Context(), disc, tok.IDToken, sess.Nonce)
	if err != nil {
		return nil, err
	}
	iss, _ := claims["iss"].(string)
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return nil, errOIDC("id_token missing sub")
	}
	email, _ := claims["email"].(string)
	emailVerified, _ := claims["email_verified"].(bool)
	name, _ := claims["name"].(string)
	preferred, _ := claims["preferred_username"].(string)
	if iss == "" {
		iss = s.Cfg.OIDC.Issuer
	}
	return s.Store.FindOrCreateOIDCUser(r.Context(), iss, sub, email, name, preferred, emailVerified)
}

func (s *Server) verifyIDToken(ctx context.Context, disc oidcDisc, tokenStr, expectedNonce string) (map[string]any, error) {
	if disc.JWKSURL == "" {
		return nil, errOIDC("OIDC discovery missing jwks_uri")
	}
	keys, err := fetchOIDCJWKS(ctx, disc.JWKSURL)
	if err != nil {
		return nil, err
	}
	parsed, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, errOIDC("unexpected id_token alg")
		}
		kid, _ := t.Header["kid"].(string)
		if kid != "" {
			k, ok := keys[kid]
			if !ok {
				return nil, errOIDC("no matching JWKS key")
			}
			return k, nil
		}
		if len(keys) == 1 {
			for _, k := range keys {
				return k, nil
			}
		}
		return nil, errOIDC("no matching JWKS key")
	}, jwt.WithExpirationRequired())
	if err != nil || !parsed.Valid {
		return nil, errOIDC("invalid OIDC id_token")
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errOIDC("invalid id_token claims")
	}
	iss, _ := claims["iss"].(string)
	if strings.TrimRight(iss, "/") != strings.TrimRight(s.Cfg.OIDC.Issuer, "/") {
		return nil, errOIDC("id_token issuer mismatch")
	}
	if !audienceContains(claims["aud"], s.Cfg.OIDC.ClientID) {
		return nil, errOIDC("id_token audience mismatch")
	}
	if expectedNonce != "" {
		nonce, _ := claims["nonce"].(string)
		if nonce != expectedNonce {
			return nil, errOIDC("id_token nonce mismatch")
		}
	}
	out := map[string]any{}
	for k, v := range claims {
		out[k] = v
	}
	return out, nil
}

type oidcDisc struct {
	AuthURL  string
	TokenURL string
	JWKSURL  string
}

func (s *Server) oidcDiscovery() (oidcDisc, error) {
	issuer := strings.TrimRight(s.Cfg.OIDC.Issuer, "/")
	if issuer == "" {
		return oidcDisc{}, errOIDC("OIDC issuer is empty")
	}
	resp, err := http.Get(issuer + "/.well-known/openid-configuration")
	if err != nil {
		return oidcDisc{}, err
	}
	defer resp.Body.Close()
	var doc struct {
		Auth  string `json:"authorization_endpoint"`
		Token string `json:"token_endpoint"`
		JWKS  string `json:"jwks_uri"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return oidcDisc{}, err
	}
	return oidcDisc{AuthURL: doc.Auth, TokenURL: doc.Token, JWKSURL: doc.JWKS}, nil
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

func (s *Server) oidcBackchannelLogout(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	logoutToken := strings.TrimSpace(r.FormValue("logout_token"))
	if logoutToken == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if err := s.handleOIDCLogoutToken(r.Context(), logoutToken); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleOIDCLogoutToken(ctx context.Context, logoutToken string) error {
	settings, err := s.loadAppSettings(ctx)
	if err != nil {
		return err
	}
	enabled, _ := settings["oidcEnabled"].(bool)
	if s.Cfg.OIDC.ForceDisable || (!enabled && !s.oidcEnabled()) {
		return errOIDC("OIDC is not enabled")
	}
	issuer := s.Cfg.OIDC.Issuer
	clientID := s.Cfg.OIDC.ClientID
	if det := asMap(settings["oidcProviderDetails"]); det != nil {
		if issuer == "" {
			issuer, _ = det["issuerUri"].(string)
		}
		if clientID == "" {
			clientID, _ = det["clientId"].(string)
		}
	}
	issuer = strings.TrimRight(issuer, "/")
	if issuer == "" || clientID == "" {
		return errOIDC("OIDC is not configured")
	}

	claims, err := s.validateLogoutToken(ctx, logoutToken, issuer, clientID)
	if err != nil {
		return err
	}
	jti, _ := claims["jti"].(string)
	if strings.TrimSpace(jti) == "" {
		return errOIDC("logout token missing jti")
	}
	if logoutJTISeen(jti) {
		return errOIDC("logout token replay")
	}
	markLogoutJTI(jti)

	sub, _ := claims["sub"].(string)
	sid, _ := claims["sid"].(string)
	if sub == "" && sid == "" {
		return errOIDC("logout token must contain sub or sid")
	}

	var userIDs []int64
	if sub != "" {
		ids, err := s.Store.FindUserIDsByOIDCSubject(ctx, issuer, sub)
		if err != nil {
			return err
		}
		userIDs = ids
	}
	// sid-based session rows are not tracked separately in this port;
	// when only sid is present and no users match, succeed with no-op.

	for _, uid := range userIDs {
		_, _ = s.Store.RevokeRefreshTokensForUser(ctx, uid)
		if s.Hub != nil {
			s.Hub.SendJSONToUser(uid, "/user/queue/session-revoked", map[string]any{"reason": "backchannel_logout"})
		}
	}
	return nil
}

var (
	logoutJTIMu      sync.Mutex
	logoutJTISeenMap = map[string]time.Time{}
)

func logoutJTISeen(jti string) bool {
	logoutJTIMu.Lock()
	defer logoutJTIMu.Unlock()
	pruneLogoutJTIsLocked()
	_, ok := logoutJTISeenMap[jti]
	return ok
}

func markLogoutJTI(jti string) {
	logoutJTIMu.Lock()
	defer logoutJTIMu.Unlock()
	pruneLogoutJTIsLocked()
	logoutJTISeenMap[jti] = time.Now()
}

func pruneLogoutJTIsLocked() {
	cutoff := time.Now().Add(-time.Hour)
	for k, t := range logoutJTISeenMap {
		if t.Before(cutoff) {
			delete(logoutJTISeenMap, k)
		}
	}
}

func (s *Server) validateLogoutToken(ctx context.Context, tokenStr, issuer, clientID string) (map[string]any, error) {
	disc, err := s.oidcDiscovery()
	if err != nil {
		return nil, err
	}
	if disc.JWKSURL == "" {
		return nil, errOIDC("OIDC discovery missing jwks_uri")
	}
	keys, err := fetchOIDCJWKS(ctx, disc.JWKSURL)
	if err != nil {
		return nil, err
	}
	parsed, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, errOIDC("unexpected logout token alg")
		}
		kid, _ := t.Header["kid"].(string)
		if kid != "" {
			k, ok := keys[kid]
			if !ok {
				return nil, errOIDC("no matching JWKS key")
			}
			return k, nil
		}
		if len(keys) == 1 {
			for _, k := range keys {
				return k, nil
			}
		}
		return nil, errOIDC("no matching JWKS key")
	})
	if err != nil || !parsed.Valid {
		return nil, errOIDC("invalid OIDC logout token")
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errOIDC("invalid logout claims")
	}
	iss, _ := claims["iss"].(string)
	if strings.TrimRight(iss, "/") != strings.TrimRight(issuer, "/") {
		return nil, errOIDC("issuer mismatch")
	}
	if !audienceContains(claims["aud"], clientID) {
		return nil, errOIDC("audience mismatch")
	}
	if _, hasNonce := claims["nonce"]; hasNonce {
		return nil, errOIDC("logout token must not contain nonce")
	}
	events, _ := claims["events"].(map[string]any)
	if events == nil {
		return nil, errOIDC("logout token missing events")
	}
	if _, ok := events["http://schemas.openid.net/event/backchannel-logout"]; !ok {
		return nil, errOIDC("logout token missing backchannel-logout event")
	}
	out := map[string]any{}
	for k, v := range claims {
		out[k] = v
	}
	return out, nil
}

func audienceContains(aud any, clientID string) bool {
	switch v := aud.(type) {
	case string:
		return v == clientID
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok && s == clientID {
				return true
			}
		}
	case []string:
		for _, s := range v {
			if s == clientID {
				return true
			}
		}
	}
	return false
}

func fetchOIDCJWKS(ctx context.Context, jwksURL string) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, errOIDC("jwks HTTP " + resp.Status)
	}
	var doc struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	out := map[string]*rsa.PublicKey{}
	for i, k := range doc.Keys {
		if k.Kty != "RSA" || k.N == "" || k.E == "" {
			continue
		}
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			nb, err = base64.URLEncoding.DecodeString(k.N)
			if err != nil {
				continue
			}
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			eb, err = base64.URLEncoding.DecodeString(k.E)
			if err != nil {
				continue
			}
		}
		var eInt int
		for _, b := range eb {
			eInt = eInt<<8 + int(b)
		}
		if eInt == 0 {
			eInt = 65537
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: eInt}
		kid := k.Kid
		if kid == "" {
			kid = fmt.Sprintf("key-%d", i)
		}
		out[kid] = pub
	}
	if len(out) == 0 {
		return nil, errOIDC("empty JWKS")
	}
	return out, nil
}
