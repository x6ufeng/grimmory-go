// Package pdfwrite updates PDF Info dictionary fields and catalog XMP via pdfcpu.
// Failures must never leave a corrupt file: we write to a temp then rename,
// restoring from .bak on error.
package pdfwrite

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func init() {
	api.DisableConfigDir()
}

const (
	bookloreNSURI    = "http://booklore.org/metadata/1.0/"
	bookloreNSPrefix = "booklore"
)

// Metadata is the subset written into the PDF Info dictionary and XMP packet.
type Metadata struct {
	Title         string
	Authors       []string
	Publisher     string
	PublishedDate string
	Categories    []string
	Tags          []string
	Moods         []string
	Description   string
	Language      string
	SeriesName    string
	SeriesNumber  *float64
	SeriesTotal   *int
	Subtitle      string
	ISBN13        string
	ISBN10        string
	Asin          string
	GoogleID      string
	OpenLibraryID string
	GoodreadsID   string
	HardcoverID   string
	PageCount     *int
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

// UpdateFile sets Info-dict fields and embeds an XMP Metadata stream on the catalog.
func UpdateFile(path string, md Metadata) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("pdf path is a directory: %s", path)
	}
	if !strings.HasSuffix(strings.ToLower(path), ".pdf") {
		return fmt.Errorf("not a pdf: %s", path)
	}

	backup := path + ".bak"
	if err := copyFile(path, backup); err != nil {
		return fmt.Errorf("backup pdf: %w", err)
	}
	tmp := path + ".tmp"
	err = writePDF(path, tmp, md)
	if err != nil {
		_ = os.Remove(tmp)
		_ = copyFile(backup, path)
		_ = os.Remove(backup)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = copyFile(backup, path)
		_ = os.Remove(backup)
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(backup)
	return nil
}

func writePDF(inPath, outPath string, md Metadata) error {
	f, err := os.Open(inPath)
	if err != nil {
		return err
	}
	defer f.Close()

	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	ctx, err := api.ReadValidateAndOptimize(f, conf)
	if err != nil {
		return err
	}

	props := map[string]string{}
	if md.Title != "" {
		props["Title"] = md.Title
	}
	if len(md.Authors) > 0 {
		props["Author"] = strings.Join(md.Authors, ", ")
	}
	if md.Publisher != "" {
		props["Producer"] = md.Publisher
	}
	if md.Description != "" {
		props["Subject"] = md.Description
	}
	if len(md.Categories) > 0 {
		kw := strings.Join(md.Categories, "; ")
		if len(kw) > 255 {
			kw = kw[:252] + "..."
		}
		props["Keywords"] = kw
	}
	if md.PublishedDate != "" {
		if y, m, d, ok := parseYMD(md.PublishedDate); ok {
			props["CreationDate"] = fmt.Sprintf("D:%04d%02d%02d000000", y, m, d)
		}
	}
	if len(props) > 0 {
		if err := pdfcpu.PropertiesAdd(ctx, props); err != nil {
			return err
		}
	}

	xmp := buildXMPPacket(md)
	if err := setCatalogXMP(ctx, []byte(xmp)); err != nil {
		return err
	}
	return api.WriteContextFile(ctx, outPath)
}

func setCatalogXMP(ctx *model.Context, packet []byte) error {
	rootDict, err := ctx.Catalog()
	if err != nil {
		return err
	}

	sd, err := ctx.NewStreamDictForBuf(packet)
	if err != nil {
		return err
	}
	sd.InsertName("Type", "Metadata")
	sd.InsertName("Subtype", "XML")
	if err := sd.Encode(); err != nil {
		return err
	}
	ir, err := ctx.IndRefForNewObject(*sd)
	if err != nil {
		return err
	}
	rootDict["Metadata"] = *ir
	return nil
}

func buildXMPPacket(md Metadata) string {
	now := time.Now().UTC().Format(time.RFC3339)
	var b strings.Builder
	b.WriteString(`<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>` + "\n")
	b.WriteString(`<x:xmpmeta xmlns:x="adobe:ns:meta/">` + "\n")
	b.WriteString(` <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` + "\n")
	b.WriteString(`  <rdf:Description rdf:about=""`)
	b.WriteString(` xmlns:dc="http://purl.org/dc/elements/1.1/"`)
	b.WriteString(` xmlns:xmp="http://ns.adobe.com/xap/1.0/"`)
	b.WriteString(` xmlns:pdf="http://ns.adobe.com/pdf/1.3/"`)
	b.WriteString(` xmlns:` + bookloreNSPrefix + `="` + bookloreNSURI + `">` + "\n")

	if md.Title != "" {
		b.WriteString("   <dc:title><rdf:Alt><rdf:li xml:lang=\"x-default\">" + xmlEsc(md.Title) + "</rdf:li></rdf:Alt></dc:title>\n")
	}
	if md.Description != "" {
		b.WriteString("   <dc:description><rdf:Alt><rdf:li xml:lang=\"x-default\">" + xmlEsc(md.Description) + "</rdf:li></rdf:Alt></dc:description>\n")
	}
	if len(md.Authors) > 0 {
		b.WriteString("   <dc:creator><rdf:Seq>\n")
		for _, a := range md.Authors {
			a = strings.Join(strings.Fields(a), " ")
			if a == "" {
				continue
			}
			b.WriteString("    <rdf:li>" + xmlEsc(a) + "</rdf:li>\n")
		}
		b.WriteString("   </rdf:Seq></dc:creator>\n")
	}
	if len(md.Categories) > 0 {
		b.WriteString("   <dc:subject><rdf:Bag>\n")
		for _, c := range md.Categories {
			if strings.TrimSpace(c) == "" {
				continue
			}
			b.WriteString("    <rdf:li>" + xmlEsc(c) + "</rdf:li>\n")
		}
		b.WriteString("   </rdf:Bag></dc:subject>\n")
	}
	if md.Publisher != "" {
		b.WriteString("   <dc:publisher><rdf:Bag><rdf:li>" + xmlEsc(md.Publisher) + "</rdf:li></rdf:Bag></dc:publisher>\n")
	}
	if md.Language != "" {
		b.WriteString("   <dc:language><rdf:Bag><rdf:li>" + xmlEsc(md.Language) + "</rdf:li></rdf:Bag></dc:language>\n")
	}
	if md.PublishedDate != "" {
		b.WriteString("   <dc:date><rdf:Seq><rdf:li>" + xmlEsc(md.PublishedDate) + "</rdf:li></rdf:Seq></dc:date>\n")
		b.WriteString("   <xmp:CreateDate>" + xmlEsc(md.PublishedDate) + "</xmp:CreateDate>\n")
	}
	b.WriteString("   <xmp:CreatorTool>Booklore</xmp:CreatorTool>\n")
	b.WriteString("   <xmp:MetadataDate>" + xmlEsc(now) + "</xmp:MetadataDate>\n")
	b.WriteString("   <xmp:ModifyDate>" + xmlEsc(now) + "</xmp:ModifyDate>\n")
	if len(md.Categories) > 0 {
		kw := strings.Join(md.Categories, "; ")
		b.WriteString("   <pdf:Keywords>" + xmlEsc(kw) + "</pdf:Keywords>\n")
	}

	pfx := bookloreNSPrefix
	writeSimple := func(name, val string) {
		if strings.TrimSpace(val) == "" {
			return
		}
		b.WriteString("   <" + pfx + ":" + name + ">" + xmlEsc(val) + "</" + pfx + ":" + name + ">\n")
	}
	if md.SeriesName != "" && md.SeriesNumber != nil && *md.SeriesNumber > 0 {
		writeSimple("seriesName", md.SeriesName)
		writeSimple("seriesNumber", trimFloat(*md.SeriesNumber))
		if md.SeriesTotal != nil && *md.SeriesTotal > 0 {
			writeSimple("seriesTotal", fmt.Sprintf("%d", *md.SeriesTotal))
		}
	}
	writeSimple("subtitle", md.Subtitle)
	writeSimple("isbn13", md.ISBN13)
	writeSimple("isbn10", md.ISBN10)
	writeSimple("asin", md.Asin)
	writeSimple("googleId", md.GoogleID)
	writeSimple("openlibraryId", md.OpenLibraryID)
	writeSimple("goodreadsId", normalizeGoodreadsID(md.GoodreadsID))
	writeSimple("hardcoverId", md.HardcoverID)
	if md.PageCount != nil && *md.PageCount > 0 {
		writeSimple("pageCount", fmt.Sprintf("%d", *md.PageCount))
	}
	b.WriteString("  </rdf:Description>\n")

	appendBag := func(local string, values []string) {
		clean := make([]string, 0, len(values))
		for _, v := range values {
			v = strings.TrimSpace(v)
			if v != "" {
				clean = append(clean, v)
			}
		}
		if len(clean) == 0 {
			return
		}
		b.WriteString(`  <rdf:Description rdf:about="" xmlns:` + pfx + `="` + bookloreNSURI + `">` + "\n")
		b.WriteString("   <" + pfx + ":" + local + "><rdf:Bag>\n")
		for _, v := range clean {
			b.WriteString("    <rdf:li>" + xmlEsc(v) + "</rdf:li>\n")
		}
		b.WriteString("   </rdf:Bag></" + pfx + ":" + local + ">\n")
		b.WriteString("  </rdf:Description>\n")
	}
	appendBag("tags", md.Tags)
	appendBag("moods", md.Moods)

	b.WriteString(" </rdf:RDF>\n</x:xmpmeta>\n")
	b.WriteString(`<?xpacket end="w"?>` + "\n")
	return b.String()
}

// ReadCatalogXMP returns catalog Metadata stream bytes (for tests).
func ReadCatalogXMP(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	ctx, err := api.ReadValidateAndOptimize(f, conf)
	if err != nil {
		return nil, err
	}
	rootDict, err := ctx.Catalog()
	if err != nil {
		return nil, err
	}
	indRef, ok := rootDict["Metadata"].(types.IndirectRef)
	if !ok {
		return nil, fmt.Errorf("no catalog Metadata stream")
	}
	entry, found := ctx.FindTableEntryForIndRef(&indRef)
	if !found || entry == nil {
		return nil, fmt.Errorf("metadata xref missing")
	}
	sd, ok := entry.Object.(types.StreamDict)
	if !ok {
		return nil, fmt.Errorf("metadata not a stream")
	}
	if err := sd.Decode(); err != nil {
		return nil, err
	}
	return append([]byte(nil), sd.Content...), nil
}

func xmlEsc(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	return s
}

func parseYMD(s string) (y, m, d int, ok bool) {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return 0, 0, 0, false
	}
	var err error
	y, err = strconv.Atoi(s[:4])
	if err != nil {
		return 0, 0, 0, false
	}
	m, d = 1, 1
	if len(s) >= 7 {
		if mm, e := strconv.Atoi(s[5:7]); e == nil {
			m = mm
		}
	}
	if len(s) >= 10 {
		if dd, e := strconv.Atoi(s[8:10]); e == nil {
			d = dd
		}
	}
	return y, m, d, true
}

func trimFloat(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}

func normalizeGoodreadsID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	for i, r := range id {
		if r == '-' || r == '.' {
			part := id[:i]
			ok := true
			for _, c := range part {
				if c < '0' || c > '9' {
					ok = false
					break
				}
			}
			if ok && part != "" {
				return part
			}
			break
		}
	}
	return id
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
