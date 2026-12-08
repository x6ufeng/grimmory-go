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
	out, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	defer zw.Close()

	var comicInfoName string
	ext := strings.ToLower(filepath.Ext(srcPath))
	switch ext {
	case ".cbz", ".zip":
		comicInfoName, err = streamZipToZip(srcPath, zw)
	case ".cbr", ".rar":
		comicInfoName, err = streamRarToZip(srcPath, zw)
	case ".cb7", ".7z":
		comicInfoName, err = stream7zToZip(srcPath, zw)
	default:
		return fmt.Errorf("unsupported archive %s", ext)
	}
	if err != nil {
		return err
	}
	if comicInfoName == "" {
		comicInfoName = "ComicInfo.xml"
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

func streamZipToZip(srcPath string, zw *zip.Writer) (string, error) {
	zr, err := zip.OpenReader(srcPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	comicInfoName := ""
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Base(f.Name), "ComicInfo.xml") {
			comicInfoName = f.Name
			continue
		}
		if !isPathSafe(f.Name) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		w, werr := zw.Create(f.Name)
		if werr != nil {
			rc.Close()
			return "", werr
		}
		_, cerr := io.Copy(w, rc)
		rc.Close()
		if cerr != nil {
			return "", cerr
		}
	}
	return comicInfoName, nil
}

func streamRarToZip(srcPath string, zw *zip.Writer) (string, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	rr, err := rardecode.NewReader(f)
	if err != nil {
		return "", err
	}
	comicInfoName := ""
	for {
		hdr, err := rr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if hdr == nil || hdr.IsDir {
			continue
		}
		if strings.EqualFold(filepath.Base(hdr.Name), "ComicInfo.xml") {
			comicInfoName = hdr.Name
			continue
		}
		if !isPathSafe(hdr.Name) {
			continue
		}
		w, err := zw.Create(hdr.Name)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(w, rr); err != nil {
			return "", err
		}
	}
	return comicInfoName, nil
}

func stream7zToZip(srcPath string, zw *zip.Writer) (string, error) {
	r, err := sevenzip.OpenReader(srcPath)
	if err != nil {
		return "", err
	}
	defer r.Close()
	comicInfoName := ""
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Base(f.Name), "ComicInfo.xml") {
			comicInfoName = f.Name
			continue
		}
		if !isPathSafe(f.Name) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		w, werr := zw.Create(f.Name)
		if werr != nil {
			rc.Close()
			return "", werr
		}
		_, cerr := io.Copy(w, rc)
		rc.Close()
		if cerr != nil {
			return "", cerr
		}
	}
	return comicInfoName, nil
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
