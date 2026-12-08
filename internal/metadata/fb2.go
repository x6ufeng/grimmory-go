package metadata

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"io"
	"os"
	"strconv"
	"strings"
)

func parseFB2(filePath string) (Info, error) {
	info := Info{Title: titleFromPath(filePath), Provider: "file"}
	var raw []byte
	var err error
	lower := strings.ToLower(filePath)
	if strings.HasSuffix(lower, ".fbz") || strings.HasSuffix(lower, ".fb2.zip") || strings.HasSuffix(lower, ".zip") {
		raw, err = readFB2FromZip(filePath)
	} else {
		raw, err = os.ReadFile(filePath)
	}
	if err != nil || len(raw) == 0 {
		return info, err
	}

	type fbAuthor struct {
		First    string `xml:"first-name"`
		Middle   string `xml:"middle-name"`
		Last     string `xml:"last-name"`
		Nickname string `xml:"nickname"`
	}
	type fbImage struct {
		Attrs []xml.Attr `xml:",any,attr"`
	}
	type fbSequence struct {
		Name   string `xml:"name,attr"`
		Number string `xml:"number,attr"`
	}
	type fbDate struct {
		Value string `xml:"value,attr"`
		Text  string `xml:",chardata"`
	}
	type fbDoc struct {
		Description struct {
			TitleInfo struct {
				Genres     []string `xml:"genre"`
				Authors    []fbAuthor `xml:"author"`
				BookTitle  string   `xml:"book-title"`
				Annotation struct {
					Inner string `xml:",innerxml"`
				} `xml:"annotation"`
				Date      fbDate       `xml:"date"`
				Coverpage struct {
					Images []fbImage `xml:"image"`
				} `xml:"coverpage"`
				Lang      string       `xml:"lang"`
				Sequences []fbSequence `xml:"sequence"`
			} `xml:"title-info"`
			PublishInfo struct {
				Publisher string `xml:"publisher"`
				Year      string `xml:"year"`
				ISBN      string `xml:"isbn"`
			} `xml:"publish-info"`
		} `xml:"description"`
		Binaries []struct {
			ID   string `xml:"id,attr"`
			Data string `xml:",chardata"`
		} `xml:"binary"`
	}

	var doc fbDoc
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	if err := dec.Decode(&doc); err != nil {
		return info, err
	}

	ti := doc.Description.TitleInfo
	if t := strings.TrimSpace(ti.BookTitle); t != "" {
		info.Title = t
	}
	for _, a := range ti.Authors {
		parts := make([]string, 0, 3)
		for _, p := range []string{a.First, a.Middle, a.Last} {
			p = strings.TrimSpace(p)
			if p != "" {
				parts = append(parts, p)
			}
		}
		name := strings.Join(parts, " ")
		if name == "" {
			name = strings.TrimSpace(a.Nickname)
		}
		if name != "" {
			info.Authors = append(info.Authors, name)
		}
	}
	seen := map[string]bool{}
	for _, g := range ti.Genres {
		g = strings.TrimSpace(g)
		if g != "" && !seen[strings.ToLower(g)] {
			seen[strings.ToLower(g)] = true
			info.Subjects = append(info.Subjects, g)
		}
	}
	if desc := stripXMLTags(ti.Annotation.Inner); desc != "" {
		info.Description = desc
	}
	if lang := strings.TrimSpace(ti.Lang); lang != "" {
		info.Language = lang
	}
	if d := strings.TrimSpace(ti.Date.Value); d != "" {
		info.PublishedDate = trimDate(d)
	} else if d := strings.TrimSpace(ti.Date.Text); d != "" {
		info.PublishedDate = trimDate(d)
	}
	if len(ti.Sequences) > 0 {
		info.SeriesName = strings.TrimSpace(ti.Sequences[0].Name)
		if num := strings.TrimSpace(ti.Sequences[0].Number); num != "" {
			if v, err := strconv.ParseFloat(num, 64); err == nil {
				info.SeriesNumber = &v
			}
		}
	}

	pi := doc.Description.PublishInfo
	if p := strings.TrimSpace(pi.Publisher); p != "" {
		info.Publisher = p
	}
	if isbn := strings.TrimSpace(pi.ISBN); isbn != "" {
		assignISBN(&info, isbn)
	}
	if info.PublishedDate == "" && strings.TrimSpace(pi.Year) != "" {
		info.PublishedDate = trimDate(pi.Year)
	}

	coverID := ""
	for _, img := range ti.Coverpage.Images {
		for _, attr := range img.Attrs {
			if strings.EqualFold(attr.Name.Local, "href") && strings.TrimSpace(attr.Value) != "" {
				coverID = strings.TrimPrefix(strings.TrimSpace(attr.Value), "#")
				break
			}
		}
		if coverID != "" {
			break
		}
	}
	if coverID != "" {
		for _, bin := range doc.Binaries {
			if bin.ID == coverID {
				cleaned := strings.Map(func(r rune) rune {
					if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
						return -1
					}
					return r
				}, bin.Data)
				if b, err := base64.StdEncoding.DecodeString(cleaned); err == nil && len(b) > 0 {
					info.Cover = b
				}
				break
			}
		}
	}
	return info, nil
}

func readFB2FromZip(filePath string) ([]byte, error) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var fallback *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(f.Name), ".fb2") {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, 32<<20))
		}
		if fallback == nil {
			fallback = f
		}
	}
	if fallback != nil {
		rc, err := fallback.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, 32<<20))
	}
	return nil, nil
}

func stripXMLTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
			b.WriteByte(' ')
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
