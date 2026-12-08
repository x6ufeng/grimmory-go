// Package sidecar writes and reads Grimmory .metadata.json files next to books.
package sidecar

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

// Settings mirrors MetadataPersistenceSettings.sidecarSettings.
type Settings struct {
	Enabled          bool `json:"enabled"`
	WriteOnUpdate    bool `json:"writeOnUpdate"`
	WriteOnScan      bool `json:"writeOnScan"`
	IncludeCoverFile bool `json:"includeCoverFile"`
}

// Document is the on-disk JSON shape (compatible with original Grimmory).
type Document struct {
	Version     string     `json:"version"`
	GeneratedAt time.Time  `json:"generatedAt"`
	GeneratedBy string     `json:"generatedBy"`
	Metadata    *BookMeta  `json:"metadata,omitempty"`
	Cover       *CoverInfo `json:"cover,omitempty"`
}

type BookMeta struct {
	Title         string       `json:"title,omitempty"`
	Subtitle      string       `json:"subtitle,omitempty"`
	Authors       []string     `json:"authors,omitempty"`
	Publisher     string       `json:"publisher,omitempty"`
	PublishedDate *string      `json:"publishedDate,omitempty"`
	Description   string       `json:"description,omitempty"`
	Isbn10        string       `json:"isbn10,omitempty"`
	Isbn13        string       `json:"isbn13,omitempty"`
	Language      string       `json:"language,omitempty"`
	PageCount     *int         `json:"pageCount,omitempty"`
	Categories    []string     `json:"categories,omitempty"`
	Moods         []string     `json:"moods,omitempty"`
	Tags          []string     `json:"tags,omitempty"`
	Series        *Series      `json:"series,omitempty"`
	Identifiers   *Identifiers `json:"identifiers,omitempty"`
	Narrator      string       `json:"narrator,omitempty"`
	Abridged      *bool        `json:"abridged,omitempty"`
	AgeRating     *int         `json:"ageRating,omitempty"`
	ContentRating string       `json:"contentRating,omitempty"`
}

type Series struct {
	Name   string   `json:"name,omitempty"`
	Number *float64 `json:"number,omitempty"`
	Total  *int     `json:"total,omitempty"`
}

type Identifiers struct {
	Asin          string `json:"asin,omitempty"`
	OpenlibraryID string `json:"openlibraryId,omitempty"`
	GoodreadsID   string `json:"goodreadsId,omitempty"`
	GoogleID      string `json:"googleId,omitempty"`
	HardcoverID   string `json:"hardcoverId,omitempty"`
}

type CoverInfo struct {
	Source string `json:"source,omitempty"`
	Path   string `json:"path,omitempty"`
}

// PathFor returns book.metadata.json next to the book file.
func PathFor(bookPath string) string {
	ext := filepath.Ext(bookPath)
	base := strings.TrimSuffix(filepath.Base(bookPath), ext)
	return filepath.Join(filepath.Dir(bookPath), base+".metadata.json")
}

// CoverPathFor returns book.cover.jpg next to the book file.
func CoverPathFor(bookPath string) string {
	ext := filepath.Ext(bookPath)
	base := strings.TrimSuffix(filepath.Base(bookPath), ext)
	return filepath.Join(filepath.Dir(bookPath), base+".cover.jpg")
}

// FromModel builds a sidecar document from BookMetadata.
func FromModel(m model.BookMetadata, coverFileName string) Document {
	bm := &BookMeta{
		Title: m.Title, Subtitle: m.Subtitle, Authors: m.Authors,
		Publisher: m.Publisher, PublishedDate: m.PublishedDate,
		Description: m.Description, Isbn10: m.Isbn10, Isbn13: m.Isbn13,
		Language: m.Language, PageCount: m.PageCount,
		Categories: m.Categories, Moods: m.Moods, Tags: m.Tags,
		Narrator: m.Narrator, Abridged: m.Abridged,
		AgeRating: m.AgeRating, ContentRating: m.ContentRating,
	}
	if m.SeriesName != "" || m.SeriesNumber != nil || m.SeriesTotal != nil {
		bm.Series = &Series{Name: m.SeriesName, Number: m.SeriesNumber, Total: m.SeriesTotal}
	}
	ids := &Identifiers{
		Asin: m.Asin, OpenlibraryID: m.OpenlibraryID, GoodreadsID: m.GoodreadsID,
		GoogleID: m.GoogleID, HardcoverID: m.HardcoverID,
	}
	if ids.Asin != "" || ids.OpenlibraryID != "" || ids.GoodreadsID != "" || ids.GoogleID != "" || ids.HardcoverID != "" {
		bm.Identifiers = ids
	}
	doc := Document{
		Version: "1.0", GeneratedAt: time.Now().UTC(), GeneratedBy: "grimmory",
		Metadata: bm,
	}
	if coverFileName != "" {
		doc.Cover = &CoverInfo{Source: "external", Path: coverFileName}
	}
	return doc
}

// WriteWithCover writes the sidecar JSON and, when includeCover is true and
// coverBytes is non-empty, writes the sibling .cover.jpg atomically.
func WriteWithCover(bookPath string, m model.BookMetadata, coverBytes []byte, includeCover bool) (string, error) {
	coverName := ""
	if includeCover && len(coverBytes) > 0 {
		cp := CoverPathFor(bookPath)
		tmp := cp + ".tmp"
		if err := os.WriteFile(tmp, coverBytes, 0o644); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, cp); err != nil {
			_ = os.Remove(tmp)
			return "", err
		}
		coverName = filepath.Base(cp)
	}
	return Write(bookPath, m, coverName)
}

// ReadCover loads the sibling cover image referenced by doc (or CoverPathFor).
func ReadCover(bookPath string, doc *Document) ([]byte, error) {
	dir := filepath.Dir(bookPath)
	candidates := []string{CoverPathFor(bookPath)}
	if doc != nil && doc.Cover != nil && strings.TrimSpace(doc.Cover.Path) != "" {
		name := filepath.Base(strings.ReplaceAll(doc.Cover.Path, "\\", "/"))
		if name != "" && name != "." && name != ".." {
			candidates = append([]string{filepath.Join(dir, name)}, candidates...)
		}
	}
	for _, p := range candidates {
		b, err := os.ReadFile(p)
		if err == nil && len(b) > 0 {
			return b, nil
		}
	}
	return nil, os.ErrNotExist
}

// Write writes the sidecar JSON atomically next to bookPath.
func Write(bookPath string, m model.BookMetadata, includeCoverName string) (string, error) {
	path := PathFor(bookPath)
	doc := FromModel(m, includeCoverName)
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	// Match original spacing tweak lightly: keep standard indent.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// Read loads a sidecar document if present.
func Read(bookPath string) (*Document, error) {
	path := PathFor(bookPath)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc Document
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// WriteOnUpdateEnabled reports whether settings request sidecar write on metadata update.
func WriteOnUpdateEnabled(s Settings) bool {
	return s.Enabled && s.WriteOnUpdate
}

// ToModel converts a sidecar document into BookMetadata for import.
func ToModel(doc *Document) model.BookMetadata {
	if doc == nil || doc.Metadata == nil {
		return model.BookMetadata{}
	}
	m := doc.Metadata
	out := model.BookMetadata{
		Title: m.Title, Subtitle: m.Subtitle, Authors: m.Authors,
		Publisher: m.Publisher, PublishedDate: m.PublishedDate,
		Description: m.Description, Isbn10: m.Isbn10, Isbn13: m.Isbn13,
		Language: m.Language, PageCount: m.PageCount,
		Categories: m.Categories, Moods: m.Moods, Tags: m.Tags,
		Narrator: m.Narrator, Abridged: m.Abridged,
		AgeRating: m.AgeRating, ContentRating: m.ContentRating,
	}
	if m.Series != nil {
		out.SeriesName = m.Series.Name
		out.SeriesNumber = m.Series.Number
		out.SeriesTotal = m.Series.Total
	}
	if m.Identifiers != nil {
		out.Asin = m.Identifiers.Asin
		out.OpenlibraryID = m.Identifiers.OpenlibraryID
		out.GoodreadsID = m.Identifiers.GoodreadsID
		out.GoogleID = m.Identifiers.GoogleID
		out.HardcoverID = m.Identifiers.HardcoverID
	}
	return out
}
