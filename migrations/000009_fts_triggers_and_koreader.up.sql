ALTER TABLE koreader_user ADD COLUMN sync_progress_with_grimmory INTEGER NOT NULL DEFAULT 1;

DELETE FROM book_fts WHERE rowid IN (SELECT id FROM book WHERE deleted = 1);

CREATE TRIGGER IF NOT EXISTS trg_book_fts_soft_delete
AFTER UPDATE OF deleted ON book
WHEN NEW.deleted = 1
BEGIN
    DELETE FROM book_fts WHERE rowid = NEW.id;
END;

CREATE TRIGGER IF NOT EXISTS trg_book_fts_hard_delete
AFTER DELETE ON book
BEGIN
    DELETE FROM book_fts WHERE rowid = OLD.id;
END;
