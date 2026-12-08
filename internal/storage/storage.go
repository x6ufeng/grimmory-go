package storage

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Layout matches upstream FileService:
//
//	{data}/images/{bookId}/cover.jpg
//	{data}/images/{bookId}/thumbnail.jpg
//	{data}/images/{bookId}/audiobook-cover.jpg
//	{data}/author-images/{authorId}/photo.jpg
type Layout struct {
	DataDir     string
	BookdropDir string
}

func (l Layout) ImagesDir(bookID int64) string {
	return filepath.Join(l.DataDir, "images", fmt.Sprintf("%d", bookID))
}

func (l Layout) CoverPath(bookID int64) string {
	return filepath.Join(l.ImagesDir(bookID), "cover.jpg")
}

func (l Layout) BackupCoverPath(bookID int64) string {
	return filepath.Join(l.ImagesDir(bookID), "backup.jpg")
}

func (l Layout) ThumbnailPath(bookID int64) string {
	return filepath.Join(l.ImagesDir(bookID), "thumbnail.jpg")
}

func (l Layout) AudiobookCoverPath(bookID int64) string {
	return filepath.Join(l.ImagesDir(bookID), "audiobook-cover.jpg")
}

func (l Layout) AuthorDir(authorID int64) string {
	return filepath.Join(l.DataDir, "author-images", fmt.Sprintf("%d", authorID))
}

func (l Layout) AuthorPhotoPath(authorID int64) string {
	return filepath.Join(l.AuthorDir(authorID), "photo.jpg")
}

func (l Layout) AuthorThumbnailPath(authorID int64) string {
	return filepath.Join(l.AuthorDir(authorID), "thumbnail.jpg")
}

func (l Layout) Ensure() error {
	for _, d := range []string{l.DataDir, filepath.Join(l.DataDir, "images"), filepath.Join(l.DataDir, "author-images"), l.BookdropDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// SaveCover writes a JPEG cover (max 1000x1500) and a thumbnail (max 250x350). Returns a short hash.
func (l Layout) SaveCover(bookID int64, r io.Reader) (hash string, err error) {
	data, err := io.ReadAll(io.LimitReader(r, 20<<20))
	if err != nil {
		return "", err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("invalid image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 64_000_000 {
		return "", fmt.Errorf("image dimensions out of bounds: %dx%d", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("invalid image: %w", err)
	}
	if err := os.MkdirAll(l.ImagesDir(bookID), 0o755); err != nil {
		return "", err
	}
	coverPath := l.CoverPath(bookID)
	backupPath := l.BackupCoverPath(bookID)
	if _, statErr := os.Stat(coverPath); statErr == nil {
		if _, bErr := os.Stat(backupPath); os.IsNotExist(bErr) {
			if existing, rErr := os.ReadFile(coverPath); rErr == nil && len(existing) > 0 {
				_ = os.WriteFile(backupPath, existing, 0o644)
			}
		}
	}
	coverImg := resizeFit(img, 1000, 1500)
	if err := writeJPEG(coverPath, coverImg, 90); err != nil {
		return "", err
	}
	thumb := resizeFit(img, 250, 350)
	if err := writeJPEG(l.ThumbnailPath(bookID), thumb, 80); err != nil {
		return "", err
	}
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:10]), nil
}

func (l Layout) HasCover(bookID int64) bool {
	_, err := os.Stat(l.CoverPath(bookID))
	return err == nil
}

func writeJPEG(path string, img image.Image, quality int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return jpeg.Encode(f, img, &jpeg.Options{Quality: quality})
}

func resizeFit(src image.Image, maxW, maxH int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	scale := float64(maxW) / float64(w)
	if s := float64(maxH) / float64(h); s < scale {
		scale = s
	}
	if scale >= 1 {
		return src
	}
	nw, nh := int(float64(w)*scale+0.5), int(float64(h)*scale+0.5)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

func IsBookExtension(ext string) bool {
	switch strings.ToLower(strings.TrimPrefix(ext, ".")) {
	case "epub", "mobi", "azw", "azw3", "fb2", "fbz", "pdf", "cbz", "cbr", "cb7", "m4b", "m4a", "mp3", "opus":
		return true
	default:
		return false
	}
}

func BookTypeFromExt(ext string) string {
	switch strings.ToLower(strings.TrimPrefix(ext, ".")) {
	case "epub":
		return "EPUB"
	case "pdf":
		return "PDF"
	case "cbz", "cbr", "cb7":
		return "CBX"
	case "mobi":
		return "MOBI"
	case "azw", "azw3":
		return "AZW3"
	case "fb2", "fbz":
		return "FB2"
	case "m4b", "m4a", "mp3", "opus":
		return "AUDIOBOOK"
	default:
		return strings.ToUpper(strings.TrimPrefix(ext, "."))
	}
}

func SupportedExtensions() []string {
	return []string{".epub", ".mobi", ".azw", ".azw3", ".fb2", ".fbz", ".pdf", ".cbz", ".cbr", ".cb7", ".m4b", ".m4a", ".mp3", ".opus"}
}
