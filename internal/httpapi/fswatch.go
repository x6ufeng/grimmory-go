package httpapi

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/fingerprint"
	"github.com/x6ufeng/grimmory-go/internal/fswatch"
	"github.com/x6ufeng/grimmory-go/internal/metadata"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/scan"
	"github.com/x6ufeng/grimmory-go/internal/storage"
)

type pendingDeletion struct {
	libraryID int64
	bookID    int64
	fileID    int64
	filePath  string
	fileHash  string
	timer     *time.Timer
}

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
	s.watchMu.Lock()
	for k, pd := range s.pendingDeletions {
		if pd.timer != nil {
			pd.timer.Stop()
		}
		delete(s.pendingDeletions, k)
	}
	s.watchMu.Unlock()

	if s.Watcher != nil {
		_ = s.Watcher.Close()
		s.Watcher = nil
	}
}

func (s *Server) suppressWatchPath(paths ...string) {
	if s.Watcher == nil {
		return
	}
	for _, p := range paths {
		if strings.TrimSpace(p) != "" {
			s.Watcher.SuppressPath(p, 3*time.Second)
		}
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
		_ = filepath.WalkDir(ev.Path, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if !storage.IsBookExtension(ext) && !strings.HasSuffix(strings.ToLower(path), ".fb2.zip") {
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
	abs = filepath.Clean(abs)
	var pathID *int64
	var libRoot string
	for i := range lib.Paths {
		root, _ := filepath.Abs(lib.Paths[i].Path)
		root = filepath.Clean(root)
		if abs == root || strings.HasPrefix(abs, root+string(os.PathSeparator)) {
			id := lib.Paths[i].ID
			pathID = &id
			libRoot = root
			break
		}
	}
	if !scan.IsAllowedFormat(lib.AllowedFormats, abs) {
		return
	}
	if libRoot != "" && scan.ShouldIgnorePath(libRoot, abs) {
		return
	}

	if hash, herr := fingerprint.File(abs); herr == nil && hash != "" {
		if pd := s.claimPendingDeletion(hash, abs); pd != nil {
			sub := ""
			if libRoot != "" {
				if rel, rerr := filepath.Rel(libRoot, filepath.Dir(abs)); rerr == nil && rel != "." && !strings.HasPrefix(rel, "..") {
					sub = filepath.ToSlash(rel)
				}
			}
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(abs)), ".")
			_ = s.Store.UpdateFileLocation(ctx, pd.fileID, abs, filepath.Base(abs), sub, ext)
			_ = s.Store.UpdateFileHash(ctx, pd.fileID, hash)
			if book, err := s.Store.GetBook(ctx, pd.bookID, 0); err == nil && book != nil {
				s.broadcastBookUpdate(book)
			}
			return
		}
	}

	id, imported, err := scan.ImportOneResult(ctx, s.Store, s.Layout, lib, pathID, abs)
	if err != nil {
		slog.Warn("watch import", "path", abs, "err", err)
		return
	}
	if imported {
		if book, err := s.Store.GetBook(ctx, id, 0); err == nil && book != nil {
			s.broadcastBookAdd(book)
		}
	}
}

func (s *Server) handleLibraryFileRemoved(ctx context.Context, ev fswatch.LibraryEvent) {
	abs, _ := filepath.Abs(ev.Path)
	abs = filepath.Clean(abs)
	if ev.IsDir {
		files, err := s.Store.ListBookFilesUnderPrefix(ctx, ev.LibraryID, abs)
		if err != nil {
			return
		}
		for _, f := range files {
			if f.FilePath == "" {
				continue
			}
			if _, err := os.Stat(f.FilePath); err == nil {
				continue
			}
			s.schedulePendingDeletion(ev.LibraryID, f.BookID, f.ID, f.FilePath, f.FileHash)
		}
		return
	}
	if _, err := os.Stat(abs); err == nil {
		return
	}
	bookID, fileID, fileHash, ok, err := s.Store.FindFileDetailsByPath(ctx, abs)
	if err != nil || !ok {
		return
	}
	s.schedulePendingDeletion(ev.LibraryID, bookID, fileID, abs, fileHash)
}

func (s *Server) schedulePendingDeletion(libraryID, bookID, fileID int64, absPath, fileHash string) {
	delay := s.deleteGraceDelay
	if delay <= 0 {
		delay = 2500 * time.Millisecond
	}
	pd := &pendingDeletion{
		libraryID: libraryID,
		bookID:    bookID,
		fileID:    fileID,
		filePath:  absPath,
		fileHash:  fileHash,
	}

	s.watchMu.Lock()
	if s.pendingDeletions == nil {
		s.pendingDeletions = map[string]*pendingDeletion{}
	}
	pathKey := "path:" + absPath
	if old, ok := s.pendingDeletions[pathKey]; ok && old.timer != nil {
		old.timer.Stop()
	}
	s.pendingDeletions[pathKey] = pd
	if fileHash != "" {
		hashKey := "hash:" + fileHash
		if old, ok := s.pendingDeletions[hashKey]; ok && old.timer != nil {
			old.timer.Stop()
		}
		s.pendingDeletions[hashKey] = pd
	}
	pd.timer = time.AfterFunc(delay, func() {
		s.executePendingDeletion(pd)
	})
	s.watchMu.Unlock()
}

func (s *Server) claimPendingDeletion(hash, absPath string) *pendingDeletion {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	if s.pendingDeletions == nil {
		return nil
	}
	var pd *pendingDeletion
	if hash != "" {
		pd = s.pendingDeletions["hash:"+hash]
	}
	if pd == nil && absPath != "" {
		pd = s.pendingDeletions["path:"+absPath]
	}
	if pd == nil {
		return nil
	}
	if pd.timer != nil {
		pd.timer.Stop()
	}
	delete(s.pendingDeletions, "path:"+pd.filePath)
	if pd.fileHash != "" {
		delete(s.pendingDeletions, "hash:"+pd.fileHash)
	}
	return pd
}

func (s *Server) executePendingDeletion(pd *pendingDeletion) {
	s.watchMu.Lock()
	cur := s.pendingDeletions["path:"+pd.filePath]
	if cur != pd {
		s.watchMu.Unlock()
		return
	}
	delete(s.pendingDeletions, "path:"+pd.filePath)
	if pd.fileHash != "" {
		if hcur := s.pendingDeletions["hash:"+pd.fileHash]; hcur == pd {
			delete(s.pendingDeletions, "hash:"+pd.fileHash)
		}
	}
	s.watchMu.Unlock()

	if _, err := os.Stat(pd.filePath); err == nil {
		return
	}
	ctx := context.Background()
	isBook := true
	files, err := s.Store.ListBookFiles(ctx, pd.bookID, &isBook)
	if err != nil {
		return
	}
	if len(files) > 1 {
		if err := s.Store.DeleteBookFile(ctx, pd.bookID, pd.fileID); err != nil {
			slog.Warn("watch delete book_file", "bookId", pd.bookID, "fileId", pd.fileID, "err", err)
			return
		}
		if b, err := s.Store.GetBook(ctx, pd.bookID, 0); err == nil && b != nil {
			s.broadcastBookUpdate(b)
		}
		return
	}

	b, err := s.Store.GetBook(ctx, pd.bookID, 0)
	if err != nil || b == nil {
		return
	}
	if b.IsPhysical != nil && *b.IsPhysical {
		return
	}
	if err := s.Store.DeleteBooks(ctx, []int64{pd.bookID}); err != nil {
		slog.Warn("watch delete book", "bookId", pd.bookID, "err", err)
		return
	}
	s.broadcastBooksRemove([]int64{pd.bookID})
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
	if strings.HasSuffix(strings.ToLower(path), ".fb2.zip") {
		ext = ".fb2.zip"
	}
	if !storage.IsBookExtension(ext) && ext != ".fb2.zip" {
		return
	}
	abs, _ := filepath.Abs(path)
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() || fi.Size() == 0 {
		return
	}
	info, _ := metadata.ParseFile(abs)
	if _, err := s.Store.UpsertBookdrop(ctx, abs, filepath.Base(abs), strings.TrimPrefix(ext, "."), fi.Size(), scan.ExtractBookdropMetadata(info)); err != nil {
		slog.Warn("bookdrop watch upsert", "path", abs, "err", err)
		return
	}
	s.broadcastBookdrop()
}

var _ = model.Book{}
