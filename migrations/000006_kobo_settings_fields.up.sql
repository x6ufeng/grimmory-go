ALTER TABLE kobo_user_settings ADD COLUMN progress_mark_as_reading_threshold REAL;
ALTER TABLE kobo_user_settings ADD COLUMN progress_mark_as_finished_threshold REAL;
ALTER TABLE kobo_user_settings ADD COLUMN auto_add_to_shelf INTEGER NOT NULL DEFAULT 0;
ALTER TABLE kobo_user_settings ADD COLUMN hardcover_api_key TEXT;
ALTER TABLE kobo_user_settings ADD COLUMN hardcover_sync_enabled INTEGER NOT NULL DEFAULT 0;
