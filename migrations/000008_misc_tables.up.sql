-- Parity tables for reviews, legacy book notes, and OIDC group mapping fields.
CREATE TABLE IF NOT EXISTS book_review (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    metadata_provider TEXT,
    reviewer_name TEXT,
    title TEXT,
    rating REAL,
    review_date TEXT,
    body TEXT,
    country TEXT,
    spoiler INTEGER NOT NULL DEFAULT 0,
    followers_count INTEGER,
    text_reviews_count INTEGER,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_book_review_book ON book_review(book_id);

CREATE TABLE IF NOT EXISTS book_note (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    title TEXT,
    content TEXT,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_book_note_user_book ON book_note(user_id, book_id);

ALTER TABLE oidc_group_mapping ADD COLUMN is_admin INTEGER NOT NULL DEFAULT 0;
ALTER TABLE oidc_group_mapping ADD COLUMN description TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS idx_pdf_ann_user_book ON pdf_annotations(user_id, book_id);
