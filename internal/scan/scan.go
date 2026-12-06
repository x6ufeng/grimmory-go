package scan

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/x6ufeng/grimmory-go/internal/fingerprint"
	"github.com/x6ufeng/grimmory-go/internal/metadata"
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

func Library(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64) (Result, error) {
	return LibraryWithProgress(ctx, st, layout, libraryID, nil)
}

func LibraryWithProgress(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64, progress ProgressFunc) (Result, error) {
	lib, err := st.GetLibrary(ctx, libraryID)
	if err != nil {
		return Result{}, err
	}
	var res Result
	allowed := map[string]bool{}
	for _, f := range lib.AllowedFormats {
		allowed[strings.ToUpper(f)] = true
	}

	type item struct {
		path string
		lpID int64
	}
	var items []item
	present := map[string]bool{}
	pathAccessible := true
	for _, p := range lib.Paths {
		lpID := p.ID
		if _, err := os.Stat(p.Path); err != nil {
			// Library path offline: never delete its books on rescan.
			pathAccessible = false
			slog.Warn("library path not accessible, skipping deletion pass for it", "path", p.Path, "err", err)
			continue
		}
		_ = filepath.WalkDir(p.Path, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if shouldIgnoreDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if shouldIgnoreFile(d.Name()) {
				return nil
			}
			if fi, err := d.Info(); err == nil && fi.Size() == 0 {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if !storage.IsBookExtension(ext) {
				return nil
			}
			typ := storage.BookTypeFromExt(ext)
			if len(allowed) > 0 && !allowed[typ] && !allowed[strings.TrimPrefix(ext, ".")] {
				return nil
			}
			abs, _ := filepath.Abs(path)
			present[abs] = true
			items = append(items, item{path: path, lpID: lpID})
			return nil
		})
	}
	total := len(items)
	for i, it := range items {
		lpID := it.lpID
		ext := strings.ToLower(filepath.Ext(it.path))
		typ := storage.BookTypeFromExt(ext)
		id, imported, title, err := importFileID(ctx, st, layout, libraryID, &lpID, it.path, typ, ext)
		processed := i + 1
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

var tempFileExts = map[string]bool{
	".part": true, ".tmp": true, ".bak": true, ".crdownload": true,
	".download": true, ".partial": true, ".swp": true, ".DS_Store": true,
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
	ext := strings.ToLower(filepath.Ext(path))
	id, _, _, err := importFileID(ctx, st, layout, libraryID, libraryPathID, path, storage.BookTypeFromExt(ext), ext)
	return id, err
}

func importFile(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64, libraryPathID *int64, path, typ, ext string) error {
	_, _, _, err := importFileID(ctx, st, layout, libraryID, libraryPathID, path, typ, ext)
	return err
}

// importFileID returns bookID, whether a new row was inserted, title, error.
func importFileID(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64, libraryPathID *int64, path, typ, ext string) (int64, bool, string, error) {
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

	if bookID, fileID, ok, err := st.FindFileByHashOrPath(ctx, hash, abs); err != nil {
		return 0, false, "", err
	} else if ok {
		_ = st.UpdateFileHash(ctx, fileID, hash)
		title := filepath.Base(abs)
		if b, err := st.GetBook(ctx, bookID, 0); err == nil && b.Metadata != nil && b.Metadata.Title != "" {
			title = b.Metadata.Title
		}
		return bookID, false, title, nil
	}
	info, _ := metadata.ParseFile(abs)
	sizeKb := fi.Size() / 1024
	in := store.BookInsert{
		LibraryID:     libraryID,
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
		// Race: another scanner inserted the same path/hash.
		if bookID, fileID, ok, _ := st.FindFileByHashOrPath(ctx, hash, abs); ok {
			_ = st.UpdateFileHash(ctx, fileID, hash)
			title := info.Title
			if title == "" {
				title = filepath.Base(abs)
			}
			return bookID, false, title, nil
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

func fileHash(path string) (string, error) {
	return fingerprint.File(path)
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
		ext := strings.ToLower(filepath.Ext(path))
		if !storage.IsBookExtension(ext) {
			return nil
		}
		abs, _ := filepath.Abs(path)
		fi, err := os.Stat(abs)
		if err != nil {
			return nil
		}
		info, _ := metadata.ParseFile(abs)
		if _, err := st.UpsertBookdrop(ctx, abs, filepath.Base(abs), strings.TrimPrefix(ext, "."), fi.Size(), map[string]any{
			"title": info.Title, "authors": info.Authors, "isbn13": info.ISBN13, "publisher": info.Publisher,
		}); err != nil {
			slog.Warn("bookdrop upsert", "path", abs, "err", err)
			return nil
		}
		n++
		return nil
	})
	return n, nil
}
