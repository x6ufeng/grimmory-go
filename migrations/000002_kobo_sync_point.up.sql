CREATE TABLE IF NOT EXISTS kobo_sync_point (
    user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    last_successful_id TEXT,
    ongoing_id TEXT,
    snapshot_json TEXT,
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);
