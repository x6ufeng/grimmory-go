package httpapi

import (
	"net/http"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/auth"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func (s *Server) jwtAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := bearerToken(r)
		if tok == "" {
			writeErr(w, http.StatusUnauthorized, "Unauthorized")
			return
		}
		claims, err := auth.ParseAccessToken(s.Secret, tok)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "Invalid or expired token")
			return
		}
		u, err := s.Store.GetUserByID(r.Context(), claims.UserID)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "Unauthorized")
			return
		}
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), AuthUser{
			ID: u.ID, Username: u.Username, Permissions: u.Permissions, Row: u,
		})))
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	data := model.HealthcheckResponse{
		Status:    "UP",
		Message:   "Application is running smoothly.",
		Timestamp: model.LocalNow(),
		Version:   s.Cfg.Version,
	}
	writeJSON(w, 200, model.OK("Pong", data))
}

func (s *Server) version(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, 200, model.VersionInfo{Current: s.Cfg.Version, Latest: s.Cfg.Version})
}

func (s *Server) changelog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, 200, []model.ReleaseNote{})
}

func (s *Server) publicSettings(w http.ResponseWriter, r *http.Request) {
	oidcOn := !s.Cfg.OIDC.ForceDisable && s.Cfg.OIDC.Issuer != "" && s.Cfg.OIDC.ClientID != ""
	ps := model.PublicAppSetting{
		OidcEnabled:       oidcOn,
		RemoteAuthEnabled: s.Cfg.RemoteAuth.Enabled,
		OidcForceOnlyMode: false,
	}
	if oidcOn {
		ps.OidcProviderDetails = map[string]any{
			"issuerUri": s.Cfg.OIDC.Issuer,
			"clientId":  s.Cfg.OIDC.ClientID,
			"scope":     "openid profile email",
		}
	}
	writeJSON(w, 200, ps)
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.UserCount(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	done := n > 0
	msg := "Initial setup is pending. No users have been created yet."
	if done {
		msg = "Initial setup has already been completed."
	}
	writeJSON(w, 200, model.OK(msg, done))
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var req model.InitialUserRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if req.Username == "" || req.Password == "" || req.Name == "" || req.Email == "" {
		writeErr(w, 400, "username, name, email and password are required")
		return
	}
	if _, err := s.Store.CreateInitialAdmin(r.Context(), req); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, model.OKMsg("Admin user created successfully."))
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req model.UserLoginRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	u, err := s.Store.GetUserByUsername(r.Context(), req.Username)
	if err != nil || !auth.CheckPassword(u.PasswordHash, req.Password) {
		writeErr(w, 401, "Invalid credentials")
		return
	}
	s.loginWith(w, r, u)
}

func (s *Server) loginWith(w http.ResponseWriter, r *http.Request, u *store.UserRow) {
	tok, err := auth.SignAccessToken(s.Secret, u.Username, u.ID, u.IsDefaultPassword)
	if err != nil {
		writeErr(w, 500, "Could not generate token")
		return
	}
	refresh, err := s.Store.CreateRefreshToken(r.Context(), u.ID)
	if err != nil {
		writeErr(w, 500, "Could not create refresh token")
		return
	}
	def := u.IsDefaultPassword
	writeJSON(w, 200, model.AccessTokenDto{
		AccessToken:       tok,
		RefreshToken:      refresh,
		Expires:           auth.AccessTokenExpirySecs,
		IsDefaultPassword: &def,
	})
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	var req model.RefreshTokenRequest
	if err := readJSON(r, &req); err != nil || req.RefreshToken == "" {
		writeErr(w, 400, "refreshToken is required")
		return
	}
	userID, next, err := s.Store.RotateRefreshToken(r.Context(), req.RefreshToken)
	if err != nil {
		writeErr(w, 401, "Invalid or expired refresh token")
		return
	}
	u, err := s.Store.GetUserByID(r.Context(), userID)
	if err != nil {
		writeErr(w, 401, "Invalid or expired refresh token")
		return
	}
	tok, err := auth.SignAccessToken(s.Secret, u.Username, u.ID, u.IsDefaultPassword)
	if err != nil {
		writeErr(w, 500, "Could not generate token")
		return
	}
	writeJSON(w, 200, model.AccessTokenDto{
		AccessToken:  tok,
		RefreshToken: next,
		Expires:      auth.AccessTokenExpirySecs,
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	var req model.LogoutRequest
	_ = readJSON(r, &req)
	if req.RefreshToken != "" {
		_ = s.Store.RevokeRefreshToken(r.Context(), req.RefreshToken)
	}
	if u, ok := currentUser(r); ok && s.Hub != nil {
		s.Hub.SendJSONToUser(u.ID, "/user/queue/session-revoked", map[string]any{"reason": "logout"})
	}
	writeJSON(w, 200, model.LogoutResponse{LogoutURL: nil})
}

func (s *Server) loginRemote(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.RemoteAuth.Enabled {
		writeErr(w, 403, "Remote authentication is disabled")
		return
	}
	username := r.Header.Get(s.Cfg.RemoteAuth.HeaderUser)
	email := r.Header.Get(s.Cfg.RemoteAuth.HeaderEmail)
	name := r.Header.Get(s.Cfg.RemoteAuth.HeaderName)
	if username == "" && email != "" {
		if u, err := s.Store.GetUserByEmail(r.Context(), email); err == nil {
			username = u.Username
		}
	}
	if username == "" {
		writeErr(w, 400, "Remote-User header is missing")
		return
	}
	u, err := s.Store.GetUserByUsername(r.Context(), username)
	if err != nil {
		if !s.Cfg.RemoteAuth.CreateNewUsers {
			writeErr(w, 401, "User not found and remote user creation is disabled")
			return
		}
		if name == "" {
			name = username
		}
		if email == "" {
			email = username + "@localhost"
		}
		perms := model.Permissions{CanDownload: true}
		if adminGroup := strings.TrimSpace(s.Cfg.RemoteAuth.AdminGroup); adminGroup != "" && s.Cfg.RemoteAuth.HeaderGroups != "" {
			delim := s.Cfg.RemoteAuth.GroupsDelim
			if delim == "" {
				delim = ","
			}
			for _, g := range strings.Split(r.Header.Get(s.Cfg.RemoteAuth.HeaderGroups), delim) {
				if strings.TrimSpace(g) == adminGroup {
					perms = model.AdminPermissions()
					break
				}
			}
		}
		_, err = s.Store.CreateUser(r.Context(), model.UserCreateRequest{
			Username: username, Password: auth.NewRefreshToken()[:16] + "Aa1!", Name: name, Email: email,
		}, perms, nil)
		if err != nil {
			storeErr(w, err)
			return
		}
		u, err = s.Store.GetUserByUsername(r.Context(), username)
		if err != nil {
			storeErr(w, err)
			return
		}
	}
	s.loginWith(w, r, u)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var req model.UserCreateRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	perms := model.Permissions{
		Admin: req.PermissionAdmin, CanUpload: req.PermissionUpload, CanDownload: req.PermissionDownload,
		CanEditMetadata: req.PermissionEditMetadata, CanManageLibrary: req.PermissionManageLibrary,
		CanEmailBook: req.PermissionEmailBook, CanDeleteBook: req.PermissionDeleteBook,
		CanSyncKoReader: req.PermissionSyncKoreader, CanSyncKobo: req.PermissionSyncKobo,
		CanAccessOpds: req.PermissionAccessOpds, CanManageMetadataConfig: req.PermissionManageMetadataConfig,
		CanAccessBookdrop: req.PermissionAccessBookdrop, CanAccessLibraryStats: req.PermissionAccessLibraryStats,
		CanAccessUserStats: req.PermissionAccessUserStats, CanAccessTaskManager: req.PermissionAccessTaskManager,
		CanManageGlobalPreferences: req.PermissionManageGlobalPreferences, CanManageIcons: req.PermissionManageIcons,
		CanManageFonts: req.PermissionManageFonts, CanBulkAutoFetchMetadata: req.PermissionBulkAutoFetchMetadata,
		CanBulkCustomFetchMetadata: req.PermissionBulkCustomFetchMetadata, CanBulkEditMetadata: req.PermissionBulkEditMetadata,
		CanBulkRegenerateCover: req.PermissionBulkRegenerateCover, CanMoveOrganizeFiles: req.PermissionMoveOrganizeFiles,
		CanBulkLockUnlockMetadata:        req.PermissionBulkLockUnlockMetadata,
		CanBulkResetBookloreReadProgress: req.PermissionBulkResetBookloreReadProgress,
		CanBulkResetGrimmoryReadProgress: req.PermissionBulkResetBookloreReadProgress,
		CanBulkResetKoReaderReadProgress: req.PermissionBulkResetKoReaderReadProgress,
		CanBulkResetBookReadStatus:       req.PermissionBulkResetBookReadStatus,
	}
	if _, err := s.Store.CreateUser(r.Context(), req, perms, req.Libraries); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) usersMe(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	s.writeUser(w, r, u.Row)
}

func (s *Server) writeUser(w http.ResponseWriter, r *http.Request, u *store.UserRow) {
	libs, err := s.Store.UserLibraries(r.Context(), u.ID, u.Permissions.Admin)
	if err != nil {
		storeErr(w, err)
		return
	}
	settings, err := s.Store.UserSettings(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, u.ToDTO(libs, settings))
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	rows, err := s.Store.ListUsers(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]model.User, 0, len(rows))
	for _, u := range rows {
		libs, _ := s.Store.UserLibraries(r.Context(), u.ID, u.Permissions.Admin)
		settings, _ := s.Store.UserSettings(r.Context(), u.ID)
		out = append(out, u.ToDTO(libs, settings))
	}
	writeJSON(w, 200, out)
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	cur, ok := requireUser(w, r)
	if !ok {
		return
	}
	if cur.ID != id && !cur.Permissions.Admin {
		writeErr(w, 403, "Forbidden")
		return
	}
	u, err := s.Store.GetUserByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.writeUser(w, r, u)
}

func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	cur, ok := requireUser(w, r)
	if !ok {
		return
	}
	if cur.ID != id && !cur.Permissions.Admin {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body map[string]any
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	str := func(k string) *string {
		if v, ok := body[k].(string); ok {
			return &v
		}
		return nil
	}
	var sync *bool
	if v, ok := body["themeSyncEnabled"].(bool); ok {
		sync = &v
	}
	if err := s.Store.UpdateProfile(r.Context(), id, str("name"), str("email"), str("locale"), str("theme"), str("uiFont"), str("themeAccent"), sync); err != nil {
		storeErr(w, err)
		return
	}
	u, err := s.Store.GetUserByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.writeUser(w, r, u)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	var body struct {
		Name              *string            `json:"name"`
		Email             *string            `json:"email"`
		Permissions       *model.Permissions `json:"permissions"`
		AssignedLibraries []int64            `json:"assignedLibraries"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if body.Name != nil || body.Email != nil {
		if err := s.Store.UpdateProfile(r.Context(), id, body.Name, body.Email, nil, nil, nil, nil, nil); err != nil {
			storeErr(w, err)
			return
		}
	}
	if body.Permissions != nil {
		if err := s.Store.UpdatePermissions(r.Context(), id, *body.Permissions); err != nil {
			storeErr(w, err)
			return
		}
	}
	if body.AssignedLibraries != nil {
		if err := s.Store.SetUserLibraries(r.Context(), id, body.AssignedLibraries); err != nil {
			storeErr(w, err)
			return
		}
	}
	u, err := s.Store.GetUserByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	s.writeUser(w, r, u)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	cur, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	if id == cur.ID {
		writeErr(w, 400, "You cannot delete your own account")
		return
	}
	if err := s.Store.DeleteUser(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	cur, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if !auth.CheckPassword(cur.Row.PasswordHash, body.CurrentPassword) {
		writeErr(w, 400, "Current password is incorrect")
		return
	}
	if err := s.Store.ChangePassword(r.Context(), cur.ID, body.NewPassword, false); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) changeUserPassword(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var body struct {
		UserID      int64  `json:"userId"`
		NewPassword string `json:"newPassword"`
	}
	if err := readJSON(r, &body); err != nil || body.UserID == 0 {
		writeErr(w, 400, "userId and newPassword are required")
		return
	}
	if err := s.Store.ChangePassword(r.Context(), body.UserID, body.NewPassword, true); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) putUserSettings(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt64(r, "id")
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	cur, ok := requireUser(w, r)
	if !ok {
		return
	}
	if cur.ID != id && !cur.Permissions.Admin {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body map[string]any
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	// Upstream wraps a single key/value or a map of settings.
	if key, ok := body["key"].(string); ok {
		if err := s.Store.UpsertUserSetting(r.Context(), id, key, body["value"]); err != nil {
			storeErr(w, err)
			return
		}
	} else {
		for k, v := range body {
			if err := s.Store.UpsertUserSetting(r.Context(), id, k, v); err != nil {
				storeErr(w, err)
				return
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
