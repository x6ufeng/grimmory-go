// Package audiobook returns a chapter index for M4B/M4A/MP4 files.
// When chapter atoms cannot be parsed, a single chapter covering the
// whole file is returned. Streaming uses HTTP Range on the original file.
package audiobook

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Chapter is a named range inside an audiobook file.
type Chapter struct {
	Index      int    `json:"index"`
	Title      string `json:"title"`
	StartMS    int64  `json:"startMs"`
	DurationMS int64  `json:"durationMs,omitempty"`
}

// FileChapters reports chapters for path. Non-MP4 audio gets one chapter.
func FileChapters(path string) ([]Chapter, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".m4b", ".m4a", ".mp4", ".aac":
		chs, err := parseMP4Chapters(path)
		if err == nil && len(chs) > 0 {
			return chs, nil
		}
	}
	return []Chapter{{Index: 1, Title: filepath.Base(path)}}, nil
}

// parseMP4Chapters walks the moov tree looking for a Nero 'chpl' box.
func parseMP4Chapters(path string) ([]Chapter, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return walkBoxes(f, 0, st.Size())
}

func walkBoxes(r io.ReadSeeker, start, end int64) ([]Chapter, error) {
	var out []Chapter
	pos := start
	hdr := make([]byte, 8)
	for pos+8 <= end {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return out, err
		}
		if _, err := io.ReadFull(r, hdr); err != nil {
			return out, err
		}
		size := int64(binary.BigEndian.Uint32(hdr[0:4]))
		typ := string(hdr[4:8])
		header := int64(8)
		if size == 1 {
			ext := make([]byte, 8)
			if _, err := io.ReadFull(r, ext); err != nil {
				return out, err
			}
			size = int64(binary.BigEndian.Uint64(ext))
			header = 16
		}
		if size < header {
			break
		}
		next := pos + size
		if next > end || next <= pos {
			break
		}
		switch typ {
		case "moov", "udta", "trak", "mdia", "minf", "stbl":
			inner, err := walkBoxes(r, pos+header, next)
			if err != nil {
				return out, err
			}
			out = append(out, inner...)
		case "chpl":
			chs, err := readChpl(r, pos+header, next)
			if err != nil {
				return out, err
			}
			out = append(out, chs...)
		}
		pos = next
	}
	return out, nil
}

func readChpl(r io.ReadSeeker, start, end int64) ([]Chapter, error) {
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	// version/flags (4) + reserved (4, version 1) or just count
	head := make([]byte, 5)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, err
	}
	// Some writers use version=1 with 4 reserved bytes then 4-byte count? Nero:
	// version(1)+flags(3)+count(1) then entries of timestamp(8) + title_len(1) + title
	count := int(head[4])
	if count == 0 {
		return nil, nil
	}
	var out []Chapter
	buf := make([]byte, 9)
	for i := 0; i < count; i++ {
		if _, err := io.ReadFull(r, buf); err != nil {
			return out, err
		}
		// 100-nanosecond units
		ts := int64(binary.BigEndian.Uint64(buf[0:8]))
		n := int(buf[8])
		title := make([]byte, n)
		if n > 0 {
			if _, err := io.ReadFull(r, title); err != nil {
				return out, err
			}
		}
		out = append(out, Chapter{
			Index:   i + 1,
			Title:   string(title),
			StartMS: ts / 10000,
		})
	}
	for i := 0; i+1 < len(out); i++ {
		out[i].DurationMS = out[i+1].StartMS - out[i].StartMS
	}
	return out, nil
}
