-- Extend reading_sessions with progress/location fields (parity with upstream
-- ReadingSessionEntity) and book_file with duration_seconds for audiobooks.
ALTER TABLE reading_sessions ADD COLUMN start_progress REAL;
ALTER TABLE reading_sessions ADD COLUMN end_progress REAL;
ALTER TABLE reading_sessions ADD COLUMN progress_delta REAL;
ALTER TABLE reading_sessions ADD COLUMN start_location TEXT;
ALTER TABLE reading_sessions ADD COLUMN end_location TEXT;
ALTER TABLE reading_sessions ADD COLUMN created_at TEXT NOT NULL DEFAULT (datetime('now'));

ALTER TABLE book_file ADD COLUMN duration_seconds INTEGER;

ALTER TABLE user_book_progress ADD COLUMN read_status_modified TEXT;

ALTER TABLE shelf ADD COLUMN is_public INTEGER NOT NULL DEFAULT 0;
ALTER TABLE magic_shelf ADD COLUMN is_public INTEGER NOT NULL DEFAULT 0;

ALTER TABLE book_marks ADD COLUMN notes TEXT;
ALTER TABLE book_marks ADD COLUMN color TEXT;
