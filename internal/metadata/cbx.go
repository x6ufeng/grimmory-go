package metadata

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

// comicInfo mirrors the ComicInfo.xml schema used by CBX comics.
type comicInfo struct {
	XMLName         xml.Name `xml:"ComicInfo"`
	Title           string   `xml:"Title"`
	Series          string   `xml:"Series"`
	Number          string   `xml:"Number"`
	Count           string   `xml:"Count"`
	Summary         string   `xml:"Summary"`
	Writer          string   `xml:"Writer"`
	Penciller       string   `xml:"Penciller"`
	Publisher       string   `xml:"Publisher"`
	Genre           string   `xml:"Genre"`
	Tags            string   `xml:"Tags"`
	Year            string   `xml:"Year"`
	Month           string   `xml:"Month"`
	Day             string   `xml:"Day"`
	PageCount       string   `xml:"PageCount"`
	LanguageISO     string   `xml:"LanguageISO"`
	AgeRating       string   `xml:"AgeRating"`
	CommunityRating string   `xml:"CommunityRating"`
	AlternateSeries string   `xml:"AlternateSeries"`
	StoryArc        string   `xml:"StoryArc"`
	SeriesGroup     string   `xml:"SeriesGroup"`
	Web             string   `xml:"Web"`
	GTIN            string   `xml:"GTIN"`
}

func parseCBX(filePath string) (Info, error) {
	ext := strings.ToLower(path.Ext(filePath))
	switch ext {
	case ".cbz":
		return parseCBZArchive(filePath)
	case ".cbr":
		return parseCBRArchive(filePath)
	case ".cb7":
		return parseCB7Archive(filePath)
	default:
		return Info{Title: titleFromPath(filePath), Provider: "file"}, nil
	}
}

func parseCBZArchive(filePath string) (Info, error) {
	info := Info{Title: titleFromPath(filePath), Provider: "file"}
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return info, err
	}
	defer zr.Close()

	var images []string
	var comic *comicInfo
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || shouldSkipCBXEntry(f.Name) {
			continue
		}
		if isComicInfoName(f.Name) && comic == nil {
			var ci comicInfo
			if xmlDecodeZip(f, &ci) == nil {
				comic = &ci
			}
			continue
		}
		if isCBXImage(f.Name) {
			images = append(images, f.Name)
		}
	}
	sortNaturalNames(images)
	if len(images) > 0 {
		pc := len(images)
		info.PageCount = &pc
		for _, f := range zr.File {
			if f.Name == images[0] {
				if rc, err := f.Open(); err == nil {
					info.Cover, _ = io.ReadAll(io.LimitReader(rc, 20<<20))
					rc.Close()
				}
				break
			}
		}
	}
	if comic != nil {
		applyComicInfo(&info, comic)
	}
	return info, nil
}

func parseCBRArchive(filePath string) (Info, error) {
	info := Info{Title: titleFromPath(filePath), Provider: "file"}
	f, err := os.Open(filePath)
	if err != nil {
		return info, err
	}
	defer f.Close()

	rr, err := rardecode.NewReader(f)
	if err != nil {
		return info, err
	}
	var images []string
	var comic *comicInfo
	for {
		hdr, err := rr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return info, err
		}
		if hdr == nil || hdr.IsDir || shouldSkipCBXEntry(hdr.Name) {
			continue
		}
		if isComicInfoName(hdr.Name) && comic == nil {
			var ci comicInfo
			dec := xml.NewDecoder(io.LimitReader(rr, 2<<20))
			dec.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
			if dec.Decode(&ci) == nil {
				comic = &ci
			}
			continue
		}
		if isCBXImage(hdr.Name) {
			images = append(images, hdr.Name)
		}
	}
	sortNaturalNames(images)
	if len(images) > 0 {
		pc := len(images)
		info.PageCount = &pc
		// Second pass only for the chosen first cover image so we don't buffer all pages in RAM.
		if f2, err := os.Open(filePath); err == nil {
			defer f2.Close()
			if rr2, err := rardecode.NewReader(f2); err == nil {
				for {
					hdr, err := rr2.Next()
					if err != nil {
						break
					}
					if hdr != nil && hdr.Name == images[0] {
						info.Cover, _ = io.ReadAll(io.LimitReader(rr2, 20<<20))
						break
					}
				}
			}
		}
	}
	if comic != nil {
		applyComicInfo(&info, comic)
	}
	return info, nil
}

func parseCB7Archive(filePath string) (Info, error) {
	info := Info{Title: titleFromPath(filePath), Provider: "file"}
	r, err := sevenzip.OpenReader(filePath)
	if err != nil {
		return info, err
	}
	defer r.Close()

	var images []string
	var comic *comicInfo
	for _, f := range r.File {
		if f.FileInfo().IsDir() || shouldSkipCBXEntry(f.Name) {
			continue
		}
		if isComicInfoName(f.Name) && comic == nil {
			if rc, err := f.Open(); err == nil {
				var ci comicInfo
				dec := xml.NewDecoder(io.LimitReader(rc, 2<<20))
				dec.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
				if dec.Decode(&ci) == nil {
					comic = &ci
				}
				rc.Close()
			}
			continue
		}
		if isCBXImage(f.Name) {
			images = append(images, f.Name)
		}
	}
	sortNaturalNames(images)
	if len(images) > 0 {
		pc := len(images)
		info.PageCount = &pc
		for _, f := range r.File {
			if f.Name == images[0] {
				if rc, err := f.Open(); err == nil {
					info.Cover, _ = io.ReadAll(io.LimitReader(rc, 20<<20))
					rc.Close()
				}
				break
			}
		}
	}
	if comic != nil {
		applyComicInfo(&info, comic)
	}
	return info, nil
}

func shouldSkipCBXEntry(name string) bool {
	norm := strings.ReplaceAll(name, `\`, "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if strings.HasPrefix(seg, ".") || strings.EqualFold(seg, "__MACOSX") {
			return true
		}
	}
	base := path.Base(norm)
	return strings.EqualFold(base, "desktop.ini") || strings.EqualFold(base, "thumbs.db")
}

func isComicInfoName(name string) bool {
	norm := strings.ReplaceAll(name, `\`, "/")
	return strings.EqualFold(path.Base(norm), "comicinfo.xml")
}

func isCBXImage(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".avif", ".heic":
		return true
	default:
		return false
	}
}

func sortNaturalNames(names []string) {
	sort.Slice(names, func(i, j int) bool {
		return naturalLessName(names[i], names[j])
	})
}

func naturalLessName(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ca, cb := a[ia], b[ib]
		if ca >= '0' && ca <= '9' && cb >= '0' && cb <= '9' {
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
		la, lb := ca, cb
		if la >= 'A' && la <= 'Z' {
			la += 'a' - 'A'
		}
		if lb >= 'A' && lb <= 'Z' {
			lb += 'a' - 'A'
		}
		if la != lb {
			return la < lb
		}
		ia++
		ib++
	}
	return len(a) < len(b)
}

func applyComicInfo(info *Info, ci *comicInfo) {
	if strings.TrimSpace(ci.Title) != "" {
		info.Title = strings.TrimSpace(ci.Title)
	}
	if strings.TrimSpace(ci.Series) != "" {
		info.SeriesName = strings.TrimSpace(ci.Series)
	}
	if strings.TrimSpace(ci.Number) != "" {
		if v, err := strconv.ParseFloat(strings.TrimSpace(ci.Number), 64); err == nil {
			info.SeriesNumber = &v
		}
	}
	if strings.TrimSpace(ci.Count) != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(ci.Count)); err == nil && v > 0 {
			info.SeriesTotal = &v
		}
	}
	if strings.TrimSpace(ci.Summary) != "" {
		info.Description = strings.TrimSpace(ci.Summary)
	}
	if strings.TrimSpace(ci.Writer) != "" {
		info.Authors = splitComicList(ci.Writer)
	} else if strings.TrimSpace(ci.Penciller) != "" {
		info.Authors = splitComicList(ci.Penciller)
	}
	if strings.TrimSpace(ci.Publisher) != "" {
		info.Publisher = strings.TrimSpace(ci.Publisher)
	}
	var subjects []string
	seen := map[string]bool{}
	for _, s := range []string{ci.Genre, ci.Tags, ci.SeriesGroup, ci.StoryArc, ci.AlternateSeries} {
		for _, it := range splitComicList(s) {
			if !seen[strings.ToLower(it)] {
				seen[strings.ToLower(it)] = true
				subjects = append(subjects, it)
			}
		}
	}
	if len(subjects) > 0 {
		info.Subjects = subjects
	}
	if strings.TrimSpace(ci.Year) != "" {
		info.PublishedDate = strings.TrimSpace(ci.Year)
		if strings.TrimSpace(ci.Month) != "" {
			m := strings.TrimSpace(ci.Month)
			if len(m) == 1 {
				m = "0" + m
			}
			info.PublishedDate += "-" + m
			if strings.TrimSpace(ci.Day) != "" {
				d := strings.TrimSpace(ci.Day)
				if len(d) == 1 {
					d = "0" + d
				}
				info.PublishedDate += "-" + d
			}
		}
	}
	if strings.TrimSpace(ci.PageCount) != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(ci.PageCount)); err == nil && v > 0 {
			info.PageCount = &v
		}
	}
	if strings.TrimSpace(ci.LanguageISO) != "" {
		info.Language = strings.TrimSpace(ci.LanguageISO)
	}
	if strings.TrimSpace(ci.AgeRating) != "" {
		info.ContentRating = strings.TrimSpace(ci.AgeRating)
		if v, err := strconv.Atoi(strings.TrimSpace(ci.AgeRating)); err == nil {
			info.AgeRating = &v
		}
	}
	if strings.TrimSpace(ci.Web) != "" {
		info.ExternalURL = strings.TrimSpace(ci.Web)
	}
	if strings.TrimSpace(ci.GTIN) != "" {
		assignISBN(info, ci.GTIN)
	}
	if strings.TrimSpace(ci.CommunityRating) != "" {
		if v, err := strconv.ParseFloat(strings.TrimSpace(ci.CommunityRating), 64); err == nil {
			info.Rating = &v
		}
	}
}

func splitComicList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' }) {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
