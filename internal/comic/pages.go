// Package comic extracts page images from CBZ (zip), CBR (RAR), and CB7 (7z) archives.
package comic

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

var imageExt = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".bmp": "image/bmp",
}

func isImage(name string) (string, bool) {
	base := filepath.Base(name)
	if strings.HasPrefix(base, ".") || strings.EqualFold(base, "thumbs.db") {
		return "", false
	}
	ct, ok := imageExt[strings.ToLower(filepath.Ext(name))]
	return ct, ok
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
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".cbz", ".zip":
		zr, err := zip.OpenReader(path)
		if err != nil {
			return 0, err
		}
		defer zr.Close()
		n := 0
		for _, f := range zr.File {
			if _, ok := isImage(f.Name); ok {
				n++
			}
		}
		return n, nil
	default:
		// Open page 1 just to confirm, then walk names via helper lists.
		names, err := listNames(path)
		return len(names), err
	}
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
		sort.Strings(names)
		return names, nil
	case ".cbr", ".rar":
		return rarNames(path)
	case ".cb7", ".7z":
		return sevenNames(path)
	default:
		return nil, fmt.Errorf("unsupported comic archive %s", ext)
	}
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
	sort.Strings(names)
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
	sort.Strings(names)
	return names, nil
}

func rarPage(path string, page int) (io.ReadCloser, string, error) {
	names, err := rarNames(path)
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
	sort.Strings(names)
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
	sort.Strings(names)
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
