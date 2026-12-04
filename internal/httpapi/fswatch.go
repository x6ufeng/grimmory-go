package httpapi

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/fswatch"
	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/scan"
	"github.com/x6ufeng/grimmory-go/internal/storage"
)

// StartFileWatcher registers library roots (where watch=true) and the bookdrop
// folder, then begins processing fsnotify events.
func (s *Server) StartFileWatcher(ctx context.Context) error {
	w, err := fswatch.New(fswatch.Options{
		Debounce:   500 * time.Millisecond,
		OnLibrary:  s.onLibraryFSEvent,
		OnBookdrop: s.onBookdropFSEvent,
	})
	if err != nil {
		return err
	}
	s.Watcher = w
	if err := w.SetBookdrop(s.Layout.BookdropDir); err != nil {
		slog.Warn("bookdrop watch", "err", err)
	}
	libs, err := s.Store.ListLibraries(ctx)
	if err != nil {
		return err
	}
	for _, lib := range libs {
		s.syncLibraryWatch(lib.ID)
	}
	return nil
}

func (s *Server) StopFileWatcher() {
	if s.Watcher != nil {
		_ = s.Watcher.Close()
		s.Watcher = nil
	}
}

func (s *Server) syncLibraryWatch(libraryID int64) {
	if s.Watcher == nil {
		return
	}
	lib, err := s.Store.GetLibrary(context.Background(), libraryID)
	if err != nil || lib == nil {
		s.Watcher.UnregisterLibrary(libraryID)
		return
	}
	if !lib.Watch {
		s.Watcher.UnregisterLibrary(libraryID)
		return
	}
	roots := make([]string, 0, len(lib.Paths))
	for _, p := range lib.Paths {
		if strings.TrimSpace(p.Path) != "" {
			roots = append(roots, p.Path)
		}
	}
	if err := s.Watcher.RegisterLibrary(libraryID, roots); err != nil {
		slog.Warn("library watch register", "libraryId", libraryID, "err", err)
	}
}

func (s *Server) onLibraryFSEvent(ev fswatch.LibraryEvent) {
	ctx := context.Background()
	switch ev.Kind {
	case fswatch.KindRemove:
		s.handleLibraryFileRemoved(ctx, ev)
	case fswatch.KindCreate, fswatch.KindWrite:
		s.handleLibraryFileAdded(ctx, ev)
	}
}

func (s *Server) handleLibraryFileAdded(ctx context.Context, ev fswatch.LibraryEvent) {
	if ev.IsDir {
		// Walk new directory for book files (nested creates).
		_ = filepath.WalkDir(ev.Path, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if !storage.IsBookExtension(ext) {
				return nil
			}
			s.importWatchedFile(ctx, ev.LibraryID, path)
			return nil
		})
		return
	}
	s.importWatchedFile(ctx, ev.LibraryID, ev.Path)
}

func (s *Server) importWatchedFile(ctx context.Context, libraryID int64, path string) {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() || fi.Size() == 0 {
		return
	}
	lib, err := s.Store.GetLibrary(ctx, libraryID)
	if err != nil || lib == nil {
		return
	}
	abs, _ := filepath.Abs(path)
	var pathID *int64
	for i := range lib.Paths {
		root, _ := filepath.Abs(lib.Paths[i].Path)
		if abs == root || strings.HasPrefix(abs, root+string(os.PathSeparator)) {
			id := lib.Paths[i].ID
			pathID = &id
			break
		}
	}
	id, err := scan.ImportOne(ctx, s.Store, s.Layout, libraryID, pathID, abs)
	if err != nil {
		slog.Warn("watch import", "path", abs, "err", err)
		return
	}
	if book, err := s.Store.GetBook(ctx, id, 0); err == nil && book != nil {
		s.broadcastBookAdd(book)
	}
}

func (s *Server) handleLibraryFileRemoved(ctx context.Context, ev fswatch.LibraryEvent) {
	if ev.IsDir {
		return
	}
	abs, _ := filepath.Abs(ev.Path)
	if _, err := os.Stat(abs); err == nil {
		// File reappeared (rename bounce); ignore.
		return
	}
	bookID, _, ok, err := s.Store.FindFileByHashOrPath(ctx, "", abs)
	if err != nil || !ok {
		return
	}
	if err := s.Store.DeleteBooks(ctx, []int64{bookID}); err != nil {
		slog.Warn("watch delete book", "bookId", bookID, "err", err)
		return
	}
	s.broadcastBooksRemove([]int64{bookID})
}

func (s *Server) onBookdropFSEvent(ev fswatch.BookdropEvent) {
	ctx := context.Background()
	switch ev.Kind {
	case fswatch.KindRemove:
		abs, _ := filepath.Abs(ev.Path)
		if _, err := os.Stat(abs); err == nil {
			return
		}
		_ = s.Store.DeleteBookdropByPath(ctx, abs)
		s.broadcastBookdrop()
	case fswatch.KindCreate, fswatch.KindWrite:
		if ev.IsDir {
			_ = filepath.WalkDir(ev.Path, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				s.intakeBookdropFile(ctx, path)
				return nil
			})
			return
		}
		s.intakeBookdropFile(ctx, ev.Path)
	}
}

func (s *Server) intakeBookdropFile(ctx context.Context, path string) {
	ext := strings.ToLower(filepath.Ext(path))
	if !storage.IsBookExtension(ext) {
		return
	}
	abs, _ := filepath.Abs(path)
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() || fi.Size() == 0 {
		return
	}
	info, _ := metadata.ParseFile(abs)
	if _, err := s.Store.UpsertBookdrop(ctx, abs, filepath.Base(abs), strings.TrimPrefix(ext, "."), fi.Size(), map[string]any{
		"title": info.Title, "authors": info.Authors, "isbn13": info.ISBN13, "publisher": info.Publisher,
	}); err != nil {
		slog.Warn("bookdrop watch upsert", "path", abs, "err", err)
		return
	}
	s.broadcastBookdrop()
}
