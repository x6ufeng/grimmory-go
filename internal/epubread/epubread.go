// Package epubread lists and serves EPUB spine items for the built-in reader.
package epubread

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"mime"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
)

// Item is a readable spine entry.
type Item struct {
	Index int    `json:"index"`
	ID    string `json:"id"`
	Href  string `json:"href"`
	Title string `json:"title"`
}

// SpineItem matches upstream EpubSpineItem.
type SpineItem struct {
	IDRef     string `json:"idref"`
	Href      string `json:"href"`
	MediaType string `json:"mediaType"`
	Linear    bool   `json:"linear"`
}

// ManifestItem matches upstream EpubManifestItem.
type ManifestItem struct {
	ID         string   `json:"id"`
	Href       string   `json:"href"`
	MediaType  string   `json:"mediaType"`
	Properties []string `json:"properties,omitempty"`
	Size       int64    `json:"size"`
}

// TocItem matches upstream EpubTocItem.
type TocItem struct {
	Label    string    `json:"label"`
	Href     string    `json:"href"`
	Children []TocItem `json:"children,omitempty"`
}

// BookInfo matches upstream EpubBookInfo for streaming Foliate reader.
type BookInfo struct {
	ContainerPath string         `json:"containerPath"`
	RootPath      string         `json:"rootPath"`
	Spine         []SpineItem    `json:"spine"`
	Manifest      []ManifestItem `json:"manifest"`
	Toc           TocItem        `json:"toc"`
	Metadata      map[string]any `json:"metadata"`
	CoverPath     string         `json:"coverPath,omitempty"`
}

type cachedBookInfo struct {
	info      *BookInfo
	mtimeNano int64
	byHref    map[string]string // href -> mediaType
}

var (
	infoCacheMu sync.Mutex
	infoCache   = map[string]cachedBookInfo{}
	infoOrder   []string
)

const maxInfoCacheEntries = 50

// ClearCache clears the cached EPUB metadata.
func ClearCache() {
	infoCacheMu.Lock()
	defer infoCacheMu.Unlock()
	infoCache = map[string]cachedBookInfo{}
	infoOrder = nil
}

type containerXML struct {
	Rootfiles []struct {
		FullPath string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}

type opfPackage struct {
	Manifest struct {
		Items []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			MediaType  string `xml:"media-type,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		Toc      string `xml:"toc,attr"`
		Itemrefs []struct {
			IDRef  string `xml:"idref,attr"`
			Linear string `xml:"linear,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
	Metadata struct {
		Title       []string `xml:"title"`
		Creator     []string `xml:"creator"`
		Language    []string `xml:"language"`
		Publisher   []string `xml:"publisher"`
		Description []string `xml:"description"`
		Identifier  []string `xml:"identifier"`
		Meta        []struct {
			Name     string `xml:"name,attr"`
			Content  string `xml:"content,attr"`
			Property string `xml:"property,attr"`
		} `xml:"meta"`
	} `xml:"metadata"`
}

type ncxXML struct {
	NavMap struct {
		Points []navPoint `xml:"navPoint"`
	} `xml:"navMap"`
}

type navPoint struct {
	Label struct {
		Text string `xml:"text"`
	} `xml:"navLabel"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Points []navPoint `xml:"navPoint"`
}

// Open an EPUB and list spine items, with titles from NCX/nav when possible.
func Contents(epubPath string) ([]Item, error) {
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	opfPath, err := findOPF(zr)
	if err != nil {
		return nil, err
	}
	opf, err := readOPF(zr, opfPath)
	if err != nil {
		return nil, err
	}
	base := path.Dir(opfPath)
	byID := map[string]string{}
	navHref := ""
	for _, it := range opf.Manifest.Items {
		href := path.Join(base, it.Href)
		href = path.Clean(href)
		byID[it.ID] = href
		if strings.Contains(it.Properties, "nav") || strings.HasSuffix(strings.ToLower(it.Href), "ncx") || it.MediaType == "application/x-dtbncx+xml" {
			navHref = href
		}
	}
	titles := map[string]string{}
	if navHref != "" {
		titles = navTitles(zr, navHref)
	}
	var out []Item
	for i, ref := range opf.Spine.Itemrefs {
		href := byID[ref.IDRef]
		if href == "" {
			continue
		}
		title := titles[href]
		if title == "" {
			title = titles[stripFrag(href)]
		}
		if title == "" {
			title = path.Base(href)
		}
		out = append(out, Item{Index: i, ID: ref.IDRef, Href: href, Title: title})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("epub has no spine items")
	}
	return out, nil
}

// Inspect parses and caches full EPUB metadata for the streaming reader.
func Inspect(epubPath string) (*BookInfo, error) {
	c, err := inspectCached(epubPath)
	if err != nil {
		return nil, err
	}
	return c.info, nil
}

func inspectCached(epubPath string) (cachedBookInfo, error) {
	st, err := os.Stat(epubPath)
	if err != nil {
		return cachedBookInfo{}, err
	}
	mtime := st.ModTime().UnixNano()
	infoCacheMu.Lock()
	if c, ok := infoCache[epubPath]; ok && c.mtimeNano == mtime {
		infoCacheMu.Unlock()
		return c, nil
	}
	infoCacheMu.Unlock()

	c, err := parseBookInfo(epubPath, mtime)
	if err != nil {
		return cachedBookInfo{}, err
	}
	infoCacheMu.Lock()
	if _, exists := infoCache[epubPath]; !exists {
		if len(infoOrder) >= maxInfoCacheEntries {
			evict := infoOrder[0]
			infoOrder = infoOrder[1:]
			delete(infoCache, evict)
		}
		infoOrder = append(infoOrder, epubPath)
	}
	infoCache[epubPath] = c
	infoCacheMu.Unlock()
	return c, nil
}

func parseBookInfo(epubPath string, mtime int64) (cachedBookInfo, error) {
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return cachedBookInfo{}, err
	}
	defer zr.Close()

	sizeMap := make(map[string]int64, len(zr.File))
	for _, f := range zr.File {
		sizeMap[path.Clean(f.Name)] = int64(f.UncompressedSize64)
		sizeMap[f.Name] = int64(f.UncompressedSize64)
	}

	opfPath, err := findOPF(zr)
	if err != nil {
		return cachedBookInfo{}, err
	}
	opf, err := readOPF(zr, opfPath)
	if err != nil {
		return cachedBookInfo{}, err
	}
	opfClean := path.Clean(opfPath)
	rootPath := ""
	if idx := strings.LastIndex(opfClean, "/"); idx >= 0 {
		rootPath = opfClean[:idx+1]
	}

	coverMetaID := ""
	for _, m := range opf.Metadata.Meta {
		if strings.EqualFold(strings.TrimSpace(m.Name), "cover") && strings.TrimSpace(m.Content) != "" {
			coverMetaID = strings.TrimSpace(m.Content)
			break
		}
	}

	manifest := make([]ManifestItem, 0, len(opf.Manifest.Items))
	byID := make(map[string]ManifestItem, len(opf.Manifest.Items))
	byHref := make(map[string]string, len(opf.Manifest.Items))
	var navHref, ncxHref, coverPath string

	for _, it := range opf.Manifest.Items {
		rawHref := strings.TrimSpace(it.Href)
		if dec, decErr := url.PathUnescape(rawHref); decErr == nil && dec != "" {
			if _, ok := sizeMap[path.Clean(rootPath+rawHref)]; !ok {
				if _, ok2 := sizeMap[path.Clean(rootPath+dec)]; ok2 {
					rawHref = dec
				}
			}
		}
		fullHref := path.Clean(rootPath + rawHref)
		mt := strings.TrimSpace(it.MediaType)
		if mt == "" {
			mt = guessContentType(fullHref)
		}
		var props []string
		for _, p := range strings.Fields(it.Properties) {
			props = append(props, p)
			if p == "nav" && navHref == "" {
				navHref = fullHref
			}
			if p == "cover-image" && coverPath == "" {
				coverPath = fullHref
			}
		}
		sz := sizeMap[fullHref]
		if sz == 0 {
			if dec, decErr := url.PathUnescape(fullHref); decErr == nil {
				sz = sizeMap[path.Clean(dec)]
			}
		}
		mi := ManifestItem{
			ID:         it.ID,
			Href:       fullHref,
			MediaType:  mt,
			Properties: props,
			Size:       sz,
		}
		manifest = append(manifest, mi)
		byID[it.ID] = mi
		byHref[fullHref] = mt

		if mt == "application/x-dtbncx+xml" || strings.HasSuffix(strings.ToLower(fullHref), ".ncx") {
			if ncxHref == "" || it.ID == opf.Spine.Toc {
				ncxHref = fullHref
			}
		}
		if coverPath == "" && coverMetaID != "" && it.ID == coverMetaID {
			coverPath = fullHref
		}
	}
	if coverPath == "" {
		for _, mi := range manifest {
			if strings.HasPrefix(mi.MediaType, "image/") && (strings.Contains(strings.ToLower(mi.ID), "cover") || strings.Contains(strings.ToLower(mi.Href), "cover")) {
				coverPath = mi.Href
				break
			}
		}
	}

	spine := make([]SpineItem, 0, len(opf.Spine.Itemrefs))
	for _, ref := range opf.Spine.Itemrefs {
		mi, ok := byID[ref.IDRef]
		if !ok {
			continue
		}
		linear := !strings.EqualFold(strings.TrimSpace(ref.Linear), "no")
		spine = append(spine, SpineItem{
			IDRef:     ref.IDRef,
			Href:      mi.Href,
			MediaType: mi.MediaType,
			Linear:    linear,
		})
	}

	md := map[string]any{}
	if len(opf.Metadata.Title) > 0 && strings.TrimSpace(opf.Metadata.Title[0]) != "" {
		md["title"] = strings.TrimSpace(opf.Metadata.Title[0])
	}
	if len(opf.Metadata.Creator) > 0 && strings.TrimSpace(opf.Metadata.Creator[0]) != "" {
		md["creator"] = strings.TrimSpace(opf.Metadata.Creator[0])
	}
	if len(opf.Metadata.Language) > 0 && strings.TrimSpace(opf.Metadata.Language[0]) != "" {
		md["language"] = strings.TrimSpace(opf.Metadata.Language[0])
	}
	if len(opf.Metadata.Publisher) > 0 && strings.TrimSpace(opf.Metadata.Publisher[0]) != "" {
		md["publisher"] = strings.TrimSpace(opf.Metadata.Publisher[0])
	}
	if len(opf.Metadata.Description) > 0 && strings.TrimSpace(opf.Metadata.Description[0]) != "" {
		md["description"] = strings.TrimSpace(opf.Metadata.Description[0])
	}
	if len(opf.Metadata.Identifier) > 0 && strings.TrimSpace(opf.Metadata.Identifier[0]) != "" {
		md["identifier"] = strings.TrimSpace(opf.Metadata.Identifier[0])
	}

	toc := TocItem{Label: "Table of Contents"}
	if navHref != "" {
		toc.Children = buildTocFromFile(zr, navHref)
	}
	if len(toc.Children) == 0 && ncxHref != "" {
		toc.Children = buildTocFromFile(zr, ncxHref)
	}

	info := &BookInfo{
		ContainerPath: opfClean,
		RootPath:      rootPath,
		Spine:         spine,
		Manifest:      manifest,
		Toc:           toc,
		Metadata:      md,
		CoverPath:     coverPath,
	}
	return cachedBookInfo{info: info, mtimeNano: mtime, byHref: byHref}, nil
}

func buildTocFromFile(zr *zip.ReadCloser, href string) []TocItem {
	for _, f := range zr.File {
		if path.Clean(f.Name) != path.Clean(href) && f.Name != href {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		base := path.Dir(href)
		if strings.Contains(strings.ToLower(href), "ncx") {
			var ncx ncxXML
			if xml.Unmarshal(data, &ncx) == nil {
				var walk func([]navPoint) []TocItem
				walk = func(pts []navPoint) []TocItem {
					var items []TocItem
					for _, p := range pts {
						src := strings.TrimSpace(p.Content.Src)
						if src != "" {
							src = resolveRelativeHref(base, src)
						}
						item := TocItem{
							Label:    strings.TrimSpace(p.Label.Text),
							Href:     src,
							Children: walk(p.Points),
						}
						if item.Label != "" || item.Href != "" {
							items = append(items, item)
						}
					}
					return items
				}
				return walk(ncx.NavMap.Points)
			}
			return nil
		}
		// EPUB3 XHTML nav: collect links preserving fragments
		s := string(data)
		lower := strings.ToLower(s)
		var items []TocItem
		idx := 0
		for {
			i := strings.Index(lower[idx:], "<a ")
			if i < 0 {
				break
			}
			i += idx
			gt := strings.Index(s[i:], ">")
			if gt < 0 {
				break
			}
			tag := s[i : i+gt]
			end := strings.Index(strings.ToLower(s[i+gt:]), "</a>")
			if end < 0 {
				idx = i + gt + 1
				continue
			}
			text := strings.TrimSpace(stripTags(s[i+gt+1 : i+gt+end]))
			linkHref := attr(tag, "href")
			if linkHref != "" && !strings.HasPrefix(linkHref, "#") && text != "" {
				items = append(items, TocItem{
					Label: text,
					Href:  resolveRelativeHref(base, linkHref),
				})
			}
			idx = i + gt + end + 4
		}
		return items
	}
	return nil
}

func resolveRelativeHref(base, raw string) string {
	frag := ""
	if i := strings.Index(raw, "#"); i >= 0 {
		frag = raw[i:]
		raw = raw[:i]
	}
	joined := path.Clean(path.Join(base, raw))
	return joined + frag
}

func guessContentType(inner string) string {
	switch strings.ToLower(path.Ext(inner)) {
	case ".xhtml", ".html", ".htm":
		return "application/xhtml+xml"
	case ".css":
		return "text/css"
	case ".js":
		return "application/javascript"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".xml":
		return "application/xml"
	case ".ncx":
		return "application/x-dtbncx+xml"
	case ".opf":
		return "application/oebps-package+xml"
	default:
		if ct := mime.TypeByExtension(path.Ext(inner)); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}

// OpenFileResolved opens inner inside epubPath, checking direct ZIP path first and then rootPath + inner.
func OpenFileResolved(epubPath, inner string) (io.ReadCloser, string, error) {
	inner = path.Clean(strings.TrimPrefix(inner, "/"))
	if inner == "" || inner == "." || strings.HasPrefix(inner, "..") {
		return nil, "", fmt.Errorf("invalid path")
	}
	c, err := inspectCached(epubPath)
	candidates := []string{inner}
	if err == nil && c.info != nil && c.info.RootPath != "" && !strings.HasPrefix(inner, c.info.RootPath) {
		candidates = append(candidates, path.Clean(c.info.RootPath+inner))
	}
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return nil, "", err
	}
	for _, cand := range candidates {
		for _, f := range zr.File {
			if path.Clean(f.Name) == cand || f.Name == cand {
				rc, err := f.Open()
				if err != nil {
					zr.Close()
					return nil, "", err
				}
				ct := ""
				if c.byHref != nil {
					ct = c.byHref[cand]
				}
				if ct == "" {
					ct = guessContentType(cand)
				}
				return &zipCloser{ReadCloser: rc, z: zr}, ct, nil
			}
		}
	}
	zr.Close()
	return nil, "", osErrNotExist()
}

// OpenFile returns a reader for a path inside the EPUB (cleaned, no escape).
func OpenFile(epubPath, inner string) (io.ReadCloser, string, error) {
	inner = path.Clean(strings.TrimPrefix(inner, "/"))
	if inner == "." || strings.HasPrefix(inner, "..") {
		return nil, "", fmt.Errorf("invalid path")
	}
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return nil, "", err
	}
	for _, f := range zr.File {
		if path.Clean(f.Name) == inner || f.Name == inner {
			rc, err := f.Open()
			if err != nil {
				zr.Close()
				return nil, "", err
			}
			ct := mime.TypeByExtension(path.Ext(inner))
			if ct == "" {
				switch strings.ToLower(path.Ext(inner)) {
				case ".xhtml", ".html", ".htm":
					ct = "application/xhtml+xml"
				case ".css":
					ct = "text/css"
				case ".jpg", ".jpeg":
					ct = "image/jpeg"
				case ".png":
					ct = "image/png"
				case ".svg":
					ct = "image/svg+xml"
				case ".ttf", ".otf":
					ct = "font/ttf"
				default:
					ct = "application/octet-stream"
				}
			}
			return &zipCloser{ReadCloser: rc, z: zr}, ct, nil
		}
	}
	zr.Close()
	return nil, "", osErrNotExist()
}

type zipCloser struct {
	io.ReadCloser
	z *zip.ReadCloser
}

func (z *zipCloser) Close() error {
	err := z.ReadCloser.Close()
	_ = z.z.Close()
	return err
}

func osErrNotExist() error { return errNotFound }

var errNotFound = fmt.Errorf("not found")

func IsNotFound(err error) bool { return err == errNotFound }

func findOPF(zr *zip.ReadCloser) (string, error) {
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "META-INF/container.xml") {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			var c containerXML
			err = xml.NewDecoder(rc).Decode(&c)
			rc.Close()
			if err != nil {
				return "", err
			}
			if len(c.Rootfiles) > 0 && c.Rootfiles[0].FullPath != "" {
				return c.Rootfiles[0].FullPath, nil
			}
		}
	}
	for _, f := range zr.File {
		if strings.HasSuffix(strings.ToLower(f.Name), ".opf") {
			return f.Name, nil
		}
	}
	return "", fmt.Errorf("no OPF in epub")
}

func readOPF(zr *zip.ReadCloser, opfPath string) (*opfPackage, error) {
	for _, f := range zr.File {
		if f.Name == opfPath {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			var p opfPackage
			if err := xml.NewDecoder(rc).Decode(&p); err != nil {
				return nil, err
			}
			return &p, nil
		}
	}
	return nil, fmt.Errorf("opf not found")
}

func navTitles(zr *zip.ReadCloser, href string) map[string]string {
	out := map[string]string{}
	for _, f := range zr.File {
		if path.Clean(f.Name) != path.Clean(href) && f.Name != href {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return out
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		base := path.Dir(href)
		// NCX
		if strings.Contains(strings.ToLower(href), "ncx") {
			var ncx ncxXML
			if xml.Unmarshal(data, &ncx) == nil {
				var walk func([]navPoint)
				walk = func(pts []navPoint) {
					for _, p := range pts {
						src := stripFrag(path.Clean(path.Join(base, p.Content.Src)))
						if p.Label.Text != "" {
							out[src] = strings.TrimSpace(p.Label.Text)
						}
						walk(p.Points)
					}
				}
				walk(ncx.NavMap.Points)
			}
			return out
		}
		// XHTML nav: collect <a href>
		collectNavHrefs(data, base, out)
		return out
	}
	return out
}

func collectNavHrefs(data []byte, base string, out map[string]string) {
	s := string(data)
	lower := strings.ToLower(s)
	idx := 0
	for {
		i := strings.Index(lower[idx:], "<a ")
		if i < 0 {
			break
		}
		i += idx
		gt := strings.Index(s[i:], ">")
		if gt < 0 {
			break
		}
		tag := s[i : i+gt]
		end := strings.Index(strings.ToLower(s[i+gt:]), "</a>")
		if end < 0 {
			idx = i + gt + 1
			continue
		}
		text := stripTags(s[i+gt+1 : i+gt+end])
		href := attr(tag, "href")
		if href != "" && !strings.HasPrefix(href, "#") && text != "" {
			out[stripFrag(path.Clean(path.Join(base, href)))] = strings.TrimSpace(text)
		}
		idx = i + gt + end + 4
	}
}

func attr(tag, name string) string {
	for _, q := range []string{name + `="`, name + `='`} {
		i := strings.Index(strings.ToLower(tag), q)
		if i < 0 {
			continue
		}
		rest := tag[i+len(q):]
		if j := strings.IndexByte(rest, q[len(q)-1]); j >= 0 {
			return rest[:j]
		}
	}
	return ""
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		if r == '<' {
			in = true
			continue
		}
		if r == '>' {
			in = false
			continue
		}
		if !in {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func stripFrag(s string) string {
	if i := strings.Index(s, "#"); i >= 0 {
		return s[:i]
	}
	return s
}

// RewriteHTML rewrites relative src/href/xlink:href so the in-app reader can
// load images and styles through /api/v1/epub/{id}/file?path=...
func RewriteHTML(htmlPage, partPath, prefix, token string) string {
	return rewriteAttrs(htmlPage, partPath, prefix, token, []string{"src", "href", "xlink:href", "poster"})
}

// RewriteCSS rewrites url(...) in stylesheets.
func RewriteCSS(css, partPath, prefix, token string) string {
	return rewriteCSSURLs(css, partPath, prefix, token)
}

func rewriteAttrs(s, partPath, prefix, token string, attrs []string) string {
	for _, attr := range attrs {
		s = rewriteOneAttr(s, attr, partPath, prefix, token)
	}
	return s
}

func rewriteOneAttr(s, attr, partPath, prefix, token string) string {
	var b strings.Builder
	lower := strings.ToLower(s)
	key := strings.ToLower(attr) + "="
	i := 0
	for {
		j := strings.Index(lower[i:], key)
		if j < 0 {
			b.WriteString(s[i:])
			break
		}
		j += i
		b.WriteString(s[i:j])
		eq := j + len(key)
		if eq >= len(s) {
			b.WriteString(s[j:])
			break
		}
		q := s[eq]
		if q != '"' && q != '\'' {
			b.WriteString(s[j : eq+1])
			i = eq + 1
			continue
		}
		end := strings.IndexByte(s[eq+1:], q)
		if end < 0 {
			b.WriteString(s[j:])
			break
		}
		val := s[eq+1 : eq+1+end]
		b.WriteString(s[j : eq+1])
		b.WriteString(rewriteURL(val, partPath, prefix, token))
		b.WriteByte(q)
		i = eq + 2 + end
	}
	return b.String()
}

func rewriteCSSURLs(s, partPath, prefix, token string) string {
	var b strings.Builder
	lower := strings.ToLower(s)
	i := 0
	for {
		j := strings.Index(lower[i:], "url(")
		if j < 0 {
			b.WriteString(s[i:])
			break
		}
		j += i
		b.WriteString(s[i:j])
		k := strings.Index(s[j+4:], ")")
		if k < 0 {
			b.WriteString(s[j:])
			break
		}
		inner := strings.TrimSpace(s[j+4 : j+4+k])
		inner = strings.Trim(inner, `"'`)
		b.WriteString("url(")
		b.WriteString(`"` + rewriteURL(inner, partPath, prefix, token) + `"`)
		b.WriteString(")")
		i = j + 4 + k + 1
	}
	return b.String()
}

func rewriteURL(val, partPath, prefix, token string) string {
	v := strings.TrimSpace(val)
	if v == "" || strings.HasPrefix(v, "#") || strings.HasPrefix(v, "data:") || strings.HasPrefix(v, "mailto:") || strings.HasPrefix(v, "javascript:") {
		return val
	}
	lv := strings.ToLower(v)
	if strings.HasPrefix(lv, "http://") || strings.HasPrefix(lv, "https://") || strings.HasPrefix(lv, "/") {
		return val
	}
	dir := path.Dir(partPath)
	resolved := path.Clean(path.Join(dir, stripFrag(v)))
	frag := ""
	if i := strings.Index(v, "#"); i >= 0 {
		frag = v[i:]
	}
	out := prefix + "?path=" + urlQuery(resolved)
	if token != "" {
		out += "&token=" + urlQuery(token)
	}
	return out + frag
}

func urlQuery(s string) string {
	return url.QueryEscape(s)
}
