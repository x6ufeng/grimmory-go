// Package pdfread extracts page count and outline metadata from PDF files.
package pdfread

import (
	"os"
	"sync"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func init() {
	// Prevent pdfcpu from creating ~/Library/Application Support/pdfcpu in sandboxed or headless environments.
	api.DisableConfigDir()
}

// OutlineItem matches upstream PdfOutlineItem.
type OutlineItem struct {
	Title      string        `json:"title"`
	PageNumber int           `json:"pageNumber"`
	Children   []OutlineItem `json:"children,omitempty"`
}

// Info holds cached PDF page count and outline.
type Info struct {
	PageCount int           `json:"pageCount"`
	Outline   []OutlineItem `json:"outline"`
}

type cachedPDF struct {
	info      Info
	mtimeNano int64
}

var (
	cacheMu sync.Mutex
	cache   = map[string]cachedPDF{}
	order   []string
)

const maxCacheEntries = 32

// ClearCache clears all cached PDF metadata.
func ClearCache() {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	cache = map[string]cachedPDF{}
	order = nil
}

// Invalidate removes a single PDF path from cache.
func Invalidate(pdfPath string) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	delete(cache, pdfPath)
}

// Inspect returns the page count and outline for pdfPath, using an mtime-checked cache.
func Inspect(pdfPath string) (Info, error) {
	st, err := os.Stat(pdfPath)
	if err != nil {
		return Info{Outline: []OutlineItem{}}, err
	}
	mtime := st.ModTime().UnixNano()
	cacheMu.Lock()
	if c, ok := cache[pdfPath]; ok && c.mtimeNano == mtime {
		cacheMu.Unlock()
		return c.info, nil
	}
	cacheMu.Unlock()

	info, err := parsePDF(pdfPath)
	if err != nil {
		return Info{Outline: []OutlineItem{}}, err
	}

	cacheMu.Lock()
	if _, exists := cache[pdfPath]; !exists {
		if len(order) >= maxCacheEntries {
			evict := order[0]
			order = order[1:]
			delete(cache, evict)
		}
		order = append(order, pdfPath)
	}
	cache[pdfPath] = cachedPDF{info: info, mtimeNano: mtime}
	cacheMu.Unlock()
	return info, nil
}

func parsePDF(pdfPath string) (Info, error) {
	f, err := os.Open(pdfPath)
	if err != nil {
		return Info{Outline: []OutlineItem{}}, err
	}
	defer f.Close()

	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	ctx, err := api.ReadContext(f, conf)
	if err != nil {
		return Info{Outline: []OutlineItem{}}, err
	}
	if err := pdfcpu.OptimizeXRefTable(ctx); err != nil {
		// Fall back to EnsurePageCount if optimize fails on a quirky PDF.
		_ = ctx.EnsurePageCount()
	}
	pageCount := ctx.PageCount
	if pageCount <= 0 {
		if _, err := f.Seek(0, 0); err == nil {
			if n, perr := api.PageCount(f, conf); perr == nil {
				pageCount = n
			}
		}
	}

	bms, err := pdfcpu.Bookmarks(ctx)
	outline := []OutlineItem{}
	if err == nil && len(bms) > 0 {
		outline = convertBookmarks(bms)
	}
	return Info{
		PageCount: pageCount,
		Outline:   outline,
	}, nil
}

func convertBookmarks(bms []pdfcpu.Bookmark) []OutlineItem {
	out := make([]OutlineItem, 0, len(bms))
	for _, b := range bms {
		item := OutlineItem{
			Title:      b.Title,
			PageNumber: b.PageFrom,
		}
		if len(b.Kids) > 0 {
			item.Children = convertBookmarks(b.Kids)
		}
		out = append(out, item)
	}
	return out
}
