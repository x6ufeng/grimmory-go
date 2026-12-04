package fingerprint

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestSamplePositions(t *testing.T) {
	if samplePos(-1) != 0 {
		t.Fatalf("i=-1: %d", samplePos(-1))
	}
	if samplePos(0) != 1024 {
		t.Fatalf("i=0: %d", samplePos(0))
	}
	if samplePos(1) != 4096 {
		t.Fatalf("i=1: %d", samplePos(1))
	}
}

func TestHashKnownFile(t *testing.T) {
	// 8 KiB of incrementing bytes: samples at 0 and 1024, then stop (4096 is still in range, 16384 is not).
	data := make([]byte, 8192)
	for i := range data {
		data[i] = byte(i)
	}
	got, err := Hash(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	h := md5.New()
	h.Write(data[0:1024])
	h.Write(data[1024:2048])
	h.Write(data[4096:5120])
	want := hex.EncodeToString(h.Sum(nil))
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.bin")
	if err := os.WriteFile(p, []byte("hello-koreader"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := File(p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := File(p)
	if err != nil {
		t.Fatal(err)
	}
	if a != b || len(a) != 32 {
		t.Fatalf("unstable or wrong length: %q", a)
	}
}
