package config

import (
	"path/filepath"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("APP_PATH_CONFIG", "")
	// Unset so defaults apply — t.Setenv with empty still "sets" the var.
	// Load uses LookupEnv, so empty string is ignored by env() only if we
	// check v != "". Good.
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != DefaultPort {
		t.Errorf("port %d", cfg.Port)
	}
	if cfg.DataDir != DefaultDataDir {
		t.Errorf("data dir %q", cfg.DataDir)
	}
	want := filepath.Join(DefaultDataDir, DefaultDBFile)
	if cfg.DatabasePath != want {
		t.Errorf("db path %q want %q", cfg.DatabasePath, want)
	}
}

func TestLoadCustomPaths(t *testing.T) {
	t.Setenv("DATA_DIR", "/var/lib/grimmory")
	t.Setenv("APP_PATH_CONFIG", "/var/lib/grimmory")
	t.Setenv("DATABASE_PATH", "/var/lib/grimmory/custom.db")
	t.Setenv("BOOKDROP_DIR", "/media/drop")
	t.Setenv("SERVER_PORT", "7070")
	t.Setenv("API_DOCS_ENABLED", "true")
	t.Setenv("ALLOWED_ORIGINS", "https://a.example, https://b.example")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 7070 || !cfg.APIDocsEnabled {
		t.Errorf("port/docs: %+v", cfg)
	}
	if cfg.DatabasePath != "/var/lib/grimmory/custom.db" {
		t.Errorf("db %q", cfg.DatabasePath)
	}
	if cfg.BookdropDir != "/media/drop" {
		t.Errorf("bookdrop %q", cfg.BookdropDir)
	}
	if len(cfg.AllowedOrigins) != 2 {
		t.Errorf("origins %v", cfg.AllowedOrigins)
	}
}

func TestEnvBool(t *testing.T) {
	t.Setenv("API_DOCS_ENABLED", "true")
	if !envBool("API_DOCS_ENABLED", false) {
		t.Fatal("expected true")
	}
	t.Setenv("API_DOCS_ENABLED", "off")
	if envBool("API_DOCS_ENABLED", true) {
		t.Fatal("expected false")
	}
}

func TestDiskType(t *testing.T) {
	t.Setenv("DISK_TYPE", "")
	if got := diskType(); got != "LOCAL" {
		t.Fatalf("default %q", got)
	}
	t.Setenv("DISK_TYPE", "network")
	if got := diskType(); got != "NETWORK" {
		t.Fatalf("network %q", got)
	}
	t.Setenv("DISK_TYPE", "LOCAL")
	if got := diskType(); got != "LOCAL" {
		t.Fatalf("local %q", got)
	}
}
