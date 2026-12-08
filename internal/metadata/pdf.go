package metadata

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func init() {
	api.DisableConfigDir()
}

func parsePDF(filePath string) (Info, error) {
	info := Info{Title: titleFromPath(filePath), Provider: "file"}
	f, err := os.Open(filePath)
	if err != nil {
		return info, err
	}
	defer f.Close()

	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	ctx, err := api.ReadValidateAndOptimize(f, conf)
	if err != nil {
		// Fall back to basic ReadContextFile without optimization if needed.
		conf2 := model.NewDefaultConfiguration()
		conf2.ValidationMode = model.ValidationRelaxed
		ctx, err = api.ReadContextFile(filePath)
		if err != nil {
			return info, err
		}
	}
	if ctx.PageCount > 0 {
		pc := ctx.PageCount
		info.PageCount = &pc
	}

	// Read PDF Info dictionary.
	if ctx.XRefTable != nil && ctx.XRefTable.Info != nil {
		if d, err := ctx.DereferenceDict(*ctx.XRefTable.Info); err == nil && d != nil {
			if t := pdfDictString(ctx, d, "Title"); t != "" {
				info.Title = t
			}
			if a := pdfDictString(ctx, d, "Author"); a != "" {
				info.Authors = splitPDFAuthors(a)
			}
			if sub := pdfDictString(ctx, d, "Subject"); sub != "" {
				info.Description = sub
			}
			if kw := pdfDictString(ctx, d, "Keywords"); kw != "" {
				info.Subjects = splitPDFList(kw)
			}
			if cd := pdfDictString(ctx, d, "CreationDate"); cd != "" {
				if dstr := parsePDFDate(cd); dstr != "" {
					info.PublishedDate = dstr
				}
			}
		}
	}

	// Read catalog XMP Metadata stream if present.
	if rootDict, err := ctx.Catalog(); err == nil && rootDict != nil {
		if indRef, ok := rootDict["Metadata"].(types.IndirectRef); ok {
			if entry, found := ctx.FindTableEntryForIndRef(&indRef); found && entry != nil {
				if sd, ok := entry.Object.(types.StreamDict); ok {
					if err := sd.Decode(); err == nil && len(sd.Content) > 0 {
						applyPDFXMP(&info, sd.Content)
					}
				}
			}
		}
	}

	if strings.TrimSpace(info.Title) == "" {
		info.Title = titleFromPath(filePath)
	}
	return info, nil
}

func pdfDictString(ctx *model.Context, d types.Dict, key string) string {
	obj, ok := d[key]
	if !ok || obj == nil {
		return ""
	}
	if ind, ok := obj.(types.IndirectRef); ok {
		var err error
		obj, err = ctx.Dereference(ind)
		if err != nil {
			return ""
		}
	}
	switch v := obj.(type) {
	case types.StringLiteral:
		s, err := types.StringLiteralToString(v)
		if err == nil {
			return strings.TrimSpace(s)
		}
		return strings.TrimSpace(string(v))
	case types.HexLiteral:
		s, err := types.HexLiteralToString(v)
		if err == nil {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func splitPDFAuthors(s string) []string {
	sep := ";"
	if !strings.Contains(s, ";") && strings.Contains(s, " and ") {
		sep = " and "
	}
	parts := strings.Split(s, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func splitPDFList(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' }) {
		p = strings.TrimSpace(p)
		if p != "" && !seen[strings.ToLower(p)] {
			seen[strings.ToLower(p)] = true
			out = append(out, p)
		}
	}
	return out
}

func parsePDFDate(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "D:")
	if len(s) < 4 {
		return ""
	}
	y := s[:4]
	if _, err := strconv.Atoi(y); err != nil {
		return ""
	}
	if len(s) >= 8 {
		m, d := s[4:6], s[6:8]
		if _, err1 := strconv.Atoi(m); err1 == nil {
			if _, err2 := strconv.Atoi(d); err2 == nil {
				return y + "-" + m + "-" + d
			}
		}
	}
	if len(s) >= 6 {
		m := s[4:6]
		if _, err := strconv.Atoi(m); err == nil {
			return y + "-" + m + "-01"
		}
	}
	return y + "-01-01"
}

func applyPDFXMP(info *Info, xmp []byte) {
	dec := xml.NewDecoder(bytes.NewReader(xmp))
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var stack []string
	var curText strings.Builder
	var curContainer string
	var bagItems []string
	inBag := false

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			stack = append(stack, local)
			curText.Reset()
			if local == "seq" || local == "bag" || local == "alt" {
				inBag = true
				bagItems = nil
				if len(stack) >= 2 {
					curContainer = stack[len(stack)-2]
				}
			}
		case xml.CharData:
			curText.Write(t)
		case xml.EndElement:
			local := strings.ToLower(t.Name.Local)
			txt := strings.TrimSpace(curText.String())
			if local == "li" && inBag && txt != "" {
				bagItems = append(bagItems, txt)
			} else if local == "seq" || local == "bag" || local == "alt" {
				applyXMPContainer(info, curContainer, bagItems)
				inBag = false
				curContainer = ""
				bagItems = nil
			} else if !inBag && txt != "" {
				applyXMPScalar(info, local, txt)
			}
			curText.Reset()
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

func applyXMPContainer(info *Info, field string, items []string) {
	if len(items) == 0 {
		return
	}
	switch field {
	case "title":
		info.Title = items[0]
	case "creator":
		info.Authors = append([]string{}, items...)
	case "description":
		info.Description = items[0]
	case "publisher":
		info.Publisher = items[0]
	case "language":
		info.Language = items[0]
	case "subject", "tags":
		seen := map[string]bool{}
		for _, s := range info.Subjects {
			seen[strings.ToLower(s)] = true
		}
		for _, it := range items {
			if !seen[strings.ToLower(it)] {
				seen[strings.ToLower(it)] = true
				info.Subjects = append(info.Subjects, it)
			}
		}
	}
}

func applyXMPScalar(info *Info, field, val string) {
	switch field {
	case "title":
		if info.Title == "" {
			info.Title = val
		}
	case "subtitle":
		info.Subtitle = val
	case "publisher":
		info.Publisher = val
	case "language":
		info.Language = val
	case "description":
		info.Description = val
	case "publisheddate", "date", "createdate":
		if d := trimDate(val); d != "" {
			info.PublishedDate = d
		}
	case "seriesname", "series":
		info.SeriesName = val
	case "seriesnumber":
		if v, err := strconv.ParseFloat(val, 64); err == nil {
			info.SeriesNumber = &v
		}
	case "seriestotal":
		if v, err := strconv.Atoi(val); err == nil && v > 0 {
			info.SeriesTotal = &v
		}
	case "isbn13":
		assignISBN(info, val)
	case "isbn10":
		assignISBN(info, val)
	case "asin":
		info.Asin = val
	case "googleid":
		info.GoogleID = val
	case "openlibraryid":
		info.OpenLibraryID = val
	case "goodreadsid":
		info.GoodreadsID = val
	case "pagecount":
		if v, err := strconv.Atoi(val); err == nil && v > 0 {
			info.PageCount = &v
		}
	}
}
