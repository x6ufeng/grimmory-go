package httpapi

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/audiowrite"
	"github.com/x6ufeng/grimmory-go/internal/cbxwrite"
	"github.com/x6ufeng/grimmory-go/internal/epubwrite"
	"github.com/x6ufeng/grimmory-go/internal/fingerprint"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/pathpattern"
	"github.com/x6ufeng/grimmory-go/internal/pdfwrite"
	"github.com/x6ufeng/grimmory-go/internal/sidecar"
)

type formatPersist struct {
	Enabled         bool
	MaxFileSizeInMb int
}

type metadataPersistence struct {
	Epub              formatPersist
	PDF               formatPersist
	Cbx               formatPersist
	Audiobook         formatPersist
	ConvertCbrCb7ToCbz bool
	MoveFilesToPattern bool
	SidecarSettings   sidecar.Settings
}

func defaultMetadataPersistence() map[string]any {
	format := func() map[string]any {
		return map[string]any{"enabled": false, "maxFileSizeInMb": 250}
	}
	return map[string]any{
		"saveToOriginalFile": map[string]any{
			"epub": format(), "pdf": format(), "cbx": format(), "audiobook": format(),
		},
		"convertCbrCb7ToCbz":        false,
		"moveFilesToLibraryPattern": false,
		"sidecarSettings": map[string]any{
			"enabled": false, "writeOnUpdate": false, "writeOnScan": false, "includeCoverFile": false,
		},
	}
}

func (s *Server) isLocalDisk() bool {
	return strings.ToUpper(strings.TrimSpace(s.Cfg.DiskType)) != "NETWORK"
}

func readFormatPersist(m map[string]any) formatPersist {
	out := formatPersist{MaxFileSizeInMb: 250}
	if m == nil {
		return out
	}
	if v, ok := m["enabled"].(bool); ok {
		out.Enabled = v
	}
	switch v := m["maxFileSizeInMb"].(type) {
	case float64:
		out.MaxFileSizeInMb = int(v)
	case int:
		out.MaxFileSizeInMb = v
	case int64:
		out.MaxFileSizeInMb = int(v)
	}
	if out.MaxFileSizeInMb <= 0 {
		out.MaxFileSizeInMb = 250
	}
	return out
}

func (s *Server) persistenceSettings(ctx context.Context) metadataPersistence {
	out := metadataPersistence{
		Epub:      formatPersist{MaxFileSizeInMb: 250},
		PDF:       formatPersist{MaxFileSizeInMb: 250},
		Cbx:       formatPersist{MaxFileSizeInMb: 250},
		Audiobook: formatPersist{MaxFileSizeInMb: 250},
	}
	settings, err := s.loadAppSettings(ctx)
	if err != nil || settings == nil {
		return out
	}
	raw, _ := settings["metadataPersistenceSettings"].(map[string]any)
	if raw == nil {
		return out
	}
	if sto, ok := raw["saveToOriginalFile"].(map[string]any); ok && sto != nil {
		out.Epub = readFormatPersist(asMap(sto["epub"]))
		out.PDF = readFormatPersist(asMap(sto["pdf"]))
		out.Cbx = readFormatPersist(asMap(sto["cbx"]))
		out.Audiobook = readFormatPersist(asMap(sto["audiobook"]))
	}
	if v, ok := raw["convertCbrCb7ToCbz"].(bool); ok {
		out.ConvertCbrCb7ToCbz = v
	}
	if v, ok := raw["moveFilesToLibraryPattern"].(bool); ok {
		out.MoveFilesToPattern = v
	}
	if sc := asMap(raw["sidecarSettings"]); sc != nil {
		if v, ok := sc["enabled"].(bool); ok {
			out.SidecarSettings.Enabled = v
		}
		if v, ok := sc["writeOnUpdate"].(bool); ok {
			out.SidecarSettings.WriteOnUpdate = v
		}
		if v, ok := sc["writeOnScan"].(bool); ok {
			out.SidecarSettings.WriteOnScan = v
		}
		if v, ok := sc["includeCoverFile"].(bool); ok {
			out.SidecarSettings.IncludeCoverFile = v
		}
	}
	return out
}

func (s *Server) loadCoverJPEG(bookID int64) []byte {
	if s.Layout.DataDir == "" {
		return nil
	}
	for _, p := range []string{s.Layout.CoverPath(bookID), s.Layout.ThumbnailPath(bookID)} {
		b, err := os.ReadFile(p)
		if err == nil && len(b) > 0 {
			return b
		}
	}
	return nil
}

// persistMetadataToDisk writes format-native metadata and/or sidecar JSON when LOCAL and enabled.
// Failures are logged and do not fail the API response (matches original Grimmory).
func (s *Server) persistMetadataToDisk(ctx context.Context, bookID int64, md model.BookMetadata) {
	if !s.isLocalDisk() {
		return
	}
	ps := s.persistenceSettings(ctx)
	f, err := s.Store.GetPrimaryFile(ctx, bookID)
	if err != nil || f == nil || f.FilePath == "" {
		return
	}
	path := f.FilePath
	fi, err := os.Stat(path)
	if err != nil {
		slog.Warn("persist metadata: missing file", "bookId", bookID, "path", path, "err", err)
		return
	}

	ext := strings.ToLower(f.Extension)
	if ext == "" {
		ext = strings.TrimPrefix(strings.ToLower(filepathExt(path)), ".")
	}
	bookType := strings.ToUpper(f.BookType)
	if bookType == "" {
		bookType = strings.ToUpper(ext)
	}
	pub := ""
	if md.PublishedDate != nil {
		pub = *md.PublishedDate
	}
	wroteNative := false

	if (bookType == "EPUB" || ext == "epub") &&
		epubwrite.ShouldWrite(ps.Epub.Enabled, ps.Epub.MaxFileSizeInMb, fi.Size()) {
		s.suppressWatchPath(path)
		cover := s.loadCoverJPEG(bookID)
		err := epubwrite.UpdateFile(path, epubwrite.Metadata{
			Title: md.Title, Subtitle: md.Subtitle, Description: md.Description,
			Publisher: md.Publisher, PublishedDate: pub, Language: md.Language,
			Authors: md.Authors, Categories: md.Categories,
			SeriesName: md.SeriesName, SeriesNumber: md.SeriesNumber,
			ISBN13: md.Isbn13, ISBN10: md.Isbn10, Asin: md.Asin,
			GoogleID: md.GoogleID, OpenLibraryID: md.OpenlibraryID,
			GoodreadsID: md.GoodreadsID, HardcoverID: md.HardcoverID,
			ExternalURL: md.ExternalURL, CoverJPEG: cover,
		})
		if err != nil {
			slog.Warn("epub metadata write failed", "bookId", bookID, "err", err)
		} else {
			wroteNative = true
		}
	}

	if (bookType == "PDF" || ext == "pdf") &&
		pdfwrite.ShouldWrite(ps.PDF.Enabled, ps.PDF.MaxFileSizeInMb, fi.Size()) {
		s.suppressWatchPath(path)
		err := pdfwrite.UpdateFile(path, pdfwrite.Metadata{
			Title: md.Title, Authors: md.Authors, Publisher: md.Publisher,
			PublishedDate: pub, Categories: md.Categories, Tags: md.Tags, Moods: md.Moods,
			Description: md.Description, Language: md.Language,
			SeriesName: md.SeriesName, SeriesNumber: md.SeriesNumber, SeriesTotal: md.SeriesTotal,
			Subtitle: md.Subtitle, ISBN13: md.Isbn13, ISBN10: md.Isbn10, Asin: md.Asin,
			GoogleID: md.GoogleID, OpenLibraryID: md.OpenlibraryID, GoodreadsID: md.GoodreadsID,
			HardcoverID: md.HardcoverID, PageCount: md.PageCount,
		})
		if err != nil {
			slog.Warn("pdf metadata write failed", "bookId", bookID, "err", err)
		} else {
			wroteNative = true
		}
	}

	if (bookType == "CBX" || isCBXExt(ext)) &&
		cbxwrite.ShouldWrite(ps.Cbx.Enabled, ps.Cbx.MaxFileSizeInMb, fi.Size()) {
		s.suppressWatchPath(path, strings.TrimSuffix(path, filepath.Ext(path))+".cbz")
		newPath, err := cbxwrite.UpdateFileMaybeConvert(path, cbxwrite.Metadata{
			Title: md.Title, SeriesName: md.SeriesName, SeriesNumber: md.SeriesNumber,
			SeriesTotal: md.SeriesTotal, Description: md.Description, Publisher: md.Publisher,
			PublishedDate: pub, Language: md.Language, Authors: md.Authors,
			Categories: md.Categories, Tags: md.Tags, PageCount: md.PageCount,
			ExternalURL: md.ExternalURL, ISBN13: md.Isbn13, ISBN10: md.Isbn10,
		}, ps.ConvertCbrCb7ToCbz)
		if err != nil {
			slog.Warn("cbx metadata write failed", "bookId", bookID, "err", err)
		} else {
			wroteNative = true
			if newPath != path {
				path = newPath
				ext = strings.TrimPrefix(strings.ToLower(filepath.Ext(newPath)), ".")
				_ = s.Store.UpdateFileLocation(ctx, f.ID, newPath, filepath.Base(newPath), f.FileSubPath, ext)
				f.FilePath = newPath
				f.FileName = filepath.Base(newPath)
				f.Extension = ext
			}
		}
	}

	if (bookType == "AUDIOBOOK" || isAudioExt(ext) || fi.IsDir()) &&
		audiowrite.ShouldWrite(ps.Audiobook.Enabled, ps.Audiobook.MaxFileSizeInMb, fi.Size()) {
		cover := s.loadCoverJPEG(bookID)
		err := audiowrite.UpdatePath(path, audiowrite.Metadata{
			Title: md.Title, Authors: md.Authors, Narrator: md.Narrator,
			Description: md.Description, Publisher: md.Publisher, Language: md.Language,
			SeriesName: md.SeriesName, ISBN13: md.Isbn13, CoverJPEG: cover,
		})
		if err != nil {
			slog.Warn("audiobook metadata write failed", "bookId", bookID, "err", err)
		} else {
			wroteNative = true
		}
	}

	if wroteNative {
		if hash, herr := fingerprint.File(path); herr == nil {
			_ = s.Store.UpdateFileHash(ctx, f.ID, hash)
		}
	}

	if sidecar.WriteOnUpdateEnabled(ps.SidecarSettings) {
		var coverBytes []byte
		if ps.SidecarSettings.IncludeCoverFile {
			coverBytes = s.loadCoverJPEG(bookID)
		}
		if _, err := sidecar.WriteWithCover(path, md, coverBytes, ps.SidecarSettings.IncludeCoverFile); err != nil {
			slog.Warn("sidecar write failed", "bookId", bookID, "err", err)
		}
	}

	if ps.MoveFilesToPattern {
		if err := s.moveBookToLibraryPattern(ctx, bookID, md); err != nil {
			slog.Warn("move to library pattern failed", "bookId", bookID, "err", err)
		}
	}
}

func (s *Server) moveBookToLibraryPattern(ctx context.Context, bookID int64, md model.BookMetadata) error {
	book, err := s.Store.GetBook(ctx, bookID, 0)
	if err != nil || book == nil {
		return err
	}
	f, err := s.Store.GetPrimaryFile(ctx, bookID)
	if err != nil || f == nil || f.FilePath == "" {
		return err
	}
	if book.LibraryID == 0 {
		return nil
	}
	lib, err := s.Store.GetLibrary(ctx, book.LibraryID)
	if err != nil || lib == nil {
		return err
	}
	pattern := strings.TrimSpace(lib.FileNamingPattern)
	if pattern == "" {
		if settings, err := s.loadAppSettings(ctx); err == nil {
			if up, ok := settings["uploadPattern"].(string); ok {
				pattern = up
			}
		}
	}
	if strings.TrimSpace(pattern) == "" {
		pattern = "{currentFilename}"
	}
	pub := ""
	if md.PublishedDate != nil {
		pub = *md.PublishedDate
	}
	rel := pathpattern.Resolve(pattern, pathpattern.Input{
		Title: md.Title, Subtitle: md.Subtitle, Authors: md.Authors,
		SeriesName: md.SeriesName, SeriesNumber: md.SeriesNumber,
		PublishedDate: pub, Language: md.Language, Publisher: md.Publisher,
		ISBN13: md.Isbn13, ISBN10: md.Isbn10, CurrentFilename: f.FileName,
		FolderBased: f.FolderBased,
	})
	libRoot := ""
	if book.LibraryPath != nil && book.LibraryPath.Path != "" {
		libRoot = book.LibraryPath.Path
	} else if len(lib.Paths) > 0 {
		libRoot = lib.Paths[0].Path
	}
	if libRoot == "" {
		return nil
	}
	target, err := pathpattern.SafeJoin(libRoot, rel)
	if err != nil {
		return err
	}
	src := f.FilePath
	if filepath.Clean(src) == filepath.Clean(target) {
		return nil
	}
	s.suppressWatchPath(src, target)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, target); err != nil {
		// Cross-device fallback.
		if copyErr := copyFileBytes(src, target); copyErr != nil {
			return err
		}
		_ = os.Remove(src)
	}
	sub := rel
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		sub = rel[:i]
	} else {
		sub = ""
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(target)), ".")
	if err := s.Store.UpdateFileLocation(ctx, f.ID, target, filepath.Base(target), sub, ext); err != nil {
		return err
	}
	if hash, herr := fingerprint.File(target); herr == nil {
		_ = s.Store.UpdateFileHash(ctx, f.ID, hash)
	}
	return nil
}

func copyFileBytes(src, dst string) error {
	in, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, in, 0o644)
}

func isCBXExt(ext string) bool {
	switch ext {
	case "cbz", "cbr", "cb7", "cbt", "cbx":
		return true
	}
	return false
}

func isAudioExt(ext string) bool {
	switch ext {
	case "mp3", "m4b", "m4a", "flac", "ogg", "opus", "aac", "wma", "mp4":
		return true
	}
	return false
}

func filepathExt(p string) string {
	i := strings.LastIndex(p, ".")
	if i < 0 {
		return ""
	}
	return p[i:]
}

func filepathBase(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
