// Package metaapply merges incoming BookMetadata onto the current row using
// clearFlags, replaceMode, merge* flags, and field locks — matching the
// original Grimmory BookMetadataUpdater contracts the UI already sends.
package metaapply

import (
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

// ReplaceMode matches org.booklore.model.enums.MetadataReplaceMode.
type ReplaceMode string

const (
	ReplaceAll          ReplaceMode = "REPLACE_ALL"
	ReplaceMissing      ReplaceMode = "REPLACE_MISSING"
	ReplaceWhenProvided ReplaceMode = "REPLACE_WHEN_PROVIDED"
)

// ClearFlags mirrors MetadataClearFlags boolean fields the UI may set.
type ClearFlags struct {
	Title, Subtitle, Publisher, PublishedDate, Description bool
	SeriesName, SeriesNumber, SeriesTotal                  bool
	Isbn13, Isbn10, OpenlibraryID, Asin, GoodreadsID       bool
	ComicvineID, HardcoverID, HardcoverBookID              bool
	GoogleID, PageCount, Language                          bool
	AmazonRating, AmazonReviews                            bool
	GoodreadsRating, GoodreadsReviews                     bool
	HardcoverRating, HardcoverReviews                      bool
	DoubanID, DoubanRating, DoubanReviews                  bool
	LubimyczytacID, LubimyczytacRating                     bool
	RanobedbID, RanobedbRating                             bool
	AudibleID, AudibleRating, AudibleReviews               bool
	ApplebooksID, ApplebooksRating, ApplebooksReviews      bool
	Authors, Categories, Moods, Tags                       bool
	Narrator, Abridged, Cover, AudiobookCover, Reviews     bool
	AgeRating, ContentRating                               bool
}

// Options are query/body controls from PUT .../metadata.
type Options struct {
	Clear            ClearFlags
	ReplaceMode      ReplaceMode // empty => treat like "set when provided" (null mode in Java)
	MergeCategories  bool
	MergeMoods       bool
	MergeTags        bool
	MergeAuthors     bool // Java passes mergeCategories into authors path historically; we honor explicit merge for authors when true
}

// Locks are the locked_* columns; true means do not change that field.
type Locks struct {
	Title, Subtitle, Publisher, PublishedDate, Description bool
	SeriesName, SeriesNumber, SeriesTotal                  bool
	Isbn13, Isbn10, Authors, Categories, Tags, Cover       bool
	Language, PageCount, Moods                             bool
	Narrator                                               bool
}

// Apply returns the metadata that should be persisted.
func Apply(current, incoming model.BookMetadata, locks Locks, opt Options) model.BookMetadata {
	out := current
	out.BookID = current.BookID
	if incoming.BookID != 0 {
		out.BookID = incoming.BookID
	}

	setStr := func(locked, clear bool, cur *string, neu string) {
		if locked {
			return
		}
		if clear {
			*cur = ""
			return
		}
		applyString(cur, neu, opt.ReplaceMode)
	}
	setStrPtr := func(locked, clear bool, cur **string, neu *string) {
		if locked {
			return
		}
		if clear {
			*cur = nil
			return
		}
		applyStringPtr(cur, neu, opt.ReplaceMode)
	}
	setFloat := func(locked, clear bool, cur **float64, neu *float64) {
		if locked {
			return
		}
		if clear {
			*cur = nil
			return
		}
		applyFloat(cur, neu, opt.ReplaceMode)
	}
	setInt := func(locked, clear bool, cur **int, neu *int) {
		if locked {
			return
		}
		if clear {
			*cur = nil
			return
		}
		applyInt(cur, neu, opt.ReplaceMode)
	}

	setStr(locks.Title, opt.Clear.Title, &out.Title, incoming.Title)
	setStr(locks.Subtitle, opt.Clear.Subtitle, &out.Subtitle, incoming.Subtitle)
	setStr(locks.Publisher, opt.Clear.Publisher, &out.Publisher, incoming.Publisher)
	setStrPtr(locks.PublishedDate, opt.Clear.PublishedDate, &out.PublishedDate, incoming.PublishedDate)
	setStr(locks.Description, opt.Clear.Description, &out.Description, incoming.Description)
	setStr(locks.SeriesName, opt.Clear.SeriesName, &out.SeriesName, incoming.SeriesName)
	setFloat(locks.SeriesNumber, opt.Clear.SeriesNumber, &out.SeriesNumber, incoming.SeriesNumber)
	setInt(locks.SeriesTotal, opt.Clear.SeriesTotal, &out.SeriesTotal, incoming.SeriesTotal)
	setStr(locks.Isbn13, opt.Clear.Isbn13, &out.Isbn13, incoming.Isbn13)
	setStr(locks.Isbn10, opt.Clear.Isbn10, &out.Isbn10, incoming.Isbn10)
	setStr(locks.Language, opt.Clear.Language, &out.Language, incoming.Language)
	setStr(false, opt.Clear.OpenlibraryID, &out.OpenlibraryID, incoming.OpenlibraryID)
	setStr(false, opt.Clear.Asin, &out.Asin, incoming.Asin)
	setStr(false, opt.Clear.GoodreadsID, &out.GoodreadsID, incoming.GoodreadsID)
	setStr(false, opt.Clear.ComicvineID, &out.ComicvineID, incoming.ComicvineID)
	setStr(false, opt.Clear.GoogleID, &out.GoogleID, incoming.GoogleID)
	setStr(false, opt.Clear.HardcoverID, &out.HardcoverID, incoming.HardcoverID)
	setStr(false, opt.Clear.HardcoverBookID, &out.HardcoverBookID, incoming.HardcoverBookID)
	setStr(false, opt.Clear.DoubanID, &out.DoubanID, incoming.DoubanID)
	setStr(false, opt.Clear.LubimyczytacID, &out.LubimyczytacID, incoming.LubimyczytacID)
	setStr(false, opt.Clear.RanobedbID, &out.RanobedbID, incoming.RanobedbID)
	setStr(false, opt.Clear.AudibleID, &out.AudibleID, incoming.AudibleID)
	setStr(false, opt.Clear.ApplebooksID, &out.ApplebooksID, incoming.ApplebooksID)
	setInt(locks.PageCount, opt.Clear.PageCount, &out.PageCount, incoming.PageCount)
	setStr(false, opt.Clear.Narrator, &out.Narrator, incoming.Narrator)
	setStr(false, opt.Clear.ContentRating, &out.ContentRating, incoming.ContentRating)
	if !locks.Narrator && opt.Clear.Abridged {
		out.Abridged = nil
	} else if incoming.Abridged != nil && !locks.Narrator {
		applyBool(&out.Abridged, incoming.Abridged, opt.ReplaceMode)
	}
	setInt(false, opt.Clear.AgeRating, &out.AgeRating, incoming.AgeRating)
	if incoming.ExternalURL != "" {
		applyString(&out.ExternalURL, incoming.ExternalURL, opt.ReplaceMode)
	}
	setFloat(false, opt.Clear.AmazonRating, &out.AmazonRating, incoming.AmazonRating)
	setInt(false, opt.Clear.AmazonReviews, &out.AmazonReviews, incoming.AmazonReviews)
	setFloat(false, opt.Clear.GoodreadsRating, &out.GoodreadsRating, incoming.GoodreadsRating)
	setInt(false, opt.Clear.GoodreadsReviews, &out.GoodreadsReviews, incoming.GoodreadsReviews)
	setFloat(false, opt.Clear.HardcoverRating, &out.HardcoverRating, incoming.HardcoverRating)
	setInt(false, opt.Clear.HardcoverReviews, &out.HardcoverReviews, incoming.HardcoverReviews)
	setFloat(false, opt.Clear.DoubanRating, &out.DoubanRating, incoming.DoubanRating)
	setInt(false, opt.Clear.DoubanReviews, &out.DoubanReviews, incoming.DoubanReviews)
	setFloat(false, opt.Clear.LubimyczytacRating, &out.LubimyczytacRate, incoming.LubimyczytacRate)
	setFloat(false, opt.Clear.RanobedbRating, &out.RanobedbRating, incoming.RanobedbRating)
	setFloat(false, opt.Clear.AudibleRating, &out.AudibleRating, incoming.AudibleRating)
	setInt(false, opt.Clear.AudibleReviews, &out.AudibleReviews, incoming.AudibleReviews)
	setFloat(false, opt.Clear.ApplebooksRating, &out.ApplebooksRating, incoming.ApplebooksRating)
	setInt(false, opt.Clear.ApplebooksReviews, &out.ApplebooksRvw, incoming.ApplebooksRvw)
	if opt.Clear.AudiobookCover {
		out.AudioCoverUpdOn = nil
	}
	if opt.Clear.Reviews {
		out.BookReviews = nil
	}
	if incoming.ThumbnailURL != "" {
		out.ThumbnailURL = incoming.ThumbnailURL
	}

	out.Authors = mergeList(out.Authors, incoming.Authors, locks.Authors, opt.Clear.Authors, opt.MergeAuthors || opt.MergeCategories, opt.ReplaceMode)
	out.Categories = mergeList(out.Categories, incoming.Categories, locks.Categories, opt.Clear.Categories, opt.MergeCategories, opt.ReplaceMode)
	out.Moods = mergeList(out.Moods, incoming.Moods, locks.Moods, opt.Clear.Moods, opt.MergeMoods, opt.ReplaceMode)
	out.Tags = mergeList(out.Tags, incoming.Tags, locks.Tags, opt.Clear.Tags, opt.MergeTags, opt.ReplaceMode)

	// Propagate lock toggles when incoming sets them.
	if incoming.TitleLocked != nil {
		out.TitleLocked = incoming.TitleLocked
	}
	if incoming.AuthorsLocked != nil {
		out.AuthorsLocked = incoming.AuthorsLocked
	}
	if incoming.CategoriesLocked != nil {
		out.CategoriesLocked = incoming.CategoriesLocked
	}
	if incoming.TagsLocked != nil {
		out.TagsLocked = incoming.TagsLocked
	}
	if incoming.CoverLocked != nil {
		out.CoverLocked = incoming.CoverLocked
	}
	return out
}

func mergeList(cur, neu []string, locked, clear, merge bool, mode ReplaceMode) []string {
	if locked {
		return cur
	}
	if clear {
		return []string{}
	}
	if neu == nil {
		// Distinguish omitted vs empty: JSON null/absent leaves current;
		// empty slice with REPLACE_ALL clears. Callers pass nil when omitted.
		return cur
	}
	clean := make([]string, 0, len(neu))
	seen := map[string]bool{}
	for _, n := range neu {
		n = strings.TrimSpace(n)
		if n == "" || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		clean = append(clean, n)
	}
	switch mode {
	case ReplaceAll:
		return clean
	case ReplaceMissing:
		if len(cur) == 0 {
			return clean
		}
		return cur
	case ReplaceWhenProvided:
		if len(clean) == 0 {
			return cur
		}
		if merge {
			return union(cur, clean)
		}
		return clean
	default:
		// Java null mode: an empty incoming list leaves the current value
		// untouched (no clearing); otherwise replace or merge.
		if len(clean) == 0 {
			return cur
		}
		if merge {
			return union(cur, clean)
		}
		return clean
	}
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(a)+len(b))
	for _, x := range append(append([]string{}, a...), b...) {
		k := strings.ToLower(strings.TrimSpace(x))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, strings.TrimSpace(x))
	}
	return out
}

func applyString(cur *string, neu string, mode ReplaceMode) {
	switch mode {
	case ReplaceAll:
		*cur = neu
	case ReplaceMissing:
		if strings.TrimSpace(*cur) == "" && neu != "" {
			*cur = neu
		}
	case ReplaceWhenProvided:
		if strings.TrimSpace(neu) != "" {
			*cur = neu
		}
	default:
		if neu != "" {
			*cur = neu
		}
	}
}

func applyStringPtr(cur **string, neu *string, mode ReplaceMode) {
	switch mode {
	case ReplaceAll:
		*cur = neu
	case ReplaceMissing:
		if *cur == nil || strings.TrimSpace(**cur) == "" {
			if neu != nil {
				*cur = neu
			}
		}
	case ReplaceWhenProvided:
		if neu != nil && strings.TrimSpace(*neu) != "" {
			*cur = neu
		}
	default:
		if neu != nil {
			*cur = neu
		}
	}
}

func applyFloat(cur **float64, neu *float64, mode ReplaceMode) {
	switch mode {
	case ReplaceAll:
		*cur = neu
	case ReplaceMissing:
		if *cur == nil && neu != nil {
			*cur = neu
		}
	case ReplaceWhenProvided:
		if neu != nil {
			*cur = neu
		}
	default:
		if neu != nil {
			*cur = neu
		}
	}
}

func applyInt(cur **int, neu *int, mode ReplaceMode) {
	switch mode {
	case ReplaceAll:
		*cur = neu
	case ReplaceMissing:
		if *cur == nil && neu != nil {
			*cur = neu
		}
	case ReplaceWhenProvided:
		if neu != nil {
			*cur = neu
		}
	default:
		if neu != nil {
			*cur = neu
		}
	}
}

func applyBool(cur **bool, neu *bool, mode ReplaceMode) {
	switch mode {
	case ReplaceAll:
		*cur = neu
	case ReplaceMissing:
		if *cur == nil && neu != nil {
			*cur = neu
		}
	case ReplaceWhenProvided:
		if neu != nil {
			*cur = neu
		}
	default:
		if neu != nil {
			*cur = neu
		}
	}
}

// ParseClearFlags reads a map[string]any clearFlags object from JSON.
func ParseClearFlags(m map[string]any) ClearFlags {
	var c ClearFlags
	if m == nil {
		return c
	}
	flag := func(key string) bool {
		v, ok := m[key].(bool)
		return ok && v
	}
	c.Title = flag("title")
	c.Subtitle = flag("subtitle")
	c.Publisher = flag("publisher")
	c.PublishedDate = flag("publishedDate")
	c.Description = flag("description")
	c.SeriesName = flag("seriesName")
	c.SeriesNumber = flag("seriesNumber")
	c.SeriesTotal = flag("seriesTotal")
	c.Isbn13 = flag("isbn13")
	c.Isbn10 = flag("isbn10")
	c.OpenlibraryID = flag("openlibraryId")
	c.Asin = flag("asin")
	c.GoodreadsID = flag("goodreadsId")
	c.ComicvineID = flag("comicvineId")
	c.GoogleID = flag("googleId")
	c.HardcoverID = flag("hardcoverId")
	c.HardcoverBookID = flag("hardcoverBookId")
	c.PageCount = flag("pageCount")
	c.Language = flag("language")
	c.AmazonRating = flag("amazonRating")
	c.AmazonReviews = flag("amazonReviewCount")
	c.GoodreadsRating = flag("goodreadsRating")
	c.GoodreadsReviews = flag("goodreadsReviewCount")
	c.HardcoverRating = flag("hardcoverRating")
	c.HardcoverReviews = flag("hardcoverReviewCount")
	c.DoubanID = flag("doubanId")
	c.DoubanRating = flag("doubanRating")
	c.DoubanReviews = flag("doubanReviewCount")
	c.LubimyczytacID = flag("lubimyczytacId")
	c.LubimyczytacRating = flag("lubimyczytacRating")
	c.RanobedbID = flag("ranobedbId")
	c.RanobedbRating = flag("ranobedbRating")
	c.AudibleID = flag("audibleId")
	c.AudibleRating = flag("audibleRating")
	c.AudibleReviews = flag("audibleReviewCount")
	c.ApplebooksID = flag("applebooksId")
	c.ApplebooksRating = flag("applebooksRating")
	c.ApplebooksReviews = flag("applebooksReviewCount")
	c.Authors = flag("authors")
	c.Categories = flag("categories")
	c.Moods = flag("moods")
	c.Tags = flag("tags")
	c.Narrator = flag("narrator")
	c.Abridged = flag("abridged")
	c.Cover = flag("cover")
	c.AudiobookCover = flag("audiobookCover")
	c.Reviews = flag("reviews")
	c.AgeRating = flag("ageRating")
	c.ContentRating = flag("contentRating")
	return c
}

func ParseReplaceMode(s string) ReplaceMode {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "REPLACE_ALL":
		return ReplaceAll
	case "REPLACE_MISSING":
		return ReplaceMissing
	case "REPLACE_WHEN_PROVIDED":
		return ReplaceWhenProvided
	default:
		return ""
	}
}
