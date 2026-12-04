-- Align book_notes_v2 with original Grimmory (CFI-based reader notes).
ALTER TABLE book_notes_v2 ADD COLUMN cfi TEXT;
ALTER TABLE book_notes_v2 ADD COLUMN selected_text TEXT;
ALTER TABLE book_notes_v2 ADD COLUMN note_content TEXT;
ALTER TABLE book_notes_v2 ADD COLUMN color TEXT;
ALTER TABLE book_notes_v2 ADD COLUMN chapter_title TEXT;
ALTER TABLE book_notes_v2 ADD COLUMN version INTEGER NOT NULL DEFAULT 1;

-- Prevent duplicate library file rows for the same absolute path.
CREATE UNIQUE INDEX IF NOT EXISTS idx_book_file_path_unique ON book_file(file_path);
