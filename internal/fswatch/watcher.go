// Package fswatch provides a solid fsnotify-based watcher for library roots
// and the BookDrop folder. It is intentionally simpler than Grimmory's Java
// WatchService stack (no PendingDeletionPool rename recovery, no multi-check
// file-stability waits, no BOOK_PER_FOLDER audiobook coalescing).
package fswatch

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/x6ufeng/grimmory-go/internal/storage"
)

type Kind int

const (
	KindCreate Kind = iota
	KindWrite
	KindRemove
)

type LibraryEvent struct {
	LibraryID int64
	Path      string
	Kind      Kind
	IsDir     bool
}

type BookdropEvent struct {
	Path  string
	Kind  Kind
	IsDir bool
}

type Options struct {
	Debounce   time.Duration
	OnLibrary  func(LibraryEvent)
	OnBookdrop func(BookdropEvent)
}

// Watcher watches registered library roots and an optional bookdrop directory.
type Watcher struct {
	opts Options

	mu             sync.Mutex
	fs             *fsnotify.Watcher
	dirLibrary     map[string]int64 // abs watched dir -> library id
	libraryRoots   map[int64][]string
	bookdropRoot   string
	bookdropPaused bool
	pending        map[string]*time.Timer
	stopped        bool
	wg             sync.WaitGroup
}

func New(opts Options) (*Watcher, error) {
	if opts.Debounce <= 0 {
		opts.Debounce = 500 * time.Millisecond
	}
	fs, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &Watcher{
		opts:         opts,
		fs:           fs,
		dirLibrary:   map[string]int64{},
		libraryRoots: map[int64][]string{},
		pending:      map[string]*time.Timer{},
	}
	w.wg.Add(1)
	go w.loop()
	return w, nil
}

func (w *Watcher) Close() error {
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return nil
	}
	w.stopped = true
	for _, t := range w.pending {
		t.Stop()
	}
	w.pending = map[string]*time.Timer{}
	fs := w.fs
	w.mu.Unlock()
	err := fs.Close()
	w.wg.Wait()
	return err
}

func (w *Watcher) SetBookdrop(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	w.mu.Lock()
	old := w.bookdropRoot
	w.bookdropRoot = abs
	w.mu.Unlock()
	if old != "" && old != abs {
		_ = w.unwatchTree(old)
	}
	if abs == "" {
		return nil
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return err
	}
	return w.watchTree(abs, 0) // libraryID 0 = bookdrop
}

func (w *Watcher) PauseBookdrop() {
	w.mu.Lock()
	w.bookdropPaused = true
	w.mu.Unlock()
}

func (w *Watcher) ResumeBookdrop() {
	w.mu.Lock()
	w.bookdropPaused = false
	root := w.bookdropRoot
	w.mu.Unlock()
	if root != "" {
		_ = w.watchTree(root, 0)
	}
}

func (w *Watcher) RegisterLibrary(libraryID int64, roots []string) error {
	w.UnregisterLibrary(libraryID)
	absRoots := make([]string, 0, len(roots))
	for _, r := range roots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		abs, err := filepath.Abs(r)
		if err != nil {
			abs = r
		}
		absRoots = append(absRoots, abs)
		if err := os.MkdirAll(abs, 0o755); err != nil {
			return err
		}
		if err := w.watchTree(abs, libraryID); err != nil {
			return err
		}
	}
	w.mu.Lock()
	w.libraryRoots[libraryID] = absRoots
	w.mu.Unlock()
	return nil
}

func (w *Watcher) UnregisterLibrary(libraryID int64) {
	w.mu.Lock()
	roots := append([]string{}, w.libraryRoots[libraryID]...)
	delete(w.libraryRoots, libraryID)
	var toRemove []string
	for dir, id := range w.dirLibrary {
		if id == libraryID {
			toRemove = append(toRemove, dir)
		}
	}
	for _, dir := range toRemove {
		delete(w.dirLibrary, dir)
		_ = w.fs.Remove(dir)
	}
	w.mu.Unlock()
	_ = roots
}

func (w *Watcher) watchTree(root string, libraryID int64) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		abs, aerr := filepath.Abs(path)
		if aerr != nil {
			abs = path
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.stopped {
			return filepath.SkipAll
		}
		if _, ok := w.dirLibrary[abs]; ok {
			w.dirLibrary[abs] = libraryID
			return nil
		}
		if err := w.fs.Add(abs); err != nil {
			slog.Warn("fswatch add", "path", abs, "err", err)
			return nil
		}
		w.dirLibrary[abs] = libraryID
		return nil
	})
}

func (w *Watcher) unwatchTree(root string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = root
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var toRemove []string
	for dir := range w.dirLibrary {
		if dir == absRoot || strings.HasPrefix(dir, absRoot+string(os.PathSeparator)) {
			toRemove = append(toRemove, dir)
		}
	}
	for _, dir := range toRemove {
		delete(w.dirLibrary, dir)
		_ = w.fs.Remove(dir)
	}
	return nil
}

func (w *Watcher) loop() {
	defer w.wg.Done()
	for {
		select {
		case ev, ok := <-w.fs.Events:
			if !ok {
				return
			}
			w.handleRaw(ev)
		case err, ok := <-w.fs.Errors:
			if !ok {
				return
			}
			if err != nil {
				slog.Warn("fswatch error", "err", err)
			}
		}
	}
}

func (w *Watcher) handleRaw(ev fsnotify.Event) {
	path := ev.Name
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	parent := filepath.Dir(abs)

	w.mu.Lock()
	libID, watched := w.dirLibrary[parent]
	if !watched {
		// Event for a watched directory itself (e.g. chmod on root).
		libID, watched = w.dirLibrary[abs]
	}
	bookdropRoot := w.bookdropRoot
	paused := w.bookdropPaused
	stopped := w.stopped
	w.mu.Unlock()
	if stopped || !watched {
		return
	}

	isBookdrop := bookdropRoot != "" && (abs == bookdropRoot || strings.HasPrefix(abs, bookdropRoot+string(os.PathSeparator)))
	if isBookdrop && paused {
		return
	}

	info, statErr := os.Stat(abs)
	isDir := false
	if statErr == nil {
		isDir = info.IsDir()
	} else if ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename) {
		// Best-effort: treat extensionless leaf as possible dir only if no ext.
		isDir = filepath.Ext(abs) == ""
	}

	if isDir && (ev.Has(fsnotify.Create) || ev.Has(fsnotify.Write)) {
		if isBookdrop {
			_ = w.watchTree(abs, 0)
		} else if libID != 0 {
			_ = w.watchTree(abs, libID)
		}
		// Directory creates are handled by watching children; also debounce a
		// folder walk signal so new nested files are imported.
		w.schedule(abs, libID, isBookdrop, KindCreate, true)
		return
	}

	if !isDir {
		ext := strings.ToLower(filepath.Ext(abs))
		if !storage.IsBookExtension(ext) {
			return
		}
	}

	kind := KindWrite
	switch {
	case ev.Has(fsnotify.Create):
		kind = KindCreate
	case ev.Has(fsnotify.Remove), ev.Has(fsnotify.Rename):
		kind = KindRemove
	case ev.Has(fsnotify.Write):
		kind = KindWrite
	default:
		return
	}
	w.schedule(abs, libID, isBookdrop, kind, isDir)
}

func (w *Watcher) schedule(path string, libID int64, isBookdrop bool, kind Kind, isDir bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return
	}
	key := path
	if t, ok := w.pending[key]; ok {
		t.Stop()
	}
	// CREATE after pending REMOVE cancels delete (rename within tree).
	if kind == KindCreate || kind == KindWrite {
		if t, ok := w.pending[key]; ok {
			t.Stop()
		}
	}
	delay := w.opts.Debounce
	if isDir && kind == KindCreate {
		delay = 2 * time.Second
	}
	w.pending[key] = time.AfterFunc(delay, func() {
		w.mu.Lock()
		delete(w.pending, key)
		onLib := w.opts.OnLibrary
		onDrop := w.opts.OnBookdrop
		paused := w.bookdropPaused
		w.mu.Unlock()
		if isBookdrop {
			if paused || onDrop == nil {
				return
			}
			onDrop(BookdropEvent{Path: path, Kind: kind, IsDir: isDir})
			return
		}
		if onLib == nil || libID == 0 {
			return
		}
		onLib(LibraryEvent{LibraryID: libID, Path: path, Kind: kind, IsDir: isDir})
	})
}
