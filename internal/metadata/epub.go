package metadata

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// Info is a normalized metadata record extracted from a book file
// or returned by a remote provider.
type Info struct {
	Title         string
	Subtitle      string
	Authors       []string
	Publisher     string
	PublishedDate string
	Description   string
	Language      string
	ISBN13        string
	ISBN10        string
	SeriesName    string
	SeriesNumber  *float64
	PageCount     *int
	Subjects      []string
	GoogleID      string
	OpenLibraryID string
	Cover         []byte
	Provider      string
	ExternalURL   string
	ThumbnailURL  string
	GoodreadsID   string
	Rating        *float64
	ReviewCount   *int
}

// ParseFile extracts whatever metadata we can from a local book file.
func ParseFile(filePath string) (Info, error) {
	ext := strings.ToLower(path.Ext(filePath))
	switch ext {
	case ".epub":
		return parseEPUB(filePath)
	case ".cbz":
		return parseCBZ(filePath)
	default:
		return Info{Title: titleFromPath(filePath)}, nil
	}
}

func titleFromPath(p string) string {
	base := path.Base(p)
	return strings.TrimSuffix(base, path.Ext(base))
}

func parseEPUB(filePath string) (Info, error) {
	info := Info{Title: titleFromPath(filePath), Provider: "file"}
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return info, err
	}
	defer zr.Close()

	var container struct {
		Rootfiles []struct {
			FullPath string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "META-INF/container.xml") {
			if err := xmlDecodeZip(f, &container); err != nil {
				return info, err
			}
			break
		}
	}
	opfPath := ""
	if len(container.Rootfiles) > 0 {
		opfPath = container.Rootfiles[0].FullPath
	}
	if opfPath == "" {
		for _, f := range zr.File {
			if strings.HasSuffix(strings.ToLower(f.Name), ".opf") {
				opfPath = f.Name
				break
			}
		}
	}
	if opfPath == "" {
		return info, nil
	}

	type meta struct {
		Name    string `xml:"name,attr"`
		Content string `xml:"content,attr"`
	}
	type pkg struct {
		Metadata struct {
			Titles       []string `xml:"http://purl.org/dc/elements/1.1/ title"`
			Creators     []string `xml:"http://purl.org/dc/elements/1.1/ creator"`
			Publishers   []string `xml:"http://purl.org/dc/elements/1.1/ publisher"`
			Languages    []string `xml:"http://purl.org/dc/elements/1.1/ language"`
			Descriptions []string `xml:"http://purl.org/dc/elements/1.1/ description"`
			Dates        []string `xml:"http://purl.org/dc/elements/1.1/ date"`
			Subjects     []string `xml:"http://purl.org/dc/elements/1.1/ subject"`
			Identifiers  []struct {
				Scheme string `xml:"scheme,attr"`
				Value  string `xml:",chardata"`
			} `xml:"http://purl.org/dc/elements/1.1/ identifier"`
			Metas []meta `xml:"meta"`
		} `xml:"metadata"`
		Manifest struct {
			Items []struct {
				ID         string `xml:"id,attr"`
				Href       string `xml:"href,attr"`
				MediaType  string `xml:"media-type,attr"`
				Properties string `xml:"properties,attr"`
			} `xml:"item"`
		} `xml:"manifest"`
		Guide struct {
			References []struct {
				Type string `xml:"type,attr"`
				Href string `xml:"href,attr"`
			} `xml:"reference"`
		} `xml:"guide"`
	}
	var p pkg
	for _, f := range zr.File {
		if zipNameEqual(f.Name, opfPath) {
			if err := xmlDecodeZip(f, &p); err != nil {
				return info, err
			}
			break
		}
	}
	md := p.Metadata
	if len(md.Titles) > 0 {
		info.Title = strings.TrimSpace(md.Titles[0])
	}
	for _, c := range md.Creators {
		if n := strings.TrimSpace(c); n != "" {
			info.Authors = append(info.Authors, n)
		}
	}
	if len(md.Publishers) > 0 {
		info.Publisher = strings.TrimSpace(md.Publishers[0])
	}
	if len(md.Languages) > 0 {
		info.Language = strings.TrimSpace(md.Languages[0])
	}
	if len(md.Descriptions) > 0 {
		info.Description = strings.TrimSpace(md.Descriptions[0])
	}
	if len(md.Dates) > 0 {
		info.PublishedDate = trimDate(md.Dates[0])
	}
	for _, s := range md.Subjects {
		if n := strings.TrimSpace(s); n != "" {
			info.Subjects = append(info.Subjects, n)
		}
	}
	for _, id := range md.Identifiers {
		v := strings.TrimSpace(id.Value)
		v = strings.ReplaceAll(v, "-", "")
		scheme := strings.ToLower(id.Scheme)
		if strings.Contains(scheme, "isbn") || looksISBN(v) {
			assignISBN(&info, v)
		}
	}
	coverID := ""
	for _, m := range md.Metas {
		if strings.EqualFold(m.Name, "cover") {
			coverID = m.Content
		}
		if strings.EqualFold(m.Name, "calibre:series") {
			info.SeriesName = m.Content
		}
	}
	// Candidate cover hrefs in priority order: cover-image property,
	// legacy <meta name="cover"> id, guide reference, then heuristics.
	var coverHrefs []string
	for _, it := range p.Manifest.Items {
		if strings.Contains(it.Properties, "cover-image") {
			coverHrefs = append(coverHrefs, it.Href)
		}
	}
	if coverID != "" {
		for _, it := range p.Manifest.Items {
			if it.ID == coverID {
				coverHrefs = append(coverHrefs, it.Href)
			}
		}
	}
	for _, g := range p.Guide.References {
		if strings.EqualFold(g.Type, "cover") && g.Href != "" {
			coverHrefs = append(coverHrefs, g.Href)
		}
	}
	for _, it := range p.Manifest.Items {
		if !strings.HasPrefix(strings.ToLower(it.MediaType), "image/") {
			continue
		}
		base := strings.ToLower(path.Base(strings.ReplaceAll(it.Href, "\\", "/")))
		if strings.Contains(strings.ToLower(it.ID), "cover") || strings.Contains(base, "cover") {
			coverHrefs = append(coverHrefs, it.Href)
		}
	}
	for _, href := range coverHrefs {
		if f := findZipEntry(zr, opfPath, href); f != nil {
			rc, err := f.Open()
			if err == nil {
				info.Cover, _ = io.ReadAll(rc)
				rc.Close()
				break
			}
		}
	}
	return info, nil
}

// zipNameEqual compares a zip entry name against a path from an XML
// reference, tolerating case differences and percent-encoding.
func zipNameEqual(entryName, ref string) bool {
	n := path.Clean(strings.ReplaceAll(entryName, "\\", "/"))
	for _, r := range refCandidates(ref) {
		if n == r || strings.EqualFold(n, r) {
			return true
		}
	}
	return false
}

// refCandidates returns a reference path and its percent-decoded form.
func refCandidates(ref string) []string {
	out := []string{path.Clean(strings.ReplaceAll(ref, "\\", "/"))}
	if u, err := url.PathUnescape(ref); err == nil {
		if c := path.Clean(strings.ReplaceAll(u, "\\", "/")); c != out[0] {
			out = append(out, c)
		}
	}
	return out
}

// findZipEntry resolves an OPF-relative href to a zip entry, trying the
// raw and percent-decoded forms of the href.
func findZipEntry(zr *zip.ReadCloser, opfPath, href string) *zip.File {
	base := path.Dir(path.Clean(strings.ReplaceAll(opfPath, "\\", "/")))
	for _, cand := range refCandidates(href) {
		target := path.Clean(path.Join(base, cand))
		for _, f := range zr.File {
			if zipNameEqual(f.Name, target) {
				return f
			}
		}
	}
	return nil
}

// comicInfo mirrors the ComicInfo.xml schema used by CBZ comics.
type comicInfo struct {
	XMLName             xml.Name `xml:"ComicInfo"`
	Title               string   `xml:"Title"`
	Series              string   `xml:"Series"`
	Number              string   `xml:"Number"`
	Count               string   `xml:"Count"`
	Summary             string   `xml:"Summary"`
	Writer              string   `xml:"Writer"`
	Publisher           string   `xml:"Publisher"`
	Genre               string   `xml:"Genre"`
	Tags                string   `xml:"Tags"`
	Year                string   `xml:"Year"`
	Month               string   `xml:"Month"`
	Day                 string   `xml:"Day"`
	PageCount           string   `xml:"PageCount"`
	LanguageISO         string   `xml:"LanguageISO"`
	AgeRating           string   `xml:"AgeRating"`
	CommunityRating     string   `xml:"CommunityRating"`
	AlternateSeries     string   `xml:"AlternateSeries"`
	StoryArc            string   `xml:"StoryArc"`
	SeriesGroup         string   `xml:"SeriesGroup"`
}

func parseCBZ(filePath string) (Info, error) {
	info := Info{Title: titleFromPath(filePath), Provider: "file"}
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return info, err
	}
	defer zr.Close()
	var first string
	var comic *comicInfo
	for _, f := range zr.File {
		n := strings.ToLower(f.Name)
		if n == "comicinfo.xml" && comic == nil {
			var ci comicInfo
			if xmlDecodeZip(f, &ci) == nil {
				comic = &ci
			}
			continue
		}
		if strings.HasSuffix(n, ".jpg") || strings.HasSuffix(n, ".jpeg") || strings.HasSuffix(n, ".png") || strings.HasSuffix(n, ".webp") {
			if first == "" || n < first {
				first = f.Name
			}
		}
	}
	if first != "" {
		for _, f := range zr.File {
			if f.Name == first {
				rc, err := f.Open()
				if err == nil {
					info.Cover, _ = io.ReadAll(rc)
					rc.Close()
				}
				break
			}
		}
	}
	if comic != nil {
		applyComicInfo(&info, comic)
	}
	return info, nil
}

func applyComicInfo(info *Info, ci *comicInfo) {
	if ci.Title != "" {
		info.Title = ci.Title
	}
	if ci.Series != "" {
		info.SeriesName = ci.Series
	}
	if ci.Number != "" {
		if v, err := strconv.ParseFloat(strings.TrimSpace(ci.Number), 64); err == nil {
			info.SeriesNumber = &v
		}
	}
	if ci.Summary != "" {
		info.Description = ci.Summary
	}
	if ci.Writer != "" {
		info.Authors = splitComicList(ci.Writer)
	}
	if ci.Publisher != "" {
		info.Publisher = ci.Publisher
	}
	var subjects []string
	for _, s := range []string{ci.Genre, ci.Tags, ci.SeriesGroup, ci.StoryArc, ci.AlternateSeries} {
		subjects = append(subjects, splitComicList(s)...)
	}
	if len(subjects) > 0 {
		info.Subjects = subjects
	}
	if ci.Year != "" {
		info.PublishedDate = ci.Year
		if ci.Month != "" {
			m := strings.TrimSpace(ci.Month)
			if len(m) == 1 {
				m = "0" + m
			}
			info.PublishedDate += "-" + m
			if ci.Day != "" {
				d := strings.TrimSpace(ci.Day)
				if len(d) == 1 {
					d = "0" + d
				}
				info.PublishedDate += "-" + d
			}
		}
	}
	if ci.PageCount != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(ci.PageCount)); err == nil && v > 0 {
			info.PageCount = &v
		}
	}
	if ci.LanguageISO != "" {
		info.Language = ci.LanguageISO
	}
	if ci.CommunityRating != "" {
		if v, err := strconv.ParseFloat(strings.TrimSpace(ci.CommunityRating), 64); err == nil {
			info.Rating = &v
		}
	}
}

func splitComicList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' }) {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func xmlDecodeZip(f *zip.File, v any) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) { return input, nil }
	return dec.Decode(v)
}

func looksISBN(v string) bool {
	v = strings.ReplaceAll(v, "-", "")
	if len(v) == 13 && (strings.HasPrefix(v, "978") || strings.HasPrefix(v, "979")) {
		return true
	}
	return len(v) == 10
}

func assignISBN(info *Info, v string) {
	v = strings.ReplaceAll(v, "-", "")
	if len(v) == 13 {
		info.ISBN13 = v
	} else if len(v) == 10 {
		info.ISBN10 = v
	}
}

func trimDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}
