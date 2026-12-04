// Package fingerprint implements KOReader-compatible FileFingerprint hashes.
//
// Upstream samples 1024-byte blocks at positions 1024<<(2*i) for i=-1..10.
// In Java, the i=-1 shift overflows and lands at offset 0; this package
// matches that behaviour so hashes agree with KOReader and Grimmory Java.
package fingerprint

import (
	"crypto/md5"
	"encoding/hex"
	"io"
	"os"
)

const blockSize = 1024

// File returns the partial MD5 hex digest of path.
func File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	return Hash(f, st.Size())
}

// Hash reads samples from r (size bytes) and returns a lowercase hex MD5.
func Hash(r io.ReadSeeker, size int64) (string, error) {
	h := md5.New()
	buf := make([]byte, blockSize)
	for i := -1; i <= 10; i++ {
		pos := samplePos(i)
		if pos >= size {
			break
		}
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return "", err
		}
		n, err := io.ReadFull(r, buf)
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			return "", err
		}
		if n > 0 {
			_, _ = h.Write(buf[:n])
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func samplePos(i int) int64 {
	if i < 0 {
		// Java 1024L << -2 uses a shift count of 62 and overflows to 0.
		return 0
	}
	return int64(blockSize) << (2 * uint(i))
}
