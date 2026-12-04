// Package audiowrite persists tags into audiobook files and folder covers.
// MP3 uses id3v2; M4B/M4A/FLAC/OGG use audiometa (same formats jaudiotagger
// covers in the original). Failures restore from .bak.
package audiowrite

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bogem/id3v2/v2"
	"github.com/gcottom/audiometa"
)

// Metadata is the subset written into audio tags / folder cover.
type Metadata struct {
	Title       string
	Authors     []string
	Narrator    string
	Description string
	Publisher   string
	Language    string
	SeriesName  string
	ISBN13      string
	CoverJPEG   []byte // optional embedded / folder cover
}

// ShouldWrite mirrors other format writers' size gate.
func ShouldWrite(enabled bool, maxMB int, fileSizeBytes int64) bool {
	if !enabled {
		return false
	}
	if maxMB <= 0 {
		maxMB = 250
	}
	return fileSizeBytes/(1024*1024) <= int64(maxMB)
}

// UpdatePath writes tags for a single audio file or cover.jpg into a folder.
func UpdatePath(path string, md Metadata) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return writeFolderCover(path, md.CoverJPEG)
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".mp3":
		return updateMP3(path, md)
	case ".m4b", ".m4a", ".mp4", ".flac", ".ogg", ".opus":
		return updateViaAudiometa(path, md)
	default:
		if len(md.CoverJPEG) > 0 {
			dir := filepath.Dir(path)
			return writeFolderCover(dir, md.CoverJPEG)
		}
		return fmt.Errorf("audiobook tag write unsupported for %s; use sidecar", ext)
	}
}

func updateMP3(path string, md Metadata) error {
	backup := path + ".bak"
	if err := copyFile(path, backup); err != nil {
		return fmt.Errorf("backup mp3: %w", err)
	}
	tag, err := id3v2.Open(path, id3v2.Options{Parse: true})
	if err != nil {
		_ = os.Remove(backup)
		return err
	}
	defer tag.Close()

	if md.Title != "" {
		tag.SetTitle(md.Title)
		tag.SetAlbum(md.Title)
	}
	if len(md.Authors) > 0 {
		a := strings.Join(md.Authors, "; ")
		tag.SetArtist(a)
		tag.AddTextFrame(tag.CommonID("TPE2"), tag.DefaultEncoding(), a)
	}
	if md.Narrator != "" {
		tag.AddTextFrame(tag.CommonID("TCOM"), tag.DefaultEncoding(), md.Narrator)
	}
	if md.Description != "" {
		tag.AddCommentFrame(id3v2.CommentFrame{
			Encoding:    tag.DefaultEncoding(),
			Language:    "eng",
			Description: "",
			Text:        md.Description,
		})
	}
	if md.Publisher != "" {
		tag.AddTextFrame(tag.CommonID("TPUB"), tag.DefaultEncoding(), md.Publisher)
	}
	if md.SeriesName != "" {
		tag.AddTextFrame("TXXX", tag.DefaultEncoding(), "SERIES:"+md.SeriesName)
	}
	if md.ISBN13 != "" {
		tag.AddFrame(tag.CommonID("TSRC"), id3v2.TextFrame{Encoding: tag.DefaultEncoding(), Text: md.ISBN13})
	}
	if len(md.CoverJPEG) > 0 {
		pic := id3v2.PictureFrame{
			Encoding:    tag.DefaultEncoding(),
			MimeType:    "image/jpeg",
			PictureType: id3v2.PTFrontCover,
			Description: "Cover",
			Picture:     md.CoverJPEG,
		}
		tag.AddAttachedPicture(pic)
	}
	if err := tag.Save(); err != nil {
		_ = tag.Close()
		_ = copyFile(backup, path)
		_ = os.Remove(backup)
		return err
	}
	_ = os.Remove(backup)
	return nil
}

func updateViaAudiometa(path string, md Metadata) error {
	backup := path + ".bak"
	if err := copyFile(path, backup); err != nil {
		return fmt.Errorf("backup audio: %w", err)
	}
	tag, err := audiometa.OpenTag(path)
	if err != nil {
		_ = os.Remove(backup)
		// Fall back to folder cover only when the container cannot be parsed.
		if len(md.CoverJPEG) > 0 {
			if cerr := writeFolderCover(filepath.Dir(path), md.CoverJPEG); cerr == nil {
				return fmt.Errorf("native tags unavailable for %s (%v); wrote folder cover", filepath.Ext(path), err)
			}
		}
		return err
	}
	if md.Title != "" {
		tag.SetTitle(md.Title)
		tag.SetAlbum(md.Title)
	}
	if len(md.Authors) > 0 {
		a := strings.Join(md.Authors, "; ")
		tag.SetArtist(a)
		tag.SetAlbumArtist(a)
	}
	if md.Narrator != "" {
		tag.SetComposer(md.Narrator)
	}
	if md.Description != "" {
		tag.SetComments(md.Description)
	}
	if md.Publisher != "" {
		tag.SetPublisher(md.Publisher)
	}
	if md.Language != "" {
		tag.SetLanguage(md.Language)
	}
	if len(md.CoverJPEG) > 0 {
		_ = tag.SetAlbumArtFromByteArray(md.CoverJPEG)
	}
	if err := tag.Save(); err != nil {
		_ = copyFile(backup, path)
		_ = os.Remove(backup)
		return err
	}
	_ = os.Remove(backup)
	// Also drop a sibling folder cover for players that ignore embedded art.
	if len(md.CoverJPEG) > 0 {
		_ = writeFolderCover(filepath.Dir(path), md.CoverJPEG)
	}
	return nil
}

func writeFolderCover(dir string, jpegBytes []byte) error {
	if len(jpegBytes) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "cover.jpg"), jpegBytes, 0o644)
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
