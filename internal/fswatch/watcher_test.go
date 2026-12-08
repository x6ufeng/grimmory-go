package fswatch

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLibraryCreateAndRemoveDebounced(t *testing.T) {
	root := t.TempDir()
	libRoot := filepath.Join(root, "lib")
	if err := os.MkdirAll(libRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var events []LibraryEvent
	w, err := New(Options{
		Debounce: 80 * time.Millisecond,
		OnLibrary: func(ev LibraryEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	if err := w.RegisterLibrary(7, []string{libRoot}); err != nil {
		t.Fatal(err)
	}

	epub := filepath.Join(libRoot, "a.epub")
	if err := os.WriteFile(epub, []byte("epub"), 0o644); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	if len(events) == 0 {
		mu.Unlock()
		t.Fatal("expected create event")
	}
	got := events[0]
	mu.Unlock()
	if got.LibraryID != 7 || got.Kind != KindCreate && got.Kind != KindWrite {
		t.Fatalf("unexpected event %+v", got)
	}
	if filepath.Clean(got.Path) != filepath.Clean(epub) {
		t.Fatalf("path %q want %q", got.Path, epub)
	}

	mu.Lock()
	events = nil
	mu.Unlock()
	if err := os.Remove(epub); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) == 0 || events[0].Kind != KindRemove {
		t.Fatalf("expected remove, got %+v", events)
	}
}

func TestBookdropPauseSkipsEvents(t *testing.T) {
	root := t.TempDir()
	drop := filepath.Join(root, "drop")
	if err := os.MkdirAll(drop, 0o755); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var n int
	w, err := New(Options{
		Debounce: 50 * time.Millisecond,
		OnBookdrop: func(ev BookdropEvent) {
			mu.Lock()
			n++
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.SetBookdrop(drop); err != nil {
		t.Fatal(err)
	}
	w.PauseBookdrop()
	if err := os.WriteFile(filepath.Join(drop, "b.epub"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	got := n
	mu.Unlock()
	if got != 0 {
		t.Fatalf("paused watcher fired %d events", got)
	}
	w.ResumeBookdrop()
	if err := os.WriteFile(filepath.Join(drop, "c.epub"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got = n
		mu.Unlock()
		if got > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("expected bookdrop event after resume")
}

func TestIgnoresNonBookFiles(t *testing.T) {
	root := t.TempDir()
	libRoot := filepath.Join(root, "lib")
	_ = os.MkdirAll(libRoot, 0o755)
	var mu sync.Mutex
	var n int
	w, err := New(Options{
		Debounce: 40 * time.Millisecond,
		OnLibrary: func(ev LibraryEvent) {
			mu.Lock()
			n++
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	_ = w.RegisterLibrary(1, []string{libRoot})
	_ = os.WriteFile(filepath.Join(libRoot, "notes.txt"), []byte("nope"), 0o644)
	_ = os.WriteFile(filepath.Join(libRoot, "x.metadata.json"), []byte("{}"), 0o644)
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if n != 0 {
		t.Fatalf("non-book files should be ignored, got %d", n)
	}
}

func TestSuppressPathAndDirDeletion(t *testing.T) {
	root := t.TempDir()
	libRoot := filepath.Join(root, "lib")
	subDir := filepath.Join(libRoot, "Author")
	_ = os.MkdirAll(subDir, 0o755)

	var mu sync.Mutex
	var events []LibraryEvent
	w, err := New(Options{
		Debounce:          50 * time.Millisecond,
		StabilityInterval: 20 * time.Millisecond,
		StabilityChecks:   1,
		OnLibrary: func(ev LibraryEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.RegisterLibrary(9, []string{libRoot}); err != nil {
		t.Fatal(err)
	}

	suppressed := filepath.Join(libRoot, "suppressed.epub")
	w.SuppressPath(suppressed, time.Second)
	_ = os.WriteFile(suppressed, []byte("epub"), 0o644)
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	if len(events) != 0 {
		mu.Unlock()
		t.Fatalf("expected suppressed path to emit 0 events, got %+v", events)
	}
	mu.Unlock()

	if err := os.RemoveAll(subDir); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) == 0 || events[0].Kind != KindRemove || !events[0].IsDir {
		t.Fatalf("expected dir remove event, got %+v", events)
	}
}
