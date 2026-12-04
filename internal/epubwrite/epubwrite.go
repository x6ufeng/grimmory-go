// Package epubwrite updates Dublin Core / OPF metadata inside an EPUB
// without corrupting other zip entries. Writes are gated by caller-supplied
// size limits; callers must also enforce LOCAL diskType and user settings.
package epubwrite

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Metadata is the subset of fields we persist into the OPF.
type Metadata struct {
	Title         string
	Subtitle      string
	Description   string
	Publisher     string
	PublishedDate string
	Language      string
	Authors       []string
	Categories    []string
	SeriesName    string
	SeriesNumber  *float64
	ISBN13        string
	ISBN10        string
	Asin          string
	GoogleID      string
	OpenLibraryID string
	GoodreadsID   string
	HardcoverID   string
	ExternalURL   string
	CoverJPEG     []byte // when non-empty, embed/replace cover image
}

var (
	reDCTitle       = regexp.MustCompile(`(?is)<(?:dc:)?title\b[^>]*>.*?</(?:dc:)?title>`)
	reDCDesc        = regexp.MustCompile(`(?is)<(?:dc:)?description\b[^>]*>.*?</(?:dc:)?description>`)
	reDCPublisher   = regexp.MustCompile(`(?is)<(?:dc:)?publisher\b[^>]*>.*?</(?:dc:)?publisher>`)
	reDCDate        = regexp.MustCompile(`(?is)<(?:dc:)?date\b[^>]*>.*?</(?:dc:)?date>`)
	reDCLanguage    = regexp.MustCompile(`(?is)<(?:dc:)?language\b[^>]*>.*?</(?:dc:)?language>`)
	reDCCreator     = regexp.MustCompile(`(?is)<(?:dc:)?creator\b[^>]*>.*?</(?:dc:)?creator>`)
	reDCSubject     = regexp.MustCompile(`(?is)<(?:dc:)?subject\b[^>]*>.*?</(?:dc:)?subject>`)
	reDCIdentifier  = regexp.MustCompile(`(?is)<(?:dc:)?identifier\b[^>]*>.*?</(?:dc:)?identifier>`)
	reCalibreSeries = regexp.MustCompile(`(?is)<meta\b[^>]*name\s*=\s*["']calibre:series["'][^/]*/>|<meta\b[^>]*name\s*=\s*["']calibre:series["'][^>]*>.*?</meta>`)
	reCalibreIndex  = regexp.MustCompile(`(?is)<meta\b[^>]*name\s*=\s*["']calibre:series_index["'][^/]*/>|<meta\b[^>]*name\s*=\s*["']calibre:series_index["'][^>]*>.*?</meta>`)
	reBelongsTo     = regexp.MustCompile(`(?is)<meta\b[^>]*property\s*=\s*["']belongs-to-collection["'][^>]*>.*?</meta>`)
	reGroupPosition = regexp.MustCompile(`(?is)<meta\b[^>]*property\s*=\s*["']group-position["'][^>]*>.*?</meta>`)
	reMetadataClose = regexp.MustCompile(`(?is)</metadata>`)
)

// ShouldWrite reports whether an EPUB of the given size should receive
// metadata when FormatSettings.enabled is true and maxMB is the limit.
func ShouldWrite(enabled bool, maxMB int, fileSizeBytes int64) bool {
	if !enabled {
		return false
	}
	if maxMB <= 0 {
		maxMB = 250
	}
	sizeMB := fileSizeBytes / (1024 * 1024)
	return sizeMB <= int64(maxMB)
}

// UpdateFile rewrites epubPath in place with the given metadata.
// It creates a .bak backup first and restores it if the write fails.
// Returns false,nil when nothing needed writing (caller may still skip).
func UpdateFile(epubPath string, md Metadata) error {
	fi, err := os.Stat(epubPath)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("epub path is a directory: %s", epubPath)
	}

	backup := epubPath + ".bak"
	if err := copyFile(epubPath, backup); err != nil {
		return fmt.Errorf("backup epub: %w", err)
	}

	tmp := epubPath + ".tmp"
	err = rewriteEPUB(epubPath, tmp, md)
	if err != nil {
		_ = os.Remove(tmp)
		_ = copyFile(backup, epubPath)
		_ = os.Remove(backup)
		return err
	}
	if err := os.Rename(tmp, epubPath); err != nil {
		_ = copyFile(backup, epubPath)
		_ = os.Remove(backup)
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(backup)
	return nil
}

func rewriteEPUB(srcPath, dstPath string, md Metadata) error {
	zr, err := zip.OpenReader(srcPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	opfPath, err := findOPF(&zr.Reader)
	if err != nil {
		return err
	}
	opfDir := ""
	if i := strings.LastIndex(opfPath, "/"); i >= 0 {
		opfDir = opfPath[: i+1]
	}

	coverRel := ""
	coverBytes := md.CoverJPEG
	if len(coverBytes) > 0 {
		coverRel = opfDir + "cover.jpg"
	}

	out, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	defer out.Close()

	zw := zip.NewWriter(out)
	defer zw.Close()

	replacedCoverPath := ""
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		if f.Name == opfPath {
			data, err = updateOPF(data, md)
			if err != nil {
				return err
			}
			if len(coverBytes) > 0 {
				data, replacedCoverPath, err = ensureCoverInOPF(data, opfPath, coverRel)
				if err != nil {
					return err
				}
			}
		}
		// Skip old cover bytes if we are replacing that path.
		if replacedCoverPath != "" && f.Name == replacedCoverPath {
			continue
		}
		if coverRel != "" && f.Name == coverRel {
			continue
		}
		hdr := &zip.FileHeader{
			Name:   f.Name,
			Method: f.Method,
		}
		// Keep mimetype stored (no compression) per EPUB spec.
		if strings.EqualFold(f.Name, "mimetype") {
			hdr.Method = zip.Store
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	if len(coverBytes) > 0 {
		target := coverRel
		if replacedCoverPath != "" {
			target = replacedCoverPath
		}
		w, err := zw.Create(target)
		if err != nil {
			return err
		}
		if _, err := w.Write(coverBytes); err != nil {
			return err
		}
	}
	return zw.Close()
}

// ensureCoverInOPF adds or updates cover meta + manifest item. Returns OPF bytes
// and the zip path of an existing cover item if one was reused.
func ensureCoverInOPF(opf []byte, opfPath, newCoverRel string) ([]byte, string, error) {
	s := string(opf)
	existingHref := ""
	reMetaCover := regexp.MustCompile(`(?is)<meta\b[^>]*name\s*=\s*["']cover["'][^>]*content\s*=\s*["']([^"']+)["'][^/]*/>|<meta\b[^>]*content\s*=\s*["']([^"']+)["'][^>]*name\s*=\s*["']cover["'][^/]*/>`)
	coverID := "cover-image"
	if m := reMetaCover.FindStringSubmatch(s); len(m) > 0 {
		if m[1] != "" {
			coverID = m[1]
		} else if m[2] != "" {
			coverID = m[2]
		}
	}
	reItem := regexp.MustCompile(`(?is)<item\b[^>]*id\s*=\s*["']` + regexp.QuoteMeta(coverID) + `["'][^>]*>`)
	if m := reItem.FindString(s); m != "" {
		reHref := regexp.MustCompile(`(?i)href\s*=\s*["']([^"']+)["']`)
		if hm := reHref.FindStringSubmatch(m); len(hm) == 2 {
			existingHref = hm[1]
		}
		// Update media-type to jpeg.
		m2 := regexp.MustCompile(`(?i)media-type\s*=\s*["'][^"']*["']`).ReplaceAllString(m, `media-type="image/jpeg"`)
		s = strings.Replace(s, m, m2, 1)
	} else {
		// Insert manifest item before </manifest>
		item := fmt.Sprintf(`<item id="%s" href="%s" media-type="image/jpeg" properties="cover-image"/>`, coverID, xmlEscapeAttr(pathBase(newCoverRel)))
		reMan := regexp.MustCompile(`(?is)</manifest>`)
		loc := reMan.FindStringIndex(s)
		if loc == nil {
			return nil, "", fmt.Errorf("OPF missing </manifest>")
		}
		s = s[:loc[0]] + item + s[loc[0]:]
		// Upsert meta name=cover
		s = reMetaCover.ReplaceAllString(s, "")
		meta := fmt.Sprintf(`<meta name="cover" content="%s"/>`, xmlEscapeAttr(coverID))
		loc = reMetadataClose.FindStringIndex(s)
		if loc == nil {
			return nil, "", fmt.Errorf("OPF missing </metadata>")
		}
		s = s[:loc[0]] + meta + s[loc[0]:]
	}
	replaced := ""
	if existingHref != "" {
		opfDir := ""
		if i := strings.LastIndex(opfPath, "/"); i >= 0 {
			opfDir = opfPath[: i+1]
		}
		replaced = opfDir + existingHref
	}
	return []byte(s), replaced, nil
}

func pathBase(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func findOPF(zr *zip.Reader) (string, error) {
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "META-INF/container.xml") {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return "", err
			}
			re := regexp.MustCompile(`(?i)full-path\s*=\s*"([^"]+)"`)
			if m := re.FindSubmatch(data); len(m) == 2 {
				return string(m[1]), nil
			}
			break
		}
	}
	for _, f := range zr.File {
		if strings.HasSuffix(strings.ToLower(f.Name), ".opf") {
			return f.Name, nil
		}
	}
	return "", fmt.Errorf("OPF not found in EPUB")
}

func updateOPF(opf []byte, md Metadata) ([]byte, error) {
	s := string(opf)
	if !reMetadataClose.MatchString(s) {
		return nil, fmt.Errorf("OPF missing </metadata>")
	}

	// Drop fields we are about to rewrite.
	s = reDCTitle.ReplaceAllString(s, "")
	s = reDCDesc.ReplaceAllString(s, "")
	s = reDCPublisher.ReplaceAllString(s, "")
	s = reDCDate.ReplaceAllString(s, "")
	s = reDCLanguage.ReplaceAllString(s, "")
	s = reDCCreator.ReplaceAllString(s, "")
	s = reDCSubject.ReplaceAllString(s, "")
	// Only strip ISBN / known scheme identifiers; keep uuid etc. by filtering below.
	s = stripKnownIdentifiers(s)
	s = reCalibreSeries.ReplaceAllString(s, "")
	s = reCalibreIndex.ReplaceAllString(s, "")
	s = reBelongsTo.ReplaceAllString(s, "")
	s = reGroupPosition.ReplaceAllString(s, "")

	var b strings.Builder
	if md.Title != "" {
		title := md.Title
		if md.Subtitle != "" {
			title = title + ": " + md.Subtitle
		}
		b.WriteString(dcElem("title", title))
	}
	for _, a := range md.Authors {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		b.WriteString(fmt.Sprintf(`<dc:creator opf:role="aut">%s</dc:creator>`, xmlEscape(a)))
	}
	if md.Description != "" {
		b.WriteString(dcElem("description", md.Description))
	}
	if md.Publisher != "" {
		b.WriteString(dcElem("publisher", md.Publisher))
	}
	if md.PublishedDate != "" {
		b.WriteString(dcElem("date", md.PublishedDate))
	}
	if md.Language != "" {
		b.WriteString(dcElem("language", md.Language))
	}
	for _, c := range md.Categories {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		b.WriteString(dcElem("subject", c))
	}
	if md.ISBN13 != "" {
		b.WriteString(identifier("isbn", md.ISBN13))
	}
	if md.ISBN10 != "" {
		b.WriteString(identifier("isbn", md.ISBN10))
	}
	if md.Asin != "" {
		b.WriteString(identifier("amazon", md.Asin))
	}
	if md.GoogleID != "" {
		b.WriteString(identifier("google", md.GoogleID))
	}
	if md.OpenLibraryID != "" {
		b.WriteString(identifier("openlibrary", md.OpenLibraryID))
	}
	if md.GoodreadsID != "" {
		b.WriteString(identifier("goodreads", md.GoodreadsID))
	}
	if md.HardcoverID != "" {
		b.WriteString(identifier("hardcover", md.HardcoverID))
	}
	if md.SeriesName != "" {
		b.WriteString(fmt.Sprintf(`<meta name="calibre:series" content="%s"/>`, xmlEscapeAttr(md.SeriesName)))
		b.WriteString(fmt.Sprintf(`<meta property="belongs-to-collection" id="series-collection">%s</meta>`, xmlEscape(md.SeriesName)))
		if md.SeriesNumber != nil {
			idx := trimFloat(*md.SeriesNumber)
			b.WriteString(fmt.Sprintf(`<meta name="calibre:series_index" content="%s"/>`, xmlEscapeAttr(idx)))
			b.WriteString(fmt.Sprintf(`<meta refines="#series-collection" property="group-position">%s</meta>`, xmlEscape(idx)))
		}
	}
	if md.ExternalURL != "" {
		b.WriteString(fmt.Sprintf(`<meta name="booklore:external_url" content="%s"/>`, xmlEscapeAttr(md.ExternalURL)))
	}

	insert := b.String()
	loc := reMetadataClose.FindStringIndex(s)
	if loc == nil {
		return nil, fmt.Errorf("OPF missing </metadata> after edits")
	}
	out := s[:loc[0]] + insert + s[loc[0]:]
	// Ensure dc and opf namespace prefixes exist on package/metadata if missing.
	out = ensureNamespaces(out)
	return []byte(out), nil
}

func stripKnownIdentifiers(s string) string {
	return reDCIdentifier.ReplaceAllStringFunc(s, func(m string) string {
		low := strings.ToLower(m)
		for _, key := range []string{"isbn", "amazon", "google", "openlibrary", "goodreads", "hardcover", "urn:isbn"} {
			if strings.Contains(low, key) {
				return ""
			}
		}
		// Also strip bare ISBN-looking content.
		reDigits := regexp.MustCompile(`[0-9Xx-]{10,17}`)
		if dig := reDigits.FindString(m); dig != "" {
			clean := strings.ReplaceAll(strings.ReplaceAll(dig, "-", ""), " ", "")
			if len(clean) == 10 || len(clean) == 13 {
				return ""
			}
		}
		return m
	})
}

func dcElem(name, val string) string {
	return fmt.Sprintf("<dc:%s>%s</dc:%s>", name, xmlEscape(val), name)
}

func identifier(scheme, val string) string {
	return fmt.Sprintf(`<dc:identifier opf:scheme="%s">%s</dc:identifier>`, xmlEscapeAttr(scheme), xmlEscape(val))
}

func ensureNamespaces(opf string) string {
	if !strings.Contains(opf, `xmlns:dc=`) {
		opf = strings.Replace(opf, "<package", `<package xmlns:dc="http://purl.org/dc/elements/1.1/"`, 1)
	}
	if !strings.Contains(opf, `xmlns:opf=`) {
		opf = strings.Replace(opf, "<package", `<package xmlns:opf="http://www.idpf.org/2007/opf"`, 1)
	}
	return opf
}

func xmlEscape(s string) string {
	r := strings.NewReplacer(
		`&`, `&amp;`,
		`<`, `&lt;`,
		`>`, `&gt;`,
		`"`, `&quot;`,
		`'`, `&apos;`,
	)
	return r.Replace(s)
}

func xmlEscapeAttr(s string) string { return xmlEscape(s) }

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

// ReadOPFPath is exported for tests.
func ReadOPFPath(epubPath string) (string, error) {
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	return findOPF(&zr.Reader)
}

// OPFBytes returns the OPF file contents from an EPUB (for tests).
func OPFBytes(epubPath string) ([]byte, error) {
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	opf, err := findOPF(&zr.Reader)
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if f.Name == opf {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, fmt.Errorf("opf missing")
}
