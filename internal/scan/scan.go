package scan

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/x6ufeng/grimmory-go/internal/fingerprint"
	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/storage"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

type Result struct {
	Imported int
	Skipped  int
	Errors   int
}

// ProgressFunc is called after each file is considered (imported or skipped).
type ProgressFunc func(processed, total int, bookTitle string, bookID int64, imported bool)

// inFlight dedupes concurrent imports of the same absolute path / hash.
var inFlight sync.Map // key string -> *sync.Mutex

func lockKey(key string) func() {
	v, _ := inFlight.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

var defaultFormatPriority = []string{"EPUB", "AZW3", "MOBI", "PDF", "CBX", "FB2"}

func Library(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64) (Result, error) {
	return LibraryWithProgress(ctx, st, layout, libraryID, nil)
}

func LibraryWithProgress(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64, progress ProgressFunc) (Result, error) {
	lib, err := st.GetLibrary(ctx, libraryID)
	if err != nil {
		return Result{}, err
	}
	var res Result

	type item struct {
		path    string
		absRoot string
		lpID    int64
		ext     string
		typ     string
	}
	var items []item
	present := map[string]bool{}
	dirsWithSubdirs := map[string]bool{}
	pathAccessible := true

	for _, p := range lib.Paths {
		lpID := p.ID
		if _, err := os.Stat(p.Path); err != nil {
			pathAccessible = false
			slog.Warn("library path not accessible, skipping deletion pass for it", "path", p.Path, "err", err)
			continue
		}
		absRoot, err := filepath.Abs(p.Path)
		if err != nil {
			absRoot = p.Path
		}
		absRoot = filepath.Clean(absRoot)

		_ = filepath.WalkDir(p.Path, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			absPath, aerr := filepath.Abs(path)
			if aerr != nil {
				absPath = path
			}
			absPath = filepath.Clean(absPath)

			if d.IsDir() {
				if absPath != absRoot {
					if shouldIgnoreDir(d.Name()) {
						return filepath.SkipDir
					}
					if _, ierr := os.Stat(filepath.Join(path, ".ignore")); ierr == nil {
						return filepath.SkipDir
					}
					parent := filepath.Clean(filepath.Dir(absPath))
					if parent != absRoot {
						dirsWithSubdirs[parent] = true
					}
				} else {
					if _, ierr := os.Stat(filepath.Join(path, ".ignore")); ierr == nil {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if shouldIgnoreFile(d.Name()) {
				return nil
			}
			if fi, err := d.Info(); err == nil && fi.Size() == 0 {
				return nil
			}
			ext := fileExtNormalized(path)
			if !storage.IsBookExtension(ext) {
				return nil
			}
			if !IsAllowedFormat(lib.AllowedFormats, path) {
				return nil
			}
			typ := storage.BookTypeFromExt(ext)
			present[absPath] = true
			items = append(items, item{path: absPath, absRoot: absRoot, lpID: lpID, ext: ext, typ: typ})
			return nil
		})
	}

	// Group files according to OrganizationMode.
	mode := strings.ToUpper(strings.TrimSpace(lib.OrganizationMode))
	if mode == "" {
		mode = "AUTO_DETECT"
	}

	type bookGroup struct {
		files []item
	}

	var groups []bookGroup
	switch mode {
	case "SINGLE_FILE":
		for _, it := range items {
			groups = append(groups, bookGroup{files: []item{it}})
		}
	case "BOOK_PER_FOLDER":
		byKey := map[string]int{}
		for _, it := range items {
			dir := filepath.Dir(it.path)
			key := dir
			if dir == it.absRoot {
				key = dir + "|" + fileStemLower(it.path)
			}
			if idx, ok := byKey[key]; ok {
				groups[idx].files = append(groups[idx].files, it)
			} else {
				byKey[key] = len(groups)
				groups = append(groups, bookGroup{files: []item{it}})
			}
		}
	default: // AUTO_DETECT
		// Identify leaf directories (no subdirs) with >=2 ebook files of distinct extensions.
		dirFiles := map[string][]item{}
		for _, it := range items {
			dir := filepath.Dir(it.path)
			if dir != it.absRoot {
				dirFiles[dir] = append(dirFiles[dir], it)
			}
		}
		folderGrouped := map[string]bool{}
		for dir, fl := range dirFiles {
			if dirsWithSubdirs[dir] || len(fl) < 2 {
				continue
			}
			exts := map[string]bool{}
			allDistinct := true
			for _, f := range fl {
				if exts[f.ext] {
					allDistinct = false
					break
				}
				exts[f.ext] = true
			}
			if allDistinct {
				folderGrouped[dir] = true
			}
		}
		byKey := map[string]int{}
		for _, it := range items {
			dir := filepath.Dir(it.path)
			key := dir + "|" + fileStemLower(it.path)
			if folderGrouped[dir] {
				key = dir
			}
			if idx, ok := byKey[key]; ok {
				groups[idx].files = append(groups[idx].files, it)
			} else {
				byKey[key] = len(groups)
				groups = append(groups, bookGroup{files: []item{it}})
			}
		}
	}

	// Sort each group's files by FormatPriority.
	for gi := range groups {
		if len(groups[gi].files) > 1 {
			sort.SliceStable(groups[gi].files, func(i, j int) bool {
				pi := formatPriorityRank(lib.FormatPriority, groups[gi].files[i].typ, groups[gi].files[i].ext)
				pj := formatPriorityRank(lib.FormatPriority, groups[gi].files[j].typ, groups[gi].files[j].ext)
				if pi != pj {
					return pi < pj
				}
				return groups[gi].files[i].path < groups[gi].files[j].path
			})
		}
	}

	total := len(items)
	processed := 0
	for _, grp := range groups {
		var groupBookID int64
		var groupTitle string
		// First check if any file in the group is already recorded in the DB.
		for _, it := range grp.files {
			if hash, herr := fileHash(it.path); herr == nil {
				if bID, _, _, _, _, ok, _ := st.FindFileRecordByHashOrPath(ctx, hash, it.path); ok && bID != 0 {
					groupBookID = bID
					break
				}
			}
		}

		for _, it := range grp.files {
			lpID := it.lpID
			var (
				id       int64
				imported bool
				title    string
				err      error
			)
			if groupBookID == 0 {
				id, imported, title, err = importFileID(ctx, st, layout, lib, &lpID, it.path, it.typ, it.ext, false)
				if err == nil && id != 0 {
					groupBookID = id
					groupTitle = title
				}
			} else {
				id, imported, title, err = importOrAttachToBook(ctx, st, it.absRoot, groupBookID, it.path, it.typ, it.ext)
				if title == "" {
					title = groupTitle
				}
			}
			processed++
			if err != nil {
				slog.Warn("import failed", "path", it.path, "err", err)
				res.Errors++
				if progress != nil {
					progress(processed, total, filepath.Base(it.path), 0, false)
				}
				continue
			}
			if imported {
				res.Imported++
			} else {
				res.Skipped++
			}
			if progress != nil {
				progress(processed, total, title, id, imported)
			}
		}
	}

	// Deletion pass: soft-delete books whose files vanished from disk.
	// Guard: never run when no files were found at all (protects against an
	// offline mount wiping the library).
	if pathAccessible && total > 0 {
		if removed, err := st.SoftDeleteMissingFiles(ctx, libraryID, present); err != nil {
			slog.Warn("deletion pass failed", "library", libraryID, "err", err)
		} else if removed > 0 {
			slog.Info("soft-deleted missing books", "library", libraryID, "count", removed)
		}
	}
	return res, nil
}

// IsAllowedFormat reports whether filePath matches allowedFormats (case-insensitively).
// An empty allowedFormats list permits all supported book formats.
func IsAllowedFormat(allowedFormats []string, filePath string) bool {
	if len(allowedFormats) == 0 {
		return true
	}
	ext := fileExtNormalized(filePath)
	extNoDot := strings.ToUpper(strings.TrimPrefix(ext, "."))
	typ := strings.ToUpper(storage.BookTypeFromExt(ext))
	for _, f := range allowedFormats {
		norm := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(f), "."))
		if norm == "" {
			continue
		}
		if norm == typ || norm == extNoDot {
			return true
		}
	}
	return false
}

// ShouldIgnorePath reports whether fullPath (under root) should be ignored due to
// hidden segments, temp extensions, or a .ignore marker file in any ancestor directory.
func ShouldIgnorePath(root, fullPath string) bool {
	base := filepath.Base(fullPath)
	if shouldIgnoreFile(base) {
		return true
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = root
	}
	absPath, err := filepath.Abs(fullPath)
	if err != nil {
		absPath = fullPath
	}
	absRoot = filepath.Clean(absRoot)
	dir := filepath.Clean(filepath.Dir(absPath))
	for {
		if _, err := os.Stat(filepath.Join(dir, ".ignore")); err == nil {
			return true
		}
		if dir == absRoot {
			break
		}
		if shouldIgnoreDir(filepath.Base(dir)) {
			return true
		}
		parent := filepath.Clean(filepath.Dir(dir))
		if parent == dir || !strings.HasPrefix(parent, absRoot) {
			break
		}
		dir = parent
	}
	return false
}

func fileExtNormalized(p string) string {
	if strings.HasSuffix(strings.ToLower(p), ".fb2.zip") {
		return ".fb2.zip"
	}
	return strings.ToLower(filepath.Ext(p))
}

func fileStemLower(p string) string {
	base := filepath.Base(p)
	if strings.HasSuffix(strings.ToLower(base), ".fb2.zip") {
		return strings.ToLower(base[:len(base)-len(".fb2.zip")])
	}
	return strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
}

func formatPriorityRank(priority []string, typ, ext string) int {
	list := priority
	if len(list) == 0 {
		list = defaultFormatPriority
	}
	extNoDot := strings.ToUpper(strings.TrimPrefix(ext, "."))
	typUp := strings.ToUpper(typ)
	for idx, p := range list {
		norm := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(p), "."))
		if norm == typUp || norm == extNoDot {
			return idx
		}
	}
	return len(list) + 1
}

var tempFileExts = map[string]bool{
	".part": true, ".tmp": true, ".bak": true, ".crdownload": true,
	".download": true, ".partial": true, ".swp": true, ".ds_store": true,
}

var ignoredDirs = map[string]bool{
	".ignore": true, "#recycle": true, "@eadir": true, ".caltrash": true,
	"$recycle.bin": true, ".git": true, ".stfolder": true, "system volume information": true,
}

func shouldIgnoreDir(name string) bool {
	n := strings.ToLower(name)
	if strings.HasPrefix(n, ".") {
		return true
	}
	return ignoredDirs[n]
}

func shouldIgnoreFile(name string) bool {
	n := strings.ToLower(name)
	if strings.HasPrefix(n, ".") {
		return true
	}
	if tempFileExts[n] {
		return true
	}
	ext := strings.ToLower(filepath.Ext(n))
	return tempFileExts[ext]
}

func ImportOne(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64, libraryPathID *int64, path string) (int64, error) {
	lib, err := st.GetLibrary(ctx, libraryID)
	if err != nil {
		return 0, err
	}
	id, _, err := ImportOneResult(ctx, st, layout, lib, libraryPathID, path)
	return id, err
}

// ImportOneResult imports a single file (or restores/updates/attaches to an existing book)
// and reports whether a new or restored book should be treated as newly added.
func ImportOneResult(ctx context.Context, st *store.Store, layout storage.Layout, lib *model.Library, libraryPathID *int64, path string) (int64, bool, error) {
	ext := fileExtNormalized(path)
	id, imported, _, err := importFileID(ctx, st, layout, lib, libraryPathID, path, storage.BookTypeFromExt(ext), ext, true)
	return id, imported, err
}

func importOrAttachToBook(ctx context.Context, st *store.Store, libRoot string, bookID int64, path, typ, ext string) (int64, bool, string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	unlock := lockKey("path:" + abs)
	defer unlock()

	fi, err := os.Stat(abs)
	if err != nil {
		return 0, false, "", err
	}
	hash, err := fileHash(abs)
	if err != nil {
		return 0, false, "", err
	}
	unlockHash := lockKey("hash:" + hash)
	defer unlockHash()

	if existingBookID, fileID, prevPath, prevHash, bookDeleted, ok, err := st.FindFileRecordByHashOrPath(ctx, hash, abs); err != nil {
		return 0, false, "", err
	} else if ok {
		if bookDeleted {
			_ = st.RestoreBook(ctx, existingBookID)
		}
		if prevPath != abs || prevHash != hash {
			sub := relativeSubDir(libRoot, abs)
			_ = st.UpdateFileMeta(ctx, fileID, abs, filepath.Base(abs), sub, strings.TrimPrefix(ext, "."), hash, fi.Size()/1024)
		}
		return existingBookID, bookDeleted, filepath.Base(abs), nil
	}

	sub := relativeSubDir(libRoot, abs)
	_, err = st.AddBookFile(ctx, bookID, store.FileInsert{
		FileName:    filepath.Base(abs),
		FilePath:    abs,
		FileSubPath: sub,
		BookType:    typ,
		Extension:   strings.TrimPrefix(ext, "."),
		FileSizeKb:  fi.Size() / 1024,
		FileHash:    hash,
		IsBook:      true,
		FolderBased: false,
	})
	if err != nil {
		return 0, false, "", err
	}
	return bookID, false, filepath.Base(abs), nil
}

// importFileID returns bookID, whether a new (or restored) book was added, title, error.
func importFileID(ctx context.Context, st *store.Store, layout storage.Layout, lib *model.Library, libraryPathID *int64, path, typ, ext string, checkExistingDir bool) (int64, bool, string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	unlock := lockKey("path:" + abs)
	defer unlock()

	fi, err := os.Stat(abs)
	if err != nil {
		return 0, false, "", err
	}
	hash, err := fileHash(abs)
	if err != nil {
		return 0, false, "", err
	}
	unlockHash := lockKey("hash:" + hash)
	defer unlockHash()

	libRoot := libraryRootForPath(lib, libraryPathID, abs)

	if bookID, fileID, prevPath, prevHash, bookDeleted, ok, err := st.FindFileRecordByHashOrPath(ctx, hash, abs); err != nil {
		return 0, false, "", err
	} else if ok {
		if bookDeleted {
			_ = st.RestoreBook(ctx, bookID)
		}
		if prevPath != abs || prevHash != hash {
			sub := relativeSubDir(libRoot, abs)
			_ = st.UpdateFileMeta(ctx, fileID, abs, filepath.Base(abs), sub, strings.TrimPrefix(ext, "."), hash, fi.Size()/1024)
		}
		title := filepath.Base(abs)
		if b, err := st.GetBook(ctx, bookID, 0); err == nil && b.Metadata != nil && b.Metadata.Title != "" {
			title = b.Metadata.Title
		}
		return bookID, bookDeleted, title, nil
	}

	if checkExistingDir && lib != nil {
		mode := strings.ToUpper(strings.TrimSpace(lib.OrganizationMode))
		if mode != "SINGLE_FILE" {
			dir := filepath.Dir(abs)
			if mode == "BOOK_PER_FOLDER" && dir != libRoot {
				if existingBookID, found, _ := st.FindBookInDir(ctx, lib.ID, dir, "", false); found && existingBookID != 0 {
					return importOrAttachToBook(ctx, st, libRoot, existingBookID, abs, typ, ext)
				}
			} else if existingBookID, found, _ := st.FindBookInDir(ctx, lib.ID, dir, fileStemLower(abs), true); found && existingBookID != 0 {
				return importOrAttachToBook(ctx, st, libRoot, existingBookID, abs, typ, ext)
			}
		}
	}

	info, _ := metadata.ParseFile(abs)
	sizeKb := fi.Size() / 1024
	sub := relativeSubDir(libRoot, abs)
	in := store.BookInsert{
		LibraryID:     lib.ID,
		LibraryPathID: libraryPathID,
		Title:         info.Title,
		Subtitle:      info.Subtitle,
		Description:   info.Description,
		Publisher:     info.Publisher,
		ISBN13:        info.ISBN13,
		ISBN10:        info.ISBN10,
		Language:      info.Language,
		PageCount:     info.PageCount,
		SeriesName:    info.SeriesName,
		SeriesNumber:  info.SeriesNumber,
		Authors:       info.Authors,
		Categories:    info.Subjects,
		File: store.FileInsert{
			FileName:    filepath.Base(abs),
			FilePath:    abs,
			FileSubPath: sub,
			BookType:    typ,
			Extension:   strings.TrimPrefix(ext, "."),
			FileSizeKb:  sizeKb,
			FileHash:    hash,
			IsBook:      true,
			FolderBased: false,
		},
	}
	if info.PublishedDate != "" {
		d := info.PublishedDate
		in.PublishedDate = &d
	}
	id, err := st.InsertBook(ctx, in)
	if err != nil {
		if bookID, fileID, _, _, bookDeleted, ok, _ := st.FindFileRecordByHashOrPath(ctx, hash, abs); ok {
			if bookDeleted {
				_ = st.RestoreBook(ctx, bookID)
			}
			_ = st.UpdateFileHash(ctx, fileID, hash)
			title := info.Title
			if title == "" {
				title = filepath.Base(abs)
			}
			return bookID, bookDeleted, title, nil
		}
		return 0, false, "", err
	}
	_ = st.AutoAddBookToKoboShelves(ctx, id)
	if len(info.Cover) > 0 {
		if h, err := layout.SaveCover(id, bytes.NewReader(info.Cover)); err == nil {
			_ = st.SetCoverHash(ctx, id, h)
		}
	}
	title := info.Title
	if title == "" {
		title = filepath.Base(abs)
	}
	return id, true, title, nil
}

func libraryRootForPath(lib *model.Library, libraryPathID *int64, abs string) string {
	if lib == nil {
		return ""
	}
	for _, p := range lib.Paths {
		if libraryPathID != nil && p.ID == *libraryPathID {
			if r, err := filepath.Abs(p.Path); err == nil {
				return filepath.Clean(r)
			}
			return filepath.Clean(p.Path)
		}
	}
	for _, p := range lib.Paths {
		r, err := filepath.Abs(p.Path)
		if err != nil {
			r = p.Path
		}
		r = filepath.Clean(r)
		if strings.HasPrefix(abs, r+string(filepath.Separator)) {
			return r
		}
	}
	return ""
}

func relativeSubDir(libRoot, abs string) string {
	if libRoot == "" {
		return ""
	}
	rel, err := filepath.Rel(libRoot, filepath.Dir(abs))
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

func fileHash(path string) (string, error) {
	return fingerprint.File(path)
}

// ExtractBookdropMetadata converts parsed metadata.Info into the map stored in bookdrop_file.
func ExtractBookdropMetadata(info metadata.Info) map[string]any {
	m := map[string]any{
		"title": info.Title,
	}
	if info.Subtitle != "" {
		m["subtitle"] = info.Subtitle
	}
	if len(info.Authors) > 0 {
		m["authors"] = info.Authors
	}
	if info.Publisher != "" {
		m["publisher"] = info.Publisher
	}
	if info.PublishedDate != "" {
		m["publishedDate"] = info.PublishedDate
	}
	if info.Description != "" {
		m["description"] = info.Description
	}
	if info.Language != "" {
		m["language"] = info.Language
	}
	if info.ISBN13 != "" {
		m["isbn13"] = info.ISBN13
	}
	if info.ISBN10 != "" {
		m["isbn10"] = info.ISBN10
	}
	if info.Asin != "" {
		m["asin"] = info.Asin
	}
	if info.SeriesName != "" {
		m["seriesName"] = info.SeriesName
	}
	if info.SeriesNumber != nil {
		m["seriesNumber"] = *info.SeriesNumber
	}
	if info.SeriesTotal != nil {
		m["seriesTotal"] = *info.SeriesTotal
	}
	if info.PageCount != nil {
		m["pageCount"] = *info.PageCount
	}
	if len(info.Subjects) > 0 {
		m["categories"] = info.Subjects
	}
	return m
}

func Bookdrop(ctx context.Context, st *store.Store, layout storage.Layout) (int, error) {
	dir := layout.BookdropDir
	if dir == "" {
		return 0, nil
	}
	if _, err := os.Stat(dir); err != nil {
		return 0, nil
	}
	n := 0
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if shouldIgnoreFile(d.Name()) {
			return nil
		}
		ext := fileExtNormalized(path)
		if !storage.IsBookExtension(ext) {
			return nil
		}
		abs, _ := filepath.Abs(path)
		fi, err := os.Stat(abs)
		if err != nil || fi.Size() == 0 {
			return nil
		}
		info, _ := metadata.ParseFile(abs)
		if _, err := st.UpsertBookdrop(ctx, abs, filepath.Base(abs), strings.TrimPrefix(ext, "."), fi.Size(), ExtractBookdropMetadata(info)); err != nil {
			slog.Warn("bookdrop upsert", "path", abs, "err", err)
			return nil
		}
		n++
		return nil
	})
	return n, nil
}
