package audiowrite

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/bogem/id3v2/v2"
	"github.com/gcottom/audiometa"
)

func TestUpdateMP3(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.mp3")
	// Minimal MP3 frame-ish bytes with empty ID3 via library create.
	tag := id3v2.NewEmptyTag()
	tag.SetTitle("Old")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tag.WriteTo(f); err != nil {
		t.Fatal(err)
	}
	// Append a tiny MPEG frame stub so file isn't empty after tag.
	_, _ = f.Write([]byte{0xFF, 0xFB, 0x90, 0x00, 0x00, 0x00, 0x00})
	f.Close()

	err = UpdatePath(path, Metadata{
		Title: "Dune", Authors: []string{"Frank Herbert"}, Narrator: "Scott Brick",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := id3v2.Open(path, id3v2.Options{Parse: true})
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	if got.Title() != "Dune" {
		t.Fatalf("title=%q", got.Title())
	}
	if got.Artist() != "Frank Herbert" {
		t.Fatalf("artist=%q", got.Artist())
	}
}

func TestFolderCover(t *testing.T) {
	dir := t.TempDir()
	err := UpdatePath(dir, Metadata{CoverJPEG: []byte{0xff, 0xd8, 0xff, 0xd9}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cover.jpg")); err != nil {
		t.Fatal(err)
	}
}

func TestShouldWrite(t *testing.T) {
	if ShouldWrite(false, 10, 1) {
		t.Fatal("disabled")
	}
}

func TestUpdateFLACAndM4B(t *testing.T) {
	dir := t.TempDir()
	flac := filepath.Join(dir, "book.flac")
	m4b := filepath.Join(dir, "book.m4b")
	if err := runFFmpeg("-f", "lavfi", "-i", "sine=frequency=440:duration=0.2", "-c:a", "flac", flac); err != nil {
		t.Skipf("ffmpeg flac: %v", err)
	}
	if err := runFFmpeg("-f", "lavfi", "-i", "sine=frequency=440:duration=0.2", "-c:a", "aac", "-f", "mp4", m4b); err != nil {
		t.Skipf("ffmpeg m4b: %v", err)
	}
	md := Metadata{Title: "Dune", Authors: []string{"Frank Herbert"}, Narrator: "Scott Brick", Description: "Desert"}
	if err := UpdatePath(flac, md); err != nil {
		t.Fatalf("flac: %v", err)
	}
	if err := UpdatePath(m4b, md); err != nil {
		t.Fatalf("m4b: %v", err)
	}
	ft, err := audiometa.OpenTag(flac)
	if err != nil {
		t.Fatal(err)
	}
	if ft.Title() != "Dune" {
		t.Fatalf("flac title=%q", ft.Title())
	}
	if ft.Artist() != "Frank Herbert" {
		t.Fatalf("flac artist=%q", ft.Artist())
	}
	mt, err := audiometa.OpenTag(m4b)
	if err != nil {
		t.Fatal(err)
	}
	if mt.Title() != "Dune" {
		t.Fatalf("m4b title=%q", mt.Title())
	}
	if mt.Artist() != "Frank Herbert" {
		t.Fatalf("m4b artist=%q", mt.Artist())
	}
}

func runFFmpeg(args ...string) error {
	cmd := exec.Command("ffmpeg", append([]string{"-y", "-loglevel", "error"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}
