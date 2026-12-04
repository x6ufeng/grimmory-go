// Package cbxwrite embeds ComicInfo.xml into CBZ archives without corrupting
// other zip entries. CBR/CB7 are skipped (convert first, matching original).
package cbxwrite

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Metadata is the subset persisted into ComicInfo.xml.
type Metadata struct {
	Title         string
	SeriesName    string
	SeriesNumber  *float64
	SeriesTotal   *int
	Description   string
	Publisher     string
	PublishedDate string // YYYY-MM-DD preferred
	Language      string
	Authors       []string
	Categories    []string
	Tags          []string
	PageCount     *int
	ExternalURL   string
	ISBN13        string
	ISBN10        string
}

// ShouldWrite reports whether a CBX of the given size should receive metadata.
func ShouldWrite(enabled bool, maxMB int, fileSizeBytes int64) bool {
	if !enabled {
		return false
	}
	if maxMB <= 0 {
		maxMB = 250
	}
	return fileSizeBytes/(1024*1024) <= int64(maxMB)
}

// UpdateFile rewrites ComicInfo.xml inside a CBZ. Non-CBZ paths return an error
// describing the skip so callers can log and continue.
func UpdateFile(path string, md Metadata) error {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".cbz":
		// ok
	case ".cbr", ".cb7", ".cbt":
		return fmt.Errorf("cbx write-back supports CBZ only (got %s); convert first", ext)
	default:
		return fmt.Errorf("not a CBX file: %s", ext)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("cbx path is a directory: %s", path)
	}

	backup := path + ".bak"
	if err := copyFile(path, backup); err != nil {
		return fmt.Errorf("backup cbz: %w", err)
	}
	tmp := path + ".tmp"
	err = rewriteCBZ(path, tmp, md)
	if err != nil {
		_ = os.Remove(tmp)
		_ = copyFile(backup, path)
		_ = os.Remove(backup)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = copyFile(backup, path)
		_ = os.Remove(backup)
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(backup)
	return nil
}

func rewriteCBZ(srcPath, dstPath string, md Metadata) error {
	zr, err := zip.OpenReader(srcPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	xmlBytes, err := buildComicInfo(md)
	if err != nil {
		return err
	}

	out, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	defer zw.Close()

	wroteComicInfo := false
	for _, f := range zr.File {
		name := f.Name
		base := filepath.Base(name)
		if strings.EqualFold(base, "ComicInfo.xml") {
			if wroteComicInfo {
				continue
			}
			w, err := zw.Create("ComicInfo.xml")
			if err != nil {
				return err
			}
			if _, err := w.Write(xmlBytes); err != nil {
				return err
			}
			wroteComicInfo = true
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		hdr := &zip.FileHeader{Name: f.Name, Method: f.Method}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	if !wroteComicInfo {
		w, err := zw.Create("ComicInfo.xml")
		if err != nil {
			return err
		}
		if _, err := w.Write(xmlBytes); err != nil {
			return err
		}
	}
	return zw.Close()
}

type comicInfoXML struct {
	XMLName     xml.Name `xml:"ComicInfo"`
	Title       string   `xml:"Title,omitempty"`
	Series      string   `xml:"Series,omitempty"`
	Number      string   `xml:"Number,omitempty"`
	Count       *int     `xml:"Count,omitempty"`
	Summary     string   `xml:"Summary,omitempty"`
	Year        *int     `xml:"Year,omitempty"`
	Month       *int     `xml:"Month,omitempty"`
	Day         *int     `xml:"Day,omitempty"`
	Writer      string   `xml:"Writer,omitempty"`
	Publisher   string   `xml:"Publisher,omitempty"`
	Genre       string   `xml:"Genre,omitempty"`
	Tags        string   `xml:"Tags,omitempty"`
	Web         string   `xml:"Web,omitempty"`
	PageCount   *int     `xml:"PageCount,omitempty"`
	LanguageISO string   `xml:"LanguageISO,omitempty"`
	GTIN        string   `xml:"GTIN,omitempty"`
}

func buildComicInfo(md Metadata) ([]byte, error) {
	ci := comicInfoXML{
		Title:       md.Title,
		Series:      md.SeriesName,
		Summary:     md.Description,
		Publisher:   md.Publisher,
		LanguageISO: md.Language,
		Web:         md.ExternalURL,
		PageCount:   md.PageCount,
		Count:       md.SeriesTotal,
	}
	if md.SeriesNumber != nil {
		ci.Number = trimFloat(*md.SeriesNumber)
	}
	if len(md.Authors) > 0 {
		ci.Writer = strings.Join(md.Authors, ", ")
	}
	if len(md.Categories) > 0 {
		ci.Genre = strings.Join(md.Categories, ", ")
	}
	if len(md.Tags) > 0 {
		ci.Tags = strings.Join(md.Tags, ", ")
	}
	if y, m, d, ok := parseYMD(md.PublishedDate); ok {
		ci.Year, ci.Month, ci.Day = &y, &m, &d
	}
	if md.ISBN13 != "" {
		ci.GTIN = md.ISBN13
	} else if md.ISBN10 != "" {
		ci.GTIN = md.ISBN10
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(ci); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func parseYMD(s string) (y, m, d int, ok bool) {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return 0, 0, 0, false
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil {
		return 0, 0, 0, false
	}
	m, d = 1, 1
	if len(s) >= 7 {
		if mm, err := strconv.Atoi(s[5:7]); err == nil {
			m = mm
		}
	}
	if len(s) >= 10 {
		if dd, err := strconv.Atoi(s[8:10]); err == nil {
			d = dd
		}
	}
	return y, m, d, true
}

func trimFloat(v float64) string {
	if v == float64(int64(v)) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// ReadComicInfo returns ComicInfo.xml bytes from a CBZ (for tests).
func ReadComicInfo(path string) ([]byte, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.EqualFold(filepath.Base(f.Name), "ComicInfo.xml") {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, fmt.Errorf("ComicInfo.xml not found")
}
