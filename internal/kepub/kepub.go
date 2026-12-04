// Package kepub converts an EPUB into a Kobo KEPUB (a Kobo-optimized EPUB
// whose HTML text is wrapped in koboSpan markers). This is a Go implementation
// of the well-known kepubify approach so the server does not require a
// kepubify binary. If KEPUBIFY_PATH / kepubify on PATH is set, Convert may
// optionally shell out to it; the built-in converter is the default and is
// what the tests cover.
package kepub

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const spanClass = "koboSpan"

var htmlExt = map[string]bool{".html": true, ".xhtml": true, ".htm": true}

var skipAtoms = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Pre: true, atom.Code: true,
	atom.Svg: true, atom.Math: true, atom.Textarea: true, atom.Title: true,
}

// Convert writes a KEPUB to outPath from an EPUB at epubPath.
func Convert(epubPath, outPath string) error {
	if epubPath == "" || outPath == "" {
		return fmt.Errorf("kepub: paths are required")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	// Optional external kepubify, if the operator prefers it.
	if bin := kepubifyBin(); bin != "" {
		if err := convertWithKepubify(bin, epubPath, outPath); err == nil {
			return nil
		}
	}
	return convertGo(epubPath, outPath)
}

func kepubifyBin() string {
	if p := strings.TrimSpace(os.Getenv("KEPUBIFY_PATH")); p != "" {
		return p
	}
	if p, err := exec.LookPath("kepubify"); err == nil {
		return p
	}
	return ""
}

func convertWithKepubify(bin, epubPath, outPath string) error {
	dir, err := os.MkdirTemp("", "kepubify-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cmd := exec.Command(bin, "-o", dir, epubPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("kepubify: %w: %s", err, stderr.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var src string
	for _, e := range entries {
		n := strings.ToLower(e.Name())
		if strings.HasSuffix(n, ".kepub.epub") || strings.HasSuffix(n, ".kepub") {
			src = filepath.Join(dir, e.Name())
			break
		}
	}
	if src == "" {
		return fmt.Errorf("kepubify produced no output")
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func convertGo(epubPath, outPath string) error {
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return fmt.Errorf("kepub: open epub: %w", err)
	}
	defer zr.Close()

	tmp := outPath + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	// mimetype must be first and stored (no compression), per EPUB spec.
	var files []*zip.File
	var mime *zip.File
	for _, f := range zr.File {
		if f.Name == "mimetype" {
			mime = f
		} else {
			files = append(files, f)
		}
	}
	if mime != nil {
		if err := copyStored(zw, mime); err != nil {
			_ = zw.Close()
			out.Close()
			os.Remove(tmp)
			return err
		}
	}
	for _, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(f.Name))
		if htmlExt[ext] && !strings.HasPrefix(strings.ToLower(f.Name), "meta-inf/") {
			rc, err := f.Open()
			if err != nil {
				_ = zw.Close()
				out.Close()
				os.Remove(tmp)
				return err
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				_ = zw.Close()
				out.Close()
				os.Remove(tmp)
				return err
			}
			converted, err := TransformHTML(data)
			if err != nil {
				converted = data
			}
			w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate})
			if err != nil {
				_ = zw.Close()
				out.Close()
				os.Remove(tmp)
				return err
			}
			if _, err := w.Write(converted); err != nil {
				_ = zw.Close()
				out.Close()
				os.Remove(tmp)
				return err
			}
			continue
		}
		if err := copyCompressed(zw, f); err != nil {
			_ = zw.Close()
			out.Close()
			os.Remove(tmp)
			return err
		}
	}
	if err := zw.Close(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, outPath)
}

func copyStored(zw *zip.Writer, f *zip.File) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return err
	}
	hdr := &zip.FileHeader{Name: f.Name, Method: zip.Store}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func copyCompressed(zw *zip.Writer, f *zip.File) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	hdr := &zip.FileHeader{Name: f.Name, Method: zip.Deflate}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, rc)
	return err
}

// TransformHTML wraps textual sentences in koboSpan elements (kepubify-style).
func TransformHTML(src []byte) ([]byte, error) {
	if bytes.Contains(src, []byte(`class="koboSpan"`)) || bytes.Contains(src, []byte(`class='koboSpan'`)) {
		return src, nil
	}
	doc, err := html.Parse(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	var para, sent int
	walk(doc, &para, &sent, false)
	var buf bytes.Buffer
	if err := html.Render(&buf, doc); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	// Restore XHTML doctype if the source looked like XML/XHTML.
	if bytes.Contains(src, []byte("<?xml")) && !bytes.Contains(out, []byte("<?xml")) {
		out = append([]byte(`<?xml version="1.0" encoding="utf-8"?>`+"\n"), out...)
	}
	return out, nil
}

func walk(n *html.Node, para, sent *int, skip bool) {
	if n.Type == html.ElementNode {
		if n.DataAtom == atom.P || n.DataAtom == atom.Div || n.DataAtom == atom.Li || n.DataAtom == atom.H1 ||
			n.DataAtom == atom.H2 || n.DataAtom == atom.H3 || n.DataAtom == atom.H4 || n.DataAtom == atom.H5 || n.DataAtom == atom.H6 ||
			n.DataAtom == atom.Dd || n.DataAtom == atom.Dt || n.DataAtom == atom.Blockquote {
			*para++
			*sent = 0
		}
		if skipAtoms[n.DataAtom] || hasClass(n, spanClass) {
			skip = true
		}
	}
	// Collect text children first so we can replace them safely.
	var kids []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		kids = append(kids, c)
	}
	for _, c := range kids {
		if !skip && c.Type == html.TextNode && strings.TrimSpace(c.Data) != "" && n.Type == html.ElementNode && n.DataAtom != atom.A {
			// Don't split inside links/already-inline-only? We do wrap text in <a> as a whole sentence to keep links intact.
			replaceTextWithSpans(c, para, sent)
			continue
		}
		if !skip && c.Type == html.TextNode && strings.TrimSpace(c.Data) != "" && n.Type == html.ElementNode && n.DataAtom == atom.A {
			replaceTextWithSpans(c, para, sent)
			continue
		}
		walk(c, para, sent, skip)
	}
}

func hasClass(n *html.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, p := range strings.Fields(a.Val) {
				if p == class {
					return true
				}
			}
		}
	}
	return false
}

var sentenceEnd = regexp.MustCompile(`(?s)(.+?([.!?。！？…]+["'”’）)]*)(?:\s+|$)|.+\z)`)

func replaceTextWithSpans(textNode *html.Node, para, sent *int) {
	raw := textNode.Data
	parts := splitSentences(raw)
	if len(parts) == 0 {
		return
	}
	parent := textNode.Parent
	if parent == nil {
		return
	}
	// Insert spans before the text node, then remove it.
	for _, part := range parts {
		if part == "" {
			continue
		}
		if strings.TrimSpace(part) == "" {
			parent.InsertBefore(&html.Node{Type: html.TextNode, Data: part}, textNode)
			continue
		}
		*sent++
		span := &html.Node{
			Type:     html.ElementNode,
			DataAtom: atom.Span,
			Data:     "span",
			Attr: []html.Attribute{
				{Key: "class", Val: spanClass},
				{Key: "id", Val: "kobo." + strconv.Itoa(*para) + "." + strconv.Itoa(*sent)},
			},
		}
		span.AppendChild(&html.Node{Type: html.TextNode, Data: part})
		parent.InsertBefore(span, textNode)
	}
	parent.RemoveChild(textNode)
}

func splitSentences(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		b.WriteRune(rs[i])
		if isSentenceEnd(rs[i]) {
			// swallow trailing quotes/brackets and spaces into this sentence
			j := i + 1
			for j < len(rs) && isTrail(rs[j]) {
				b.WriteRune(rs[j])
				j++
			}
			for j < len(rs) && unicode.IsSpace(rs[j]) {
				b.WriteRune(rs[j])
				j++
			}
			out = append(out, b.String())
			b.Reset()
			i = j - 1
		}
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	if len(out) == 0 {
		return []string{s}
	}
	return out
}

func isSentenceEnd(r rune) bool {
	switch r {
	case '.', '!', '?', '。', '！', '？', '…', '．':
		return true
	default:
		return false
	}
}

func isTrail(r rune) bool {
	switch r {
	case '"', '\'', '”', '’', ')', ']', '}', '」', '』', '）', '…':
		return true
	default:
		return false
	}
}

// IsEPUB reports whether path looks like an EPUB (or already a KEPUB).
func IsEPUB(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	base := strings.ToLower(filepath.Base(path))
	return ext == ".epub" || strings.HasSuffix(base, ".kepub.epub") || ext == ".kepub"
}

// AlreadyKepub reports whether the file is already a kepub.
func AlreadyKepub(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return strings.Contains(base, ".kepub")
}

var _ = utf8.UTFMax
