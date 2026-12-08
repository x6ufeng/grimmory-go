package metadata

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"unicode/utf8"
)

func parseMOBI(filePath string) (Info, error) {
	info := Info{Title: titleFromPath(filePath), Provider: "file"}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return info, err
	}
	if len(data) < 78 {
		return info, nil
	}
	palmName := trimNulls(data[:32])
	numRecords := int(binary.BigEndian.Uint16(data[76:78]))
	if numRecords == 0 || len(data) < 78+numRecords*8 {
		if palmName != "" {
			info.Title = palmName
		}
		return info, nil
	}

	offsets := make([]int, numRecords)
	for i := 0; i < numRecords; i++ {
		off := int(binary.BigEndian.Uint32(data[78+i*8 : 82+i*8]))
		if off < 0 || off > len(data) {
			return info, nil
		}
		offsets[i] = off
	}
	recordBytes := func(idx int) []byte {
		if idx < 0 || idx >= numRecords {
			return nil
		}
		start := offsets[idx]
		end := len(data)
		if idx+1 < numRecords && offsets[idx+1] >= start {
			end = offsets[idx+1]
		}
		if start >= len(data) || end > len(data) || start > end {
			return nil
		}
		return data[start:end]
	}

	rec0 := recordBytes(0)
	if len(rec0) < 32 || string(rec0[16:20]) != "MOBI" {
		if palmName != "" {
			info.Title = palmName
		}
		return info, nil
	}

	mobiHeaderLen := int(binary.BigEndian.Uint32(rec0[20:24]))
	textEncoding := uint32(1252)
	if len(rec0) >= 32 {
		textEncoding = binary.BigEndian.Uint32(rec0[28:32])
	}
	if len(rec0) >= 92 {
		fullNameOff := int(binary.BigEndian.Uint32(rec0[84:88]))
		fullNameLen := int(binary.BigEndian.Uint32(rec0[88:92]))
		if fullNameOff > 0 && fullNameLen > 0 && fullNameOff+fullNameLen <= len(rec0) {
			if t := decodeMOBIString(rec0[fullNameOff:fullNameOff+fullNameLen], textEncoding); t != "" {
				info.Title = t
			}
		}
	}
	if info.Title == titleFromPath(filePath) && palmName != "" {
		info.Title = palmName
	}

	firstImageIdx := -1
	if len(rec0) >= 112 {
		v := binary.BigEndian.Uint32(rec0[108:112])
		if v != 0xFFFFFFFF {
			firstImageIdx = int(v)
		}
	}

	exthFlags := uint32(0)
	if len(rec0) >= 132 {
		exthFlags = binary.BigEndian.Uint32(rec0[128:132])
	}

	coverOffset := -1
	thumbOffset := -1

	exthStart := 16 + mobiHeaderLen
	if (exthFlags&0x40) != 0 && exthStart+12 <= len(rec0) && string(rec0[exthStart:exthStart+4]) == "EXTH" {
		exthCount := int(binary.BigEndian.Uint32(rec0[exthStart+8 : exthStart+12]))
		pos := exthStart + 12
		seenSubj := map[string]bool{}
		for i := 0; i < exthCount && pos+8 <= len(rec0); i++ {
			recType := binary.BigEndian.Uint32(rec0[pos : pos+4])
			recLen := int(binary.BigEndian.Uint32(rec0[pos+4 : pos+8]))
			if recLen < 8 || pos+recLen > len(rec0) {
				break
			}
			val := rec0[pos+8 : pos+recLen]
			pos += recLen
			switch recType {
			case 100:
				if s := decodeMOBIString(val, textEncoding); s != "" {
					info.Authors = append(info.Authors, s)
				}
			case 101:
				if s := decodeMOBIString(val, textEncoding); s != "" {
					info.Publisher = s
				}
			case 103:
				if s := decodeMOBIString(val, textEncoding); s != "" {
					info.Description = s
				}
			case 104:
				if s := decodeMOBIString(val, textEncoding); s != "" {
					assignISBN(&info, s)
				}
			case 105:
				if s := decodeMOBIString(val, textEncoding); s != "" && !seenSubj[strings.ToLower(s)] {
					seenSubj[strings.ToLower(s)] = true
					info.Subjects = append(info.Subjects, s)
				}
			case 106:
				if s := decodeMOBIString(val, textEncoding); s != "" {
					info.PublishedDate = trimDate(s)
				}
			case 113, 504:
				if s := decodeMOBIString(val, textEncoding); s != "" && info.Asin == "" {
					info.Asin = s
				}
			case 201:
				if len(val) == 4 {
					v := binary.BigEndian.Uint32(val)
					if v != 0xFFFFFFFF {
						coverOffset = int(v)
					}
				}
			case 202:
				if len(val) == 4 {
					v := binary.BigEndian.Uint32(val)
					if v != 0xFFFFFFFF {
						thumbOffset = int(v)
					}
				}
			case 503:
				if s := decodeMOBIString(val, textEncoding); s != "" {
					info.Title = s
				}
			case 524:
				if s := decodeMOBIString(val, textEncoding); s != "" {
					info.Language = s
				}
			}
		}
	}

	if firstImageIdx >= 0 {
		for _, off := range []int{coverOffset, thumbOffset} {
			if off < 0 {
				continue
			}
			if img := recordBytes(firstImageIdx + off); looksImageBytes(img) {
				info.Cover = append([]byte(nil), img...)
				break
			}
		}
	}
	return info, nil
}

func trimNulls(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

func decodeMOBIString(b []byte, encoding uint32) string {
	b = bytes.TrimRight(b, "\x00")
	if len(b) == 0 {
		return ""
	}
	if encoding == 65001 || utf8.Valid(b) {
		return strings.TrimSpace(string(b))
	}
	// Windows-1252 / Latin-1 fallback.
	var sb strings.Builder
	sb.Grow(len(b))
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return strings.TrimSpace(sb.String())
}

func looksImageBytes(b []byte) bool {
	if len(b) < 12 {
		return false
	}
	if b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		return true // JPEG
	}
	if bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return true // PNG
	}
	if bytes.HasPrefix(b, []byte("GIF8")) {
		return true // GIF
	}
	if bytes.HasPrefix(b, []byte("RIFF")) && bytes.HasPrefix(b[8:12], []byte("WEBP")) {
		return true // WebP
	}
	return false
}
