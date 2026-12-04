package cbxwrite

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

// UpdateFileMaybeConvert writes ComicInfo into a CBZ. When path is CBR/CB7 and
// allowConvert is true, entries are recompressed into a sibling .cbz (matching
// original convertCbrCb7ToCbz), the original archive is removed on success, and
// the new CBZ path is returned. Without allowConvert, CBR/CB7 still return a
// clear skip error.
func UpdateFileMaybeConvert(path string, md Metadata, allowConvert bool) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".cbz":
		return path, UpdateFile(path, md)
	case ".cbr", ".cb7":
		if !allowConvert {
			return path, fmt.Errorf("cbx write-back supports CBZ only (got %s); convert first", ext)
		}
		return convertToCBZAndWrite(path, md)
	case ".cbt":
		return path, fmt.Errorf("cbx write-back supports CBZ only (got %s); convert first", ext)
	default:
		return path, fmt.Errorf("not a CBX file: %s", ext)
	}
}

func convertToCBZAndWrite(srcPath string, md Metadata) (string, error) {
	fi, err := os.Stat(srcPath)
	if err != nil {
		return srcPath, err
	}
	if fi.IsDir() {
		return srcPath, fmt.Errorf("cbx path is a directory: %s", srcPath)
	}

	dstPath := replaceExt(srcPath, ".cbz")
	backup := srcPath + ".bak"
	if err := copyFile(srcPath, backup); err != nil {
		return srcPath, fmt.Errorf("backup cbx: %w", err)
	}

	xmlBytes, err := buildComicInfo(md)
	if err != nil {
		_ = os.Remove(backup)
		return srcPath, err
	}

	tmp := dstPath + ".tmp"
	if err := rebuildAsCBZ(srcPath, tmp, xmlBytes); err != nil {
		_ = os.Remove(tmp)
		_ = copyFile(backup, srcPath)
		_ = os.Remove(backup)
		return srcPath, err
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		_ = copyFile(backup, srcPath)
		_ = os.Remove(backup)
		return srcPath, err
	}
	if srcPath != dstPath {
		_ = os.Remove(srcPath)
	}
	_ = os.Remove(backup)
	return dstPath, nil
}

func rebuildAsCBZ(srcPath, dstPath string, xmlBytes []byte) error {
	entries, err := listArchiveEntries(srcPath)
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

	comicInfoName := "ComicInfo.xml"
	for _, name := range entries {
		base := filepath.Base(name)
		if strings.EqualFold(base, "ComicInfo.xml") {
			comicInfoName = name
			continue
		}
		if !isPathSafe(name) {
			continue
		}
		data, err := readArchiveEntry(srcPath, name)
		if err != nil {
			return err
		}
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	w, err := zw.Create(comicInfoName)
	if err != nil {
		return err
	}
	if _, err := w.Write(xmlBytes); err != nil {
		return err
	}
	return zw.Close()
}

func listArchiveEntries(path string) ([]string, error) {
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
			if !f.FileInfo().IsDir() {
				names = append(names, f.Name)
			}
		}
		return names, nil
	case ".cbr", ".rar":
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
			if hdr == nil || hdr.IsDir {
				continue
			}
			names = append(names, hdr.Name)
		}
		return names, nil
	case ".cb7", ".7z":
		r, err := sevenzip.OpenReader(path)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		var names []string
		for _, f := range r.File {
			if f.FileInfo().IsDir() {
				continue
			}
			names = append(names, f.Name)
		}
		return names, nil
	default:
		return nil, fmt.Errorf("unsupported archive %s", ext)
	}
}

func readArchiveEntry(path, name string) ([]byte, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".cbz", ".zip":
		zr, err := zip.OpenReader(path)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		for _, f := range zr.File {
			if f.Name == name {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, fmt.Errorf("entry not found: %s", name)
	case ".cbr", ".rar":
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		rr, err := rardecode.NewReader(f)
		if err != nil {
			return nil, err
		}
		for {
			hdr, err := rr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if hdr != nil && hdr.Name == name {
				return io.ReadAll(rr)
			}
		}
		return nil, fmt.Errorf("entry not found: %s", name)
	case ".cb7", ".7z":
		r, err := sevenzip.OpenReader(path)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		for _, f := range r.File {
			if f.Name == name {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, fmt.Errorf("entry not found: %s", name)
	default:
		return nil, fmt.Errorf("unsupported archive %s", ext)
	}
}

func replaceExt(path, newExt string) string {
	ext := filepath.Ext(path)
	if ext == "" {
		return path + newExt
	}
	return strings.TrimSuffix(path, ext) + newExt
}

func isPathSafe(entryName string) bool {
	if entryName == "" || strings.Contains(entryName, "\x00") {
		return false
	}
	sanitized := strings.ReplaceAll(entryName, "\\", "/")
	for _, seg := range strings.Split(sanitized, "/") {
		if seg == ".." {
			return false
		}
	}
	cleaned := filepath.Clean(sanitized)
	if filepath.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}
