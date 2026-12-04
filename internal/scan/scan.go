package scan

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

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

func Library(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64) (Result, error) {
	lib, err := st.GetLibrary(ctx, libraryID)
	if err != nil {
		return Result{}, err
	}
	var res Result
	allowed := map[string]bool{}
	for _, f := range lib.AllowedFormats {
		allowed[strings.ToUpper(f)] = true
	}
	for _, p := range lib.Paths {
		lpID := p.ID
		err := filepath.WalkDir(p.Path, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				slog.Warn("scan walk", "path", path, "err", err)
				res.Errors++
				return nil
			}
			if d.IsDir() {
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
			if err := importFile(ctx, st, layout, libraryID, &lpID, path, typ, ext); err != nil {
				slog.Warn("import failed", "path", path, "err", err)
				res.Errors++
				return nil
			}
			res.Imported++
			return nil
		})
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

func ImportOne(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64, libraryPathID *int64, path string) (int64, error) {
	ext := strings.ToLower(filepath.Ext(path))
	return importFileID(ctx, st, layout, libraryID, libraryPathID, path, storage.BookTypeFromExt(ext), ext)
}

func importFile(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64, libraryPathID *int64, path, typ, ext string) error {
	_, err := importFileID(ctx, st, layout, libraryID, libraryPathID, path, typ, ext)
	return err
}

func importFileID(ctx context.Context, st *store.Store, layout storage.Layout, libraryID int64, libraryPathID *int64, path, typ, ext string) (int64, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return 0, err
	}
	hash, err := fileHash(abs)
	if err != nil {
		return 0, err
	}
	if bookID, fileID, ok, err := st.FindFileByHashOrPath(ctx, hash, abs); err != nil {
		return 0, err
	} else if ok {
		_ = st.UpdateFileHash(ctx, fileID, hash)
		return bookID, nil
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
		return 0, err
	}
	if len(info.Cover) > 0 {
		if h, err := layout.SaveCover(id, bytes.NewReader(info.Cover)); err == nil {
			_ = st.SetCoverHash(ctx, id, h)
		}
	}
	return id, nil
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
