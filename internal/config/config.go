// Package config loads Grimmory Go settings from the environment.
// The default datastore is a SQLite file under the data directory so a
// single binary can run without a sidecar database.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultPort = 6060
	// DefaultDataDir is used for local binary runs. The Docker image
	// overrides this with APP_PATH_CONFIG=/app/data.
	DefaultDataDir     = "data"
	DefaultBookdropDir = "bookdrop"
	DefaultDBFile      = "grimmory.db"
)

// Config is the runtime configuration for the server.
type Config struct {
	Port           int
	Version        string
	Revision       string
	DataDir        string
	BookdropDir    string
	WebDir         string
	DatabasePath   string // filesystem path to the SQLite database
	APIDocsEnabled bool
	AllowedOrigins []string
	TZ             string

	RemoteAuth RemoteAuth
	OIDC       OIDC

	// KoboFetcherURL is the base URL of the kobo-fetcher sidecar
	// (e.g. http://kobo-fetcher:8191). Empty means a direct fetch is
	// attempted, which Cloudflare usually rejects with 403.
	KoboFetcherURL string
	KoboStore      string

	// DiskType is LOCAL for bind-mounted library folders, or NETWORK
	// when the library lives on a remote/shared volume (DISK_TYPE=NETWORK).
	DiskType string
}

// RemoteAuth is optional header-based SSO (e.g. Authelia, Authentik).
type RemoteAuth struct {
	Enabled        bool
	CreateNewUsers bool
	HeaderName     string
	HeaderUser     string
	HeaderEmail    string
	HeaderGroups   string
	AdminGroup     string
	GroupsDelim    string
}

// OIDC holds optional OpenID Connect settings.
type OIDC struct {
	ForceDisable     bool
	AllowUnsafeHosts bool
	Issuer           string
	ClientID         string
	ClientSecret     string
	RedirectURL      string
}

// Load reads configuration from the process environment.
func Load() (Config, error) {
	dataDir := env("APP_PATH_CONFIG", env("DATA_DIR", DefaultDataDir))
	cfg := Config{
		Port:           envInt("SERVER_PORT", envInt("GRIMMORY_PORT", envInt("BOOKLORE_PORT", DefaultPort))),
		Version:        env("APP_VERSION", "0.1.0-go"),
		Revision:       env("APP_REVISION", "unknown"),
		DataDir:        dataDir,
		BookdropDir:    env("APP_BOOKDROP_FOLDER", env("BOOKDROP_DIR", DefaultBookdropDir)),
		WebDir:         env("WEB_DIR", "web/dist"),
		TZ:             env("TZ", "UTC"),
		APIDocsEnabled: envBool("API_DOCS_ENABLED", false),
		RemoteAuth: RemoteAuth{
			Enabled:        envBool("REMOTE_AUTH_ENABLED", false),
			CreateNewUsers: envBool("REMOTE_AUTH_CREATE_NEW_USERS", true),
			HeaderName:     env("REMOTE_AUTH_HEADER_NAME", "Remote-Name"),
			HeaderUser:     env("REMOTE_AUTH_HEADER_USER", "Remote-User"),
			HeaderEmail:    env("REMOTE_AUTH_HEADER_EMAIL", "Remote-Email"),
			HeaderGroups:   env("REMOTE_AUTH_HEADER_GROUPS", "Remote-Groups"),
			AdminGroup:     env("REMOTE_AUTH_ADMIN_GROUP", ""),
			GroupsDelim:    env("REMOTE_AUTH_GROUPS_DELIMITER", `\s+`),
		},
		OIDC: OIDC{
			ForceDisable:     envBool("FORCE_DISABLE_OIDC", false),
			AllowUnsafeHosts: envBool("OIDC_ALLOW_UNSAFE_HOSTS", false),
			Issuer:           env("OIDC_ISSUER", ""),
			ClientID:         env("OIDC_CLIENT_ID", ""),
			ClientSecret:     env("OIDC_CLIENT_SECRET", ""),
			RedirectURL:      env("OIDC_REDIRECT_URL", ""),
		},
		KoboFetcherURL: env("KOBO_FETCHER_URL", ""),
		KoboStore:      env("KOBO_STORE", "us/en"),
		DiskType:       diskType(),
	}

	origins := env("ALLOWED_ORIGINS", "*")
	if origins == "" {
		origins = "*"
	}
	for _, p := range strings.Split(origins, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, p)
		}
	}

	cfg.DatabasePath = env("DATABASE_PATH", filepath.Join(dataDir, DefaultDBFile))
	return cfg, nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envInt(key string, fallback int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func diskType() string {
	v := strings.ToUpper(strings.TrimSpace(env("DISK_TYPE", "LOCAL")))
	if v == "NETWORK" || v == "REMOTE" || v == "S3" {
		return v
	}
	return "LOCAL"
}

// Timeout is the default timeout for outbound HTTP clients.
func Timeout() time.Duration { return 15 * time.Second }
