// Package comic extracts page images from CBZ (zip), CBR (RAR), and CB7 (7z) archives.
package comic

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

var imageExt = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".bmp": "image/bmp",
	".avif": "image/avif", ".heic": "image/heic",
}

// PageInfo matches upstream CbxPageInfo.
type PageInfo struct {
	PageNumber  int    `json:"pageNumber"`
	DisplayName string `json:"displayName"`
}

// PageDimension matches upstream CbxPageDimension.
type PageDimension struct {
	PageNumber int  `json:"pageNumber"`
	Width      int  `json:"width"`
	Height     int  `json:"height"`
	Wide       bool `json:"wide"`
}

type cachedNames struct {
	names     []string
	mtimeNano int64
}

type cachedDims struct {
	dims      []PageDimension
	mtimeNano int64
}

var (
	cacheMu    sync.Mutex
	namesCache = map[string]cachedNames{}
	namesOrder []string
	dimsCache  = map[string]cachedDims{}
	dimsOrder  []string
)

const maxCacheEntries = 64

// ClearCache clears all cached comic page lists and dimensions.
func ClearCache() {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	namesCache = map[string]cachedNames{}
	namesOrder = nil
	dimsCache = map[string]cachedDims{}
	dimsOrder = nil
}

func isImage(name string) (string, bool) {
	if strings.HasSuffix(name, "/") || strings.HasSuffix(name, `\`) {
		return "", false
	}
	norm := strings.ReplaceAll(name, `\`, "/")
	for _, seg := range strings.Split(norm, "/") {
		if strings.EqualFold(seg, "__MACOSX") {
			return "", false
		}
	}
	base := filepath.Base(norm)
	if strings.HasPrefix(base, ".") || strings.EqualFold(base, "thumbs.db") || strings.EqualFold(base, "desktop.ini") {
		return "", false
	}
	ct, ok := imageExt[strings.ToLower(filepath.Ext(base))]
	return ct, ok
}

func naturalLess(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ca, cb := a[ia], b[ib]
		da := ca >= '0' && ca <= '9'
		db := cb >= '0' && cb <= '9'
		if da && db {
			za := ia
			for ia < len(a) && a[ia] >= '0' && a[ia] <= '9' {
				ia++
			}
			zb := ib
			for ib < len(b) && b[ib] >= '0' && b[ib] <= '9' {
				ib++
			}
			na := strings.TrimLeft(a[za:ia], "0")
			nb := strings.TrimLeft(b[zb:ib], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			if ia-za != ib-zb {
				return (ia - za) < (ib - zb)
			}
			continue
		}
		la := toLowerASCII(ca)
		lb := toLowerASCII(cb)
		if la != lb {
			return la < lb
		}
		ia++
		ib++
	}
	return len(a) < len(b)
}

func toLowerASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func sortNatural(names []string) {
	sort.Slice(names, func(i, j int) bool {
		return naturalLess(names[i], names[j])
	})
}

// Page returns the 1-based page image and its content type.
func Page(path string, page int) (io.ReadCloser, string, error) {
	if page < 1 {
		page = 1
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".cbz", ".zip":
		return zipPage(path, page)
	case ".cbr", ".rar":
		return rarPage(path, page)
	case ".cb7", ".7z":
		return sevenPage(path, page)
	default:
		return nil, "", fmt.Errorf("unsupported comic archive %s", ext)
	}
}

// Count returns the number of image pages in the archive.
func Count(path string) (int, error) {
	names, err := listNamesCached(path)
	return len(names), err
}

// ListPages returns ordered 1-based page info entries for the archive.
func ListPages(path string) ([]PageInfo, error) {
	names, err := listNamesCached(path)
	if err != nil {
		return nil, err
	}
	out := make([]PageInfo, 0, len(names))
	for i, n := range names {
		norm := strings.ReplaceAll(n, `\`, "/")
		out = append(out, PageInfo{
			PageNumber:  i + 1,
			DisplayName: filepath.Base(norm),
		})
	}
	return out, nil
}

// Dimensions returns width, height, and wide flag for every page in the archive.
func Dimensions(path string) ([]PageDimension, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	mtime := st.ModTime().UnixNano()
	cacheMu.Lock()
	if c, ok := dimsCache[path]; ok && c.mtimeNano == mtime {
		out := append([]PageDimension(nil), c.dims...)
		cacheMu.Unlock()
		return out, nil
	}
	cacheMu.Unlock()

	dims, err := computeDimensions(path)
	if err != nil {
		return nil, err
	}

	cacheMu.Lock()
	if _, exists := dimsCache[path]; !exists {
		if len(dimsOrder) >= maxCacheEntries {
			evict := dimsOrder[0]
			dimsOrder = dimsOrder[1:]
			delete(dimsCache, evict)
		}
		dimsOrder = append(dimsOrder, path)
	}
	dimsCache[path] = cachedDims{dims: dims, mtimeNano: mtime}
	cacheMu.Unlock()
	return append([]PageDimension(nil), dims...), nil
}

func listNamesCached(path string) ([]string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	mtime := st.ModTime().UnixNano()
	cacheMu.Lock()
	if c, ok := namesCache[path]; ok && c.mtimeNano == mtime {
		out := append([]string(nil), c.names...)
		cacheMu.Unlock()
		return out, nil
	}
	cacheMu.Unlock()

	names, err := listNames(path)
	if err != nil {
		return nil, err
	}

	cacheMu.Lock()
	if _, exists := namesCache[path]; !exists {
		if len(namesOrder) >= maxCacheEntries {
			evict := namesOrder[0]
			namesOrder = namesOrder[1:]
			delete(namesCache, evict)
		}
		namesOrder = append(namesOrder, path)
	}
	namesCache[path] = cachedNames{names: names, mtimeNano: mtime}
	cacheMu.Unlock()
	return append([]string(nil), names...), nil
}

func listNames(path string) ([]string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".cbz", ".zip":
		zr, err := zip.OpenReader(path)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		var names []string
		for _, f := range zr.File {
			if _, ok := isImage(f.Name); ok {
				names = append(names, f.Name)
			}
		}
		sortNatural(names)
		return names, nil
	case ".cbr", ".rar":
		return rarNames(path)
	case ".cb7", ".7z":
		return sevenNames(path)
	default:
		return nil, fmt.Errorf("unsupported comic archive %s", ext)
	}
}

func computeDimensions(path string) ([]PageDimension, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".cbz", ".zip":
		return zipDimensions(path)
	case ".cbr", ".rar":
		return rarDimensions(path)
	case ".cb7", ".7z":
		return sevenDimensions(path)
	default:
		return nil, fmt.Errorf("unsupported comic archive %s", ext)
	}
}

func zipDimensions(path string) ([]PageDimension, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var names []string
	index := map[string]*zip.File{}
	for _, f := range zr.File {
		if _, ok := isImage(f.Name); ok {
			names = append(names, f.Name)
			index[f.Name] = f
		}
	}
	sortNatural(names)
	out := make([]PageDimension, 0, len(names))
	for i, name := range names {
		w, h := 0, 0
		if rc, err := index[name].Open(); err == nil {
			w, h = decodeImageDims(rc, name)
			_ = rc.Close()
		}
		out = append(out, PageDimension{
			PageNumber: i + 1,
			Width:      w,
			Height:     h,
			Wide:       w > h && h > 0,
		})
	}
	return out, nil
}

func rarDimensions(path string) ([]PageDimension, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rr, err := rardecode.NewReader(f)
	if err != nil {
		return nil, err
	}
	type dim struct{ w, h int }
	byName := map[string]dim{}
	var names []string
	for {
		hdr, err := rr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if _, ok := isImage(hdr.Name); ok {
			names = append(names, hdr.Name)
			w, h := decodeImageDims(rr, hdr.Name)
			byName[hdr.Name] = dim{w: w, h: h}
		}
	}
	sortNatural(names)
	out := make([]PageDimension, 0, len(names))
	for i, name := range names {
		d := byName[name]
		out = append(out, PageDimension{
			PageNumber: i + 1,
			Width:      d.w,
			Height:     d.h,
			Wide:       d.w > d.h && d.h > 0,
		})
	}
	return out, nil
}

func sevenDimensions(path string) ([]PageDimension, error) {
	r, err := sevenzip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var names []string
	index := map[string]*sevenzip.File{}
	for _, f := range r.File {
		if _, ok := isImage(f.Name); ok {
			names = append(names, f.Name)
			index[f.Name] = f
		}
	}
	sortNatural(names)
	out := make([]PageDimension, 0, len(names))
	for i, name := range names {
		w, h := 0, 0
		if rc, err := index[name].Open(); err == nil {
			w, h = decodeImageDims(rc, name)
			_ = rc.Close()
		}
		out = append(out, PageDimension{
			PageNumber: i + 1,
			Width:      w,
			Height:     h,
			Wide:       w > h && h > 0,
		})
	}
	return out, nil
}

func decodeImageDims(r io.Reader, name string) (int, int) {
	// Read small header buffer first so we can handle WebP and stdlib formats cleanly.
	var header [64]byte
	n, err := io.ReadFull(r, header[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return 0, 0
	}
	head := header[:n]
	if strings.EqualFold(filepath.Ext(name), ".webp") || (len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP") {
		if w, h, ok := parseWebPDims(head); ok {
			return w, h
		}
	}
	mr := io.MultiReader(bytesReader(head), r)
	cfg, _, err := image.DecodeConfig(mr)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func bytesReader(b []byte) io.Reader {
	return strings.NewReader(string(b))
}

func parseWebPDims(b []byte) (int, int, bool) {
	if len(b) < 30 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	chunk := string(b[12:16])
	switch chunk {
	case "VP8X":
		if len(b) < 30 {
			return 0, 0, false
		}
		w := 1 + int(b[24]) + int(b[25])<<8 + int(b[26])<<16
		h := 1 + int(b[27]) + int(b[28])<<8 + int(b[29])<<16
		return w, h, w > 0 && h > 0
	case "VP8L":
		if len(b) < 25 || b[20] != 0x2f {
			return 0, 0, false
		}
		bits := binary.LittleEndian.Uint32(b[21:25])
		w := int(bits&0x3FFF) + 1
		h := int((bits>>14)&0x3FFF) + 1
		return w, h, w > 0 && h > 0
	case "VP8 ":
		if len(b) < 30 || b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return 0, 0, false
		}
		w := int(binary.LittleEndian.Uint16(b[26:28])) & 0x3FFF
		h := int(binary.LittleEndian.Uint16(b[28:30])) & 0x3FFF
		return w, h, w > 0 && h > 0
	}
	return 0, 0, false
}

func zipPage(path string, page int) (io.ReadCloser, string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, "", err
	}
	var names []string
	index := map[string]*zip.File{}
	for _, f := range zr.File {
		if _, ok := isImage(f.Name); ok {
			names = append(names, f.Name)
			index[f.Name] = f
		}
	}
	sortNatural(names)
	if page > len(names) {
		zr.Close()
		return nil, "", os.ErrNotExist
	}
	zf := index[names[page-1]]
	rc, err := zf.Open()
	if err != nil {
		zr.Close()
		return nil, "", err
	}
	ct, _ := isImage(zf.Name)
	return &multiClose{ReadCloser: rc, also: zr}, ct, nil
}

type multiClose struct {
	io.ReadCloser
	also io.Closer
}

func (m *multiClose) Close() error {
	err := m.ReadCloser.Close()
	if m.also != nil {
		_ = m.also.Close()
	}
	return err
}

func rarNames(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rr, err := rardecode.NewReader(f)
	if err != nil {
		return nil, err
	}
	var names []string
	for {
		hdr, err := rr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if _, ok := isImage(hdr.Name); ok {
			names = append(names, hdr.Name)
		}
	}
	sortNatural(names)
	return names, nil
}

func rarPage(path string, page int) (io.ReadCloser, string, error) {
	names, err := listNamesCached(path)
	if err != nil {
		return nil, "", err
	}
	if page > len(names) {
		return nil, "", os.ErrNotExist
	}
	want := names[page-1]
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	rr, err := rardecode.NewReader(f)
	if err != nil {
		f.Close()
		return nil, "", err
	}
	for {
		hdr, err := rr.Next()
		if err == io.EOF {
			f.Close()
			return nil, "", os.ErrNotExist
		}
		if err != nil {
			f.Close()
			return nil, "", err
		}
		if hdr.Name == want {
			ct, _ := isImage(hdr.Name)
			pr, pw := io.Pipe()
			go func() {
				_, copyErr := io.Copy(pw, rr)
				_ = f.Close()
				_ = pw.CloseWithError(copyErr)
			}()
			return pr, ct, nil
		}
	}
}

func sevenNames(path string) ([]string, error) {
	r, err := sevenzip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var names []string
	for _, f := range r.File {
		if _, ok := isImage(f.Name); ok {
			names = append(names, f.Name)
		}
	}
	sortNatural(names)
	return names, nil
}

func sevenPage(path string, page int) (io.ReadCloser, string, error) {
	r, err := sevenzip.OpenReader(path)
	if err != nil {
		return nil, "", err
	}
	var names []string
	index := map[string]*sevenzip.File{}
	for _, f := range r.File {
		if _, ok := isImage(f.Name); ok {
			names = append(names, f.Name)
			index[f.Name] = f
		}
	}
	sortNatural(names)
	if page > len(names) {
		r.Close()
		return nil, "", os.ErrNotExist
	}
	zf := index[names[page-1]]
	rc, err := zf.Open()
	if err != nil {
		r.Close()
		return nil, "", err
	}
	ct, _ := isImage(zf.Name)
	return &multiClose{ReadCloser: rc, also: r}, ct, nil
}
