# Parity vs original Grimmory

Endpoint parity: all **350** upstream controller endpoints (`/tmp` diff of
`@RequestMapping`/`@*Mapping` vs registered chi routes) now have a Go
counterpart; the only exception is upstream's bare-root `/{shelfId}` shelf
routes, covered by `/api/v1/shelves/{shelfId}` instead (a bare root pattern
would hijack every single-segment URL).

Latest pass added: full `/api/v1/user-stats/**` reading+listening analytics
(27 endpoints), `/api/v1/app/**` mobile API, **Komga-compatible API**
(`/komga/api/v1|v2/**`, Basic auth via OPDS users), remaining Kobo device
endpoints, audit logs, OIDC group-mapping CRUD, OPDS users v2, icons, PDF
annotations, reviews/notes/bookmarks details, hardcover settings, metadata
tasks, books extras (physical, duplicates, attach-file, viewer settings,
download-all, additional files, bulk metadata, cover ops, comicinfo).
Migrations `000007`/`000008` add the required columns/tables.

## Done previously
- EPUB OPF metadata write-back + `.metadata.json` sidecar (LOCAL + settings gated)
- PUT `/api/v1/books/{id}/metadata` accepts `MetadataUpdateWrapper` and returns `BookMetadata`
- STOMP-lite `/ws` + scan `task-progress` / `book-add` / metadata-update broadcasts
- Scan skipped vs imported counts; path/hash in-flight locks; unique `book_file.file_path`
- Notes v2 / bookmarks / reading-sessions / sidecar export / recommendations+reviews empty lists / author get+photo / OIDC test stub
- PDF Info-dictionary write-back via pdfcpu (LOCAL + settings gated; backup/restore)
- CBZ ComicInfo.xml write-back (CBR/CB7 skipped with clear error unless convert enabled)
- Audiobook: MP3 ID3 write-back + folder `cover.jpg`
- EPUB cover embed/replace into package on metadata persist when library cover exists
- `clearFlags` / `replaceMode` / `mergeCategories|Moods|Tags` applied through `metaapply` + `ReplaceMetadata`
- Moods attached on book load and replaceable on metadata update
- Remaining STOMP producers: `book-update`, `books-remove`, `books-cover-update`, `book-metadata-batch-progress`, `bookdrop-file`, `session-revoked`, `log`
- Author browse: `/api/v1/authors/page`, `/facets`, `/facets/{name}`, `/ids`, photo upload + URL upload
- OPDS nav: libraries / shelves / recent (+ root links)
- Kobo analytics stubs: `POST .../v1/analytics/gettests` and `.../event`
- PDF catalog **XMP** write-back via pdfcpu (Info dict + Metadata stream; Dublin Core + `booklore:` fields/tags/moods; backup/restore)
- CBR/CB7 → CBZ convert-on-write when `convertCbrCb7ToCbz` is true (rardecode/sevenzip → zip; DB path updated); otherwise clear skip error
- Audiobook **M4B/M4A/FLAC/OGG/OPUS** native tag write-back via audiometa (MP3 still id3v2); folder cover still written
- Author match UI routes: `search-metadata` (empty list), `match` / `quick-match` / `auto-match` SSE / `unmatch` / `PUT` update / `search-photos` empty SSE (no invented provider data)
- OPDS trees: magic-shelves / series / authors / surprise; root nav links; catalog filters (`libraryId`, `author`, `series`, `magicShelfId`); cover acquisition links + `GET /opds/{bookId}/cover`
- STOMP isolation: `book-add` filtered by library assignment (admin sees all); `bookdrop-file` to admin/manageLibrary only
- `moveFilesToLibraryPattern` after metadata persist (pathpattern resolver + file rename + DB path update)
- **OPDS pagination** (`page` 1-based, `size` default 50 / max 100) on catalog, recent, authors, series
- **Multi-format acquisition** + download routes with `fileId`
- Catalog filters `shelfId` / `shelfIds`; broader STOMP library filtering on book-update/metadata/cover/remove; batch progress to initiator only
- **BookDrop API contract** aligned with Angular UI / original controller (notification, files page, finalize/discard/rescan/extract-pattern/bulk-edit)
- **STOMP `task-progress`**: initiator only (admin/manageLibrary fallback). SockJS not required; heart-beats `0,0` OK for rx-stomp
- **Mood facets** + page filter
- **Metadata manage** consolidate/delete (DB remap)
- **fsnotify library + BookDrop folder watching** (`internal/fswatch` + `Server.StartFileWatcher`)
- **Metadata manage write-back** after consolidate/delete + path moves
- Small UI API gaps: toggle locks, recalculate-match-scores no-op, metadata providers flags, bookdrop upload, audiobook-cover upload

## Done in the parity-fix pass (vs upstream behavior, beyond route presence)
- **DTO field names**: `Book.isPhysical` (was `physical`), `MagicShelf.isPublic` (was `publicShelf`); magic shelf save persists `isPublic`, and `GetMagicShelf` now allows public shelves (owner / public / admin) like upstream.
- **Bulk book ops contract**: `PUT /books/personal-rating` accepts `{ids, rating}` and returns `[{bookId, personalRating}]`; `POST /books/reset-personal-rating` and `/books/reset-progress` accept a bare JSON array and return response lists; `reset-progress` honors `?type=BOOKLORE|KOREADER|KOBO` (per-type column reset, KOBO also clears `kobo_reading_state`) with bulk permission checks; `POST /books/status` returns `[{bookId, readStatus, readStatusModifiedTime, dateFinished}]` with bulk permission check and sets `read_status_modified`.
- **`BookMetadata` DTO** extended to the full upstream field set (all provider IDs/ratings/review counts, `audiobookMetadata`/`comicMetadata`/`bookReviews`, `isFixedLayout`, `audiobookCoverUpdatedOn`, and all `*Locked` flags); `clearFlags` parsing covers all upstream fields and clears them in `metaapply.Apply`; null replaceMode with an empty incoming list no longer wipes categories/tags/moods.
- **Shelf list** responses now include `bookCount`.
- **Kobo**: `/v1/initialization` returns the full upstream `resources.json` with the 11 business routes rewritten to this server plus `image_host`/image templates and the `x-kobo-apitoken: e30=` header; `/v1/library/sync` paginates at 100 entries with `X-Kobo-Sync: continue`, emits `NewEntitlement` (with ReadingState) / `ChangedProductMetadata` / `ChangedEntitlement(removed)` and, on the final round, `ChangedReadingState` entries and shelf/magic-shelf `ChangedTag`s; `/v1/library/{id}/metadata` returns KoboBookMetadata-shaped list; `GET .../state` returns a real reading-state list (stored state or derived from web progress); `PUT .../state` persists device state and mirrors percent/status into `user_book_progress` (read status derived, never downgraded from READ); `/v1/auth/device` requires `UserKey` and returns AccessToken/RefreshToken/TrackingId; download advertises `EPUB3`/`EPUB3FL`/`KEPUB` per `koboSettings` (convertToKepub, fixed layout, CBX conversion) with real file sizes, and only converts to KEPUB when enabled and within `conversionLimitInMb` (non-EPUB/CBX → 400).
- **OPDS**: Basic auth now tries the dedicated OPDS v2 user table first (upstream behavior) with per-user `sort_order` applied to catalog/recent, falling back to main accounts; main-account Basic and Bearer JWT remain supported.
- **Scan**: rescan now soft-deletes books whose files disappeared (`SoftDeleteMissingFiles`), with offline-mount protection (inaccessible library path or zero files found ⇒ no deletion); hidden/temp/system files and directories (dotfiles, `.ignore`, `#recycle`, `@eaDir`, `.part/.tmp/.bak`, 0-byte) are skipped; CBZ scan reads `ComicInfo.xml` (title/series/number/summary/writer/publisher/genre/tags/date/pageCount/language/rating).
- **Progress side effects**: `PUT /books/{id}/progress` derives `read_status` (READING >0%, READ ≥99.5%, READ never downgraded) and `date_finished`.
- **KOReader**: auth requires an existing `koreader_user` row with matching `password_md5` and `sync_enabled=1` (no more auto-provisioning from arbitrary keys); `POST /api/koreader/users/create` returns 403 like upstream.
- **WS**: `/user/queue/log` payload now includes `severity` (what the Angular client reads) alongside `level`.

## Done in this pass
- **Sidecar bulk + import**
  - `POST /api/v1/books/{bookId}/sidecar/import`
  - `POST /api/v1/libraries/{libraryId}/sidecar/export-all` → `{message, exported}`
  - `POST /api/v1/libraries/{libraryId}/sidecar/import-all` → `{message, imported}`
  - Reuses `sidecar.Write` / `sidecar.Read` / new `sidecar.ToModel`; atomic writes unchanged
  - Import applies `ReplaceMetadata` then optional disk persist + library path move
- **Content restrictions**
  - Table `user_content_restriction` (migration `000005`)
  - CRUD: `GET/POST/PUT/DELETE /api/v1/users/{userId}/content-restrictions[/{id}]`
  - DTO shape: `{id,userId,restrictionType,mode,value,createdAt}`
  - Types: CATEGORY / TAG / MOOD / AGE_RATING / CONTENT_RATING; modes EXCLUDE / ALLOW_ONLY
  - Applied on books list/page/browse, get/batch (403 when blocked), OPDS catalog/recent/surprise
  - `ageRating` / `contentRating` loaded and persisted on `BookMetadata` (+ sidecar)
- **OIDC backchannel logout**
  - Public `POST /api/v1/auth/oidc/backchannel-logout` (`application/x-www-form-urlencoded`, `logout_token`)
  - Validates JWT via IdP JWKS (issuer/aud/events/backchannel-logout, no nonce, jti replay cache)
  - Revokes refresh tokens for matching `oidc_subject`; STOMP `session-revoked` reason `backchannel_logout`
  - Existing OIDC test stub kept; no fake IdP in production path

## Watcher differences vs Java Grimmory (documented partial)
- No `PendingDeletionPool` hash-based rename recovery (a rename may soft-delete then re-import; hash dedup limits duplicates)
- No multi-interval file-stability wait (single debounce; empty/partial files skipped when size==0)
- No `BOOK_PER_FOLDER` / folder-audiobook coalescing on watch events (full library scan still handles those layouts)
- No WatchService OVERFLOW → forced folder rescan path (missed events may need manual refresh)
- BookDrop has no separate “monitoring disabled” app setting; folder is watched whenever the process runs

## Still open
- Richer author auto-match / search-photos against live Amazon/DuckDuckGo providers (routes exist; results empty until providers are wired without inventing bios/ratings)
- Real similar-book recommendations (still `[]`; no invented scores)
- Public review download providers (still `[]`; no invented Goodreads ratings)
- CBR convert success path lacks a hermetic RAR fixture test (skip path + CBZ rewrite covered; needs a real RAR sample for convert round-trip)
- Full Spring-parity STOMP SEND / SockJS still intentionally omitted (current `/ws` satisfies the Angular client); `/topic/library-health` is not broadcast yet
- Match-score recalculation is acknowledged but does not compute scores yet
- OIDC backchannel `sid`-only logout is a no-op until logged-in OIDC sessions store `sid` (sub-based logout works); OIDC group→permission sync at login is CRUD-only, not applied from the groups claim
- Audiobook folder coalescing (≥2 audio files in a directory → one folder-based book) and `BOOK_PER_FOLDER`/multi-format book grouping are still not implemented; each file imports as its own book
- Scan-time metadata extraction still covers EPUB and CBZ(ComicInfo) only; PDF Info/XMP and audio ID3 are not parsed at import (write-back paths exist)
- MagicShelf `filterJson` supports ~30 of upstream's ~58 rule fields; unknown operators currently pass (upstream semantics differ)
- Metadata providers beyond Google/OpenLibrary/Goodreads/Kobo (Amazon, Hardcover, ComicVine, Douban, etc.) return empty lists
- Bookmarks lack `positionMs/trackIndex/pageNumber/priority/version` columns (audiobook resume position not persisted)
- KOReader PUT progress does not yet convert xpointer→CFI into epub progress or trigger cross-device sync; GET returns 200 empty progress instead of 404
- Komga book DTO still lacks `mediaProfile`/`number`/`numberSort`/metadata locks; series DTO lacks full metadata; `/v2/users/me` roles are always `USER`
- Audit log coverage is thinner than upstream (14 vs 52 audit points)
- OPDS entries lack some dc:* / series-meta fields; cover links are emitted even without a cover
