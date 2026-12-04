-- Per-user content restrictions (category/tag/mood/age/content rating).
CREATE TABLE IF NOT EXISTS user_content_restriction (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    restriction_type TEXT NOT NULL,
    mode TEXT NOT NULL,
    value TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE(user_id, restriction_type, value)
);
CREATE INDEX IF NOT EXISTS idx_ucr_user ON user_content_restriction(user_id);
