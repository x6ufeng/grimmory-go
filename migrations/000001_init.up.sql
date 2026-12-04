-- Grimmory Go — SQLite schema (WAL + FTS5 are enabled at connection time).

CREATE TABLE schema_note (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    note TEXT NOT NULL
);
INSERT INTO schema_note (id, note) VALUES (1, 'grimmory-go sqlite v1');

CREATE TABLE jwt_secret (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    secret TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    is_default_password INTEGER NOT NULL DEFAULT 0,
    name TEXT NOT NULL,
    email TEXT UNIQUE,
    locale TEXT NOT NULL DEFAULT 'en',
    theme TEXT NOT NULL DEFAULT 'grimmory',
    theme_accent TEXT,
    theme_sync_enabled INTEGER NOT NULL DEFAULT 1,
    ui_font TEXT NOT NULL DEFAULT 'default',
    provisioning_method TEXT NOT NULL DEFAULT 'LOCAL',
    oidc_subject TEXT,
    oidc_issuer TEXT,
    avatar_url TEXT,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE user_permissions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    permission_admin INTEGER NOT NULL DEFAULT 0,
    permission_upload INTEGER NOT NULL DEFAULT 0,
    permission_download INTEGER NOT NULL DEFAULT 0,
    permission_edit_metadata INTEGER NOT NULL DEFAULT 0,
    permission_manipulate_library INTEGER NOT NULL DEFAULT 0,
    permission_email_book INTEGER NOT NULL DEFAULT 0,
    permission_delete_book INTEGER NOT NULL DEFAULT 0,
    permission_sync_koreader INTEGER NOT NULL DEFAULT 0,
    permission_sync_kobo INTEGER NOT NULL DEFAULT 0,
    permission_access_opds INTEGER NOT NULL DEFAULT 0,
    permission_manage_metadata_config INTEGER NOT NULL DEFAULT 0,
    permission_access_bookdrop INTEGER NOT NULL DEFAULT 0,
    permission_access_library_stats INTEGER NOT NULL DEFAULT 0,
    permission_access_user_stats INTEGER NOT NULL DEFAULT 0,
    permission_access_task_manager INTEGER NOT NULL DEFAULT 0,
    permission_manage_global_preferences INTEGER NOT NULL DEFAULT 0,
    permission_manage_icons INTEGER NOT NULL DEFAULT 0,
    permission_manage_fonts INTEGER NOT NULL DEFAULT 0,
    permission_demo_user INTEGER NOT NULL DEFAULT 0,
    permission_bulk_auto_fetch_metadata INTEGER NOT NULL DEFAULT 0,
    permission_bulk_custom_fetch_metadata INTEGER NOT NULL DEFAULT 0,
    permission_bulk_edit_metadata INTEGER NOT NULL DEFAULT 0,
    permission_bulk_regenerate_cover INTEGER NOT NULL DEFAULT 0,
    permission_move_organize_files INTEGER NOT NULL DEFAULT 0,
    permission_bulk_lock_unlock_metadata INTEGER NOT NULL DEFAULT 0,
    permission_bulk_reset_booklore_read_progress INTEGER NOT NULL DEFAULT 0,
    permission_bulk_reset_koreader_read_progress INTEGER NOT NULL DEFAULT 0,
    permission_bulk_reset_book_read_status INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE user_settings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    setting_key TEXT NOT NULL,
    setting_value TEXT,
    UNIQUE (user_id, setting_key)
);

CREATE TABLE refresh_token (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    token TEXT NOT NULL UNIQUE,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expiry_date TEXT NOT NULL,
    revoked INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE library (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    icon TEXT,
    icon_type TEXT,
    file_naming_pattern TEXT,
    watch INTEGER NOT NULL DEFAULT 0,
    format_priority TEXT,
    allowed_formats TEXT,
    organization_mode TEXT,
    metadata_source TEXT,
    sort_json TEXT
);

CREATE TABLE library_path (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    library_id INTEGER NOT NULL REFERENCES library(id) ON DELETE CASCADE,
    path TEXT NOT NULL
);

CREATE TABLE user_library_mapping (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    library_id INTEGER NOT NULL REFERENCES library(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, library_id)
);

CREATE TABLE book (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    library_id INTEGER NOT NULL REFERENCES library(id) ON DELETE CASCADE,
    library_path_id INTEGER REFERENCES library_path(id) ON DELETE SET NULL,
    metadata_match_score REAL,
    metadata_updated_at TEXT,
    is_physical INTEGER NOT NULL DEFAULT 0,
    added_on TEXT DEFAULT (datetime('now')),
    scanned_on TEXT,
    book_cover_hash TEXT,
    audiobook_cover_hash TEXT,
    deleted INTEGER NOT NULL DEFAULT 0,
    deleted_at TEXT,
    search_text TEXT
);
CREATE INDEX idx_book_library ON book(library_id);
CREATE INDEX idx_book_deleted ON book(deleted);

CREATE TABLE book_file (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    file_name TEXT NOT NULL,
    file_path TEXT,
    file_sub_path TEXT,
    is_book INTEGER NOT NULL DEFAULT 1,
    is_folder_based INTEGER NOT NULL DEFAULT 0,
    book_type TEXT,
    archive_type TEXT,
    file_size_kb INTEGER,
    extension TEXT,
    description TEXT,
    file_hash TEXT,
    added_on TEXT DEFAULT (datetime('now'))
);
CREATE INDEX idx_book_file_book ON book_file(book_id);
CREATE INDEX idx_book_file_hash ON book_file(file_hash);
CREATE INDEX idx_book_file_path ON book_file(file_path);

CREATE TABLE book_metadata (
    book_id INTEGER PRIMARY KEY REFERENCES book(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    subtitle TEXT,
    publisher TEXT,
    published_date TEXT,
    description TEXT,
    series_name TEXT,
    series_number REAL,
    series_total INTEGER,
    isbn_13 TEXT,
    isbn_10 TEXT,
    page_count INTEGER,
    language TEXT,
    narrator TEXT,
    abridged INTEGER,
    rating REAL,
    amazon_rating REAL,
    amazon_review_count INTEGER,
    goodreads_rating REAL,
    goodreads_review_count INTEGER,
    hardcover_rating REAL,
    hardcover_review_count INTEGER,
    douban_rating REAL,
    douban_review_count INTEGER,
    lubimyczytac_rating REAL,
    ranobedb_rating REAL,
    audible_rating REAL,
    audible_review_count INTEGER,
    applebooks_rating REAL,
    applebooks_review_count INTEGER,
    openlibrary_id TEXT,
    asin TEXT,
    goodreads_id TEXT,
    hardcover_id TEXT,
    hardcover_book_id TEXT,
    google_id TEXT,
    comicvine_id TEXT,
    douban_id TEXT,
    lubimyczytac_id TEXT,
    ranobedb_id TEXT,
    audible_id TEXT,
    applebooks_id TEXT,
    external_url TEXT,
    cover_updated_on TEXT,
    audiobook_cover_updated_on TEXT,
    age_rating INTEGER,
    content_rating TEXT,
    is_fixed_layout INTEGER,
    title_locked INTEGER NOT NULL DEFAULT 0,
    subtitle_locked INTEGER NOT NULL DEFAULT 0,
    publisher_locked INTEGER NOT NULL DEFAULT 0,
    published_date_locked INTEGER NOT NULL DEFAULT 0,
    description_locked INTEGER NOT NULL DEFAULT 0,
    series_name_locked INTEGER NOT NULL DEFAULT 0,
    series_number_locked INTEGER NOT NULL DEFAULT 0,
    series_total_locked INTEGER NOT NULL DEFAULT 0,
    isbn13_locked INTEGER NOT NULL DEFAULT 0,
    isbn10_locked INTEGER NOT NULL DEFAULT 0,
    authors_locked INTEGER NOT NULL DEFAULT 0,
    categories_locked INTEGER NOT NULL DEFAULT 0,
    tags_locked INTEGER NOT NULL DEFAULT 0,
    cover_locked INTEGER NOT NULL DEFAULT 0,
    language_locked INTEGER NOT NULL DEFAULT 0,
    page_count_locked INTEGER NOT NULL DEFAULT 0
);

CREATE VIRTUAL TABLE book_fts USING fts5(
    title,
    subtitle,
    description,
    series_name,
    isbn,
    authors,
    tags,
    tokenize = 'unicode61'
);

CREATE TABLE author (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    sort_name TEXT,
    description TEXT,
    asin TEXT,
    photo_locked INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE book_metadata_author_mapping (
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    author_id INTEGER NOT NULL REFERENCES author(id) ON DELETE CASCADE,
    PRIMARY KEY (book_id, author_id)
);

CREATE TABLE category (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE book_metadata_category_mapping (
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    category_id INTEGER NOT NULL REFERENCES category(id) ON DELETE CASCADE,
    PRIMARY KEY (book_id, category_id)
);

CREATE TABLE tag (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE book_metadata_tag_mapping (
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    tag_id INTEGER NOT NULL REFERENCES tag(id) ON DELETE CASCADE,
    PRIMARY KEY (book_id, tag_id)
);

CREATE TABLE mood (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE book_metadata_mood_mapping (
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    mood_id INTEGER NOT NULL REFERENCES mood(id) ON DELETE CASCADE,
    PRIMARY KEY (book_id, mood_id)
);

CREATE TABLE shelf (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    icon TEXT,
    icon_type TEXT,
    sort_json TEXT,
    UNIQUE (user_id, name)
);

CREATE TABLE book_shelf_mapping (
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    shelf_id INTEGER NOT NULL REFERENCES shelf(id) ON DELETE CASCADE,
    PRIMARY KEY (book_id, shelf_id)
);

CREATE TABLE magic_shelf (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    icon TEXT,
    icon_type TEXT,
    filter_json TEXT NOT NULL
);

CREATE TABLE user_book_progress (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    last_read_time TEXT,
    date_finished TEXT,
    read_status TEXT,
    personal_rating INTEGER,
    pdf_progress_json TEXT,
    epub_progress_json TEXT,
    cbx_progress_json TEXT,
    audiobook_progress_json TEXT,
    koreader_progress_json TEXT,
    kobo_progress_json TEXT,
    progress_percent REAL,
    UNIQUE (user_id, book_id)
);

CREATE TABLE user_book_file_progress (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_file_id INTEGER NOT NULL REFERENCES book_file(id) ON DELETE CASCADE,
    progress_json TEXT,
    progress_percent REAL,
    last_read_time TEXT,
    UNIQUE (user_id, book_file_id)
);

CREATE TABLE bookdrop_file (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    file_name TEXT NOT NULL,
    file_path TEXT NOT NULL UNIQUE,
    file_size INTEGER,
    extension TEXT,
    status TEXT NOT NULL DEFAULT 'PENDING_REVIEW',
    original_metadata TEXT,
    fetched_metadata TEXT,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT
);

CREATE TABLE app_settings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    val TEXT
);

CREATE TABLE annotations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    cfi TEXT NOT NULL,
    text TEXT NOT NULL,
    color TEXT,
    style TEXT,
    note TEXT,
    chapter_title TEXT,
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_ann_book_user ON annotations(book_id, user_id);

CREATE TABLE book_marks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    title TEXT,
    cfi TEXT,
    page INTEGER,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE book_notes_v2 (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    title TEXT,
    body TEXT,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE pdf_annotations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    page INTEGER NOT NULL,
    payload TEXT,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE koreader_user (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password TEXT NOT NULL,
    password_md5 TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT,
    sync_enabled INTEGER NOT NULL DEFAULT 0,
    booklore_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE koreader_progress (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    koreader_user_id INTEGER NOT NULL REFERENCES koreader_user(id) ON DELETE CASCADE,
    book_hash TEXT NOT NULL,
    book_id INTEGER,
    document TEXT,
    progress TEXT,
    percentage REAL,
    device TEXT,
    device_id TEXT,
    updated_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (koreader_user_id, book_hash)
);

CREATE TABLE kobo_user_settings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    token TEXT NOT NULL UNIQUE,
    sync_enabled INTEGER NOT NULL DEFAULT 1,
    shelf_id INTEGER
);

CREATE TABLE kobo_reading_state (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    state_json TEXT,
    updated_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (user_id, book_id)
);

CREATE TABLE opds_user_v2 (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    sort_order TEXT NOT NULL DEFAULT 'RECENT',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE email_provider_v2 (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER,
    name TEXT NOT NULL,
    host TEXT NOT NULL,
    port INTEGER NOT NULL,
    username TEXT,
    password TEXT,
    from_address TEXT,
    auth_type TEXT,
    starttls INTEGER NOT NULL DEFAULT 1,
    shared INTEGER NOT NULL DEFAULT 0,
    is_default INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE email_recipient_v2 (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    email TEXT NOT NULL,
    is_default INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE oidc_group_mapping (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    group_name TEXT NOT NULL,
    permissions_json TEXT,
    library_ids_json TEXT
);

CREATE TABLE oidc_session (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    state TEXT NOT NULL UNIQUE,
    nonce TEXT,
    code_verifier TEXT,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    expires_at TEXT NOT NULL
);

CREATE TABLE reading_sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    book_type TEXT,
    started_at TEXT NOT NULL DEFAULT (datetime('now')),
    ended_at TEXT,
    duration_seconds INTEGER
);
CREATE INDEX idx_rs_user_book ON reading_sessions(user_id, book_id);

CREATE TABLE audit_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER,
    action TEXT NOT NULL,
    entity_type TEXT,
    entity_id INTEGER,
    message TEXT,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_audit_created ON audit_log(created_at);

CREATE TABLE tasks (
    id TEXT PRIMARY KEY,
    type TEXT NOT NULL,
    status TEXT NOT NULL,
    message TEXT,
    progress INTEGER,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now')),
    completed_at TEXT
);

CREATE TABLE metadata_fetch_jobs (
    id TEXT PRIMARY KEY,
    user_id INTEGER,
    status TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT
);

CREATE TABLE metadata_fetch_proposals (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    job_id TEXT NOT NULL REFERENCES metadata_fetch_jobs(id) ON DELETE CASCADE,
    book_id INTEGER NOT NULL,
    provider TEXT,
    status TEXT NOT NULL DEFAULT 'PENDING',
    metadata_json TEXT
);

CREATE TABLE share_link (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    book_id INTEGER NOT NULL REFERENCES book(id) ON DELETE CASCADE,
    from_user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    to_user_id INTEGER,
    to_email TEXT,
    kind TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
