package db

import (
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/x6ufeng/grimmory-go/migrations"
)

// Open opens (or creates) the SQLite database at path, enables WAL and
// foreign keys, and applies embedded migrations.
func Open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	// modernc.org/sqlite DSN options.
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_time_format=sqlite&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite + WAL is safe with a single writer; keep the pool at 1 to avoid lock-upgrade deadlocks.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		db.Close()
		return nil, err
	}
	if err := Migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Migrate applies embedded *.up.sql files in version order.
func Migrate(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		return fmt.Errorf("schema_migrations: %w", err)
	}

	entries, err := fs.Glob(migrations.FS, "*.up.sql")
	if err != nil {
		return err
	}
	sort.Strings(entries)
	for _, name := range entries {
		ver, err := versionOf(name)
		if err != nil {
			return err
		}
		var exists int
		if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, ver).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return err
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if err := execSQL(tx, string(body)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, ver); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		slog.Info("applied migration", "name", name, "version", ver)
	}
	return nil
}

func execSQL(tx *sql.Tx, script string) error {
	for _, stmt := range splitSQL(script) {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("%w (statement: %s)", err, trimStmt(stmt))
		}
	}
	return nil
}

// splitSQL splits a script on semicolons that are not inside quotes or
// SQLite trigger/BEGIN bodies. Trigger bodies are kept intact by
// tracking BEGIN/END depth outside of the top-level statement.
func splitSQL(script string) []string {
	var out []string
	var b strings.Builder
	var quote rune
	beginDepth := 0
	i := 0
	s := script
	for i < len(s) {
		// line comments
		if quote == 0 && i+1 < len(s) && s[i] == '-' && s[i+1] == '-' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		c := rune(s[i])
		if quote != 0 {
			b.WriteRune(c)
			if c == '\'' && quote == '\'' && i+1 < len(s) && s[i+1] == '\'' {
				b.WriteByte(s[i+1])
				i += 2
				continue
			}
			if c == quote {
				quote = 0
			}
			i++
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			b.WriteRune(c)
			i++
			continue
		}
		// keywords at token boundaries
		if isIdentStart(c) {
			j := i
			for j < len(s) && isIdentPart(rune(s[j])) {
				j++
			}
			word := strings.ToUpper(s[i:j])
			b.WriteString(s[i:j])
			switch word {
			case "BEGIN":
				beginDepth++
			case "END":
				if beginDepth > 0 {
					beginDepth--
				}
			}
			i = j
			continue
		}
		if c == ';' && beginDepth == 0 {
			stmt := strings.TrimSpace(b.String())
			if stmt != "" {
				out = append(out, stmt)
			}
			b.Reset()
			i++
			continue
		}
		b.WriteRune(c)
		i++
	}
	if stmt := strings.TrimSpace(b.String()); stmt != "" {
		out = append(out, stmt)
	}
	return out
}

func isIdentStart(c rune) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
}

func isIdentPart(c rune) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func versionOf(name string) (int, error) {
	base := filepath.Base(name)
	var ver int
	if _, err := fmt.Sscanf(base, "%d_", &ver); err != nil {
		return 0, fmt.Errorf("migration filename %q: want NNNN_name.up.sql", name)
	}
	return ver, nil
}

func trimStmt(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}
