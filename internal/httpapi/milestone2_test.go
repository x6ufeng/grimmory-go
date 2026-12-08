package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func doReq(h http.Handler, method, path, tok string, body any) *httptest.ResponseRecorder {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func buildTestEPUB(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	add("OEBPS/content.opf", `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Streaming Test EPUB</dc:title>
    <dc:creator>Ada Lovelace</dc:creator>
    <dc:language>en</dc:language>
    <meta name="cover" content="cover-img"/>
  </metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="ch1" href="text/ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="cover-img" href="images/cover.png" media-type="image/png" properties="cover-image"/>
  </manifest>
  <spine>
    <itemref idref="ch1"/>
  </spine>
</package>`)
	add("OEBPS/nav.xhtml", `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><nav><ol><li><a href="text/ch1.xhtml#start">Chapter One</a></li></ol></nav></html>`)
	add("OEBPS/text/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><body><h1 id="start">Hello</h1></body></html>`)
	// Add valid PNG for cover
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	w, _ := zw.Create("OEBPS/images/cover.png")
	_, _ = w.Write(pngBuf.Bytes())
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

func buildMinimalPDF(t *testing.T, path string) []byte {
	t.Helper()
	// Valid minimal 1-page PDF 1.4
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	off1 := b.Len()
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	off2 := b.Len()
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	off3 := b.Len()
	b.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>\nendobj\n")
	xref := b.Len()
	b.WriteString("xref\n0 4\n")
	b.WriteString("0000000000 65535 f \n")
	b.WriteString(pad10(off1) + " 00000 n \n")
	b.WriteString(pad10(off2) + " 00000 n \n")
	b.WriteString(pad10(off3) + " 00000 n \n")
	b.WriteString("trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n")
	b.WriteString(strconv.Itoa(xref) + "\n%%EOF\n")
	data := b.Bytes()
	if path != "" {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

func pad10(n int) string {
	s := strconv.Itoa(n)
	for len(s) < 10 {
		s = "0" + s
	}
	return s
}

func buildTestCBZ(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	addPNG := func(name string, w, h int) {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		img.Set(0, 0, color.RGBA{R: 255, A: 255})
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		zf, _ := zw.Create(name)
		_, _ = zf.Write(buf.Bytes())
	}
	addPNG("page10.png", 400, 200)
	addPNG("page2.png", 100, 300)
	_ = zw.Close()
	_ = f.Close()
}

func TestMilestone2ReadersEPUBPDFCBX(t *testing.T) {
	srv, h, tok := setupAdmin(t)
	dir := t.TempDir()
	lib, err := srv.Store.CreateLibrary(context.Background(), model.CreateLibraryRequest{
		Name:  "ReadersLib",
		Paths: []model.LibraryPath{{Path: dir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pathID := lib.Paths[0].ID

	// 1. EPUB streaming /info and /file/*
	epubPath := filepath.Join(dir, "book.epub")
	buildTestEPUB(t, epubPath)
	epubID := insertTestBook(t, srv.Store, lib.ID, pathID, epubPath, "book.epub", "Streaming EPUB", "h1")

	rr := doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/epub/%d/info", epubID), tok, nil)
	if rr.Code != 200 {
		t.Fatalf("epub info: %d %s", rr.Code, rr.Body)
	}
	var epubInfo struct {
		ContainerPath string         `json:"containerPath"`
		RootPath      string         `json:"rootPath"`
		Spine         []any          `json:"spine"`
		Manifest      []any          `json:"manifest"`
		Toc           map[string]any `json:"toc"`
		Metadata      map[string]any `json:"metadata"`
		CoverPath     string         `json:"coverPath"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &epubInfo); err != nil {
		t.Fatal(err)
	}
	if epubInfo.ContainerPath != "OEBPS/content.opf" || epubInfo.RootPath != "OEBPS/" {
		t.Fatalf("unexpected container/root path: %+v", epubInfo)
	}
	if len(epubInfo.Spine) != 1 || len(epubInfo.Manifest) != 3 {
		t.Fatalf("unexpected spine/manifest counts: spine=%d manifest=%d", len(epubInfo.Spine), len(epubInfo.Manifest))
	}
	if epubInfo.Metadata["title"] != "Streaming Test EPUB" || epubInfo.CoverPath != "OEBPS/images/cover.png" {
		t.Fatalf("unexpected metadata/cover: %+v", epubInfo)
	}
	// Resolve relative to rootPath ("text/ch1.xhtml" -> "OEBPS/text/ch1.xhtml")
	rr = doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/epub/%d/file/text/ch1.xhtml", epubID), tok, nil)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "Hello") {
		t.Fatalf("epub file relative resolve failed: %d %s", rr.Code, rr.Body)
	}

	// 2. PDF /info, /pages, and PUT /content
	pdfPath := filepath.Join(dir, "doc.pdf")
	pdfBytes := buildMinimalPDF(t, pdfPath)
	pdfID, err := srv.Store.InsertBook(context.Background(), store.BookInsert{
		LibraryID:     lib.ID,
		LibraryPathID: &pathID,
		Title:         "PDF Book",
		File: store.FileInsert{
			FileName: "doc.pdf", FilePath: pdfPath, BookType: "PDF", Extension: ".pdf", FileSizeKb: 1, FileHash: "p1", IsBook: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rr = doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/pdf/%d/info", pdfID), tok, nil)
	if rr.Code != 200 {
		t.Fatalf("pdf info: %d %s", rr.Code, rr.Body)
	}
	var pdfResp map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &pdfResp)
	if int(pdfResp["pageCount"].(float64)) != 1 {
		t.Fatalf("expected pageCount=1, got %v", pdfResp)
	}
	rr = doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/pdf/%d/pages", pdfID), tok, nil)
	if rr.Code != 200 || strings.TrimSpace(rr.Body.String()) != "[1]" {
		t.Fatalf("pdf pages: %d %s", rr.Code, rr.Body)
	}
	// Invalid PDF content rejected
	reqBad := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/books/%d/content", pdfID), strings.NewReader("not-a-pdf"))
	reqBad.Header.Set("Authorization", "Bearer "+tok)
	rrBad := httptest.NewRecorder()
	h.ServeHTTP(rrBad, reqBad)
	if rrBad.Code != 400 {
		t.Fatalf("expected 400 for invalid PDF content, got %d", rrBad.Code)
	}
	// Valid PDF binary replacement
	newPDF := append(append([]byte(nil), pdfBytes...), []byte("\n% updated\n")...)
	reqPut := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/books/%d/content", pdfID), bytes.NewReader(newPDF))
	reqPut.Header.Set("Authorization", "Bearer "+tok)
	rrPut := httptest.NewRecorder()
	h.ServeHTTP(rrPut, reqPut)
	if rrPut.Code != 204 {
		t.Fatalf("expected 204 for PUT content, got %d %s", rrPut.Code, rrPut.Body)
	}
	diskBytes, _ := os.ReadFile(pdfPath)
	if !bytes.Equal(diskBytes, newPDF) {
		t.Fatalf("PDF file on disk was not replaced")
	}

	// 3. CBX /pages, /page-info, /page-dimensions
	cbzPath := filepath.Join(dir, "comic.cbz")
	buildTestCBZ(t, cbzPath)
	cbxID, err := srv.Store.InsertBook(context.Background(), store.BookInsert{
		LibraryID:     lib.ID,
		LibraryPathID: &pathID,
		Title:         "CBX Book",
		File: store.FileInsert{
			FileName: "comic.cbz", FilePath: cbzPath, BookType: "CBX", Extension: ".cbz", FileSizeKb: 1, FileHash: "c1", IsBook: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rr = doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/cbx/%d/pages", cbxID), tok, nil)
	if rr.Code != 200 || strings.TrimSpace(rr.Body.String()) != "[1,2]" {
		t.Fatalf("cbx pages expected [1,2], got %d %s", rr.Code, rr.Body)
	}
	rr = doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/cbx/%d/page-info", cbxID), tok, nil)
	if rr.Code != 200 {
		t.Fatalf("cbx page-info: %d %s", rr.Code, rr.Body)
	}
	var pinfo []map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &pinfo)
	if len(pinfo) != 2 || pinfo[0]["displayName"] != "page2.png" || pinfo[1]["displayName"] != "page10.png" {
		t.Fatalf("unexpected cbx page-info (natural sort): %+v", pinfo)
	}
	rr = doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/cbx/%d/page-dimensions", cbxID), tok, nil)
	if rr.Code != 200 {
		t.Fatalf("cbx page-dimensions: %d %s", rr.Code, rr.Body)
	}
	var pdims []map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &pdims)
	if len(pdims) != 2 || int(pdims[0]["width"].(float64)) != 100 || pdims[0]["wide"] != false || int(pdims[1]["width"].(float64)) != 400 || pdims[1]["wide"] != true {
		t.Fatalf("unexpected cbx page-dimensions: %+v", pdims)
	}
}

func TestMilestone2TasksEngineAndCron(t *testing.T) {
	_, h, tok := setupAdmin(t)

	rr := doReq(h, http.MethodGet, "/api/v1/tasks", tok, nil)
	if rr.Code != 200 {
		t.Fatalf("GET /api/v1/tasks: %d %s", rr.Code, rr.Body)
	}
	var catalog []map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &catalog); err != nil || len(catalog) < 5 {
		t.Fatalf("unexpected tasks catalog: %d %s", rr.Code, rr.Body)
	}

	rr = doReq(h, http.MethodPost, "/api/v1/tasks/start", tok, map[string]any{"taskType": "CLEAR_PDF_CACHE"})
	if rr.Code != 202 {
		t.Fatalf("POST /api/v1/tasks/start: %d %s", rr.Code, rr.Body)
	}
	var startResp map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &startResp)
	taskID, _ := startResp["id"].(string)
	if taskID == "" || startResp["status"] != "ACCEPTED" {
		t.Fatalf("unexpected start response: %+v", startResp)
	}

	// Wait briefly for background task to complete
	time.Sleep(80 * time.Millisecond)

	rr = doReq(h, http.MethodGet, "/api/v1/tasks/last", tok, nil)
	if rr.Code != 200 {
		t.Fatalf("GET /api/v1/tasks/last: %d %s", rr.Code, rr.Body)
	}
	var lastResp struct {
		TaskHistories []map[string]any `json:"taskHistories"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &lastResp); err != nil || len(lastResp.TaskHistories) == 0 {
		t.Fatalf("unexpected /tasks/last response: %s", rr.Body)
	}

	// Cancel endpoint
	rr = doReq(h, http.MethodDelete, fmt.Sprintf("/api/v1/tasks/%s/cancel", taskID), tok, nil)
	if rr.Code != 200 {
		t.Fatalf("DELETE /tasks/{id}/cancel: %d %s", rr.Code, rr.Body)
	}
	var cancelResp map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &cancelResp)
	if cancelResp["cancelled"] != true {
		t.Fatalf("expected cancelled=true, got %+v", cancelResp)
	}

	// Cron update
	rr = doReq(h, http.MethodPatch, "/api/v1/tasks/SYNC_LIBRARY_FILES/cron", tok, map[string]any{
		"cronExpression": "0 * * * *",
		"enabled":        true,
	})
	if rr.Code != 200 {
		t.Fatalf("PATCH /tasks/{type}/cron: %d %s", rr.Code, rr.Body)
	}
	var cronResp map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &cronResp)
	if cronResp["taskType"] != "SYNC_LIBRARY_FILES" || cronResp["enabled"] != true || cronResp["cronExpression"] != "0 * * * *" {
		t.Fatalf("unexpected cron config: %+v", cronResp)
	}
}

func TestMilestone2BookAndFileOps(t *testing.T) {
	srv, h, tok := setupAdmin(t)
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	lib1, err := srv.Store.CreateLibrary(context.Background(), model.CreateLibraryRequest{
		Name: "Lib1", Paths: []model.LibraryPath{{Path: dir1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	lib2, err := srv.Store.CreateLibrary(context.Background(), model.CreateLibraryRequest{
		Name: "Lib2", Paths: []model.LibraryPath{{Path: dir2}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Upload with pathId + disallowed extension rejection
	var badBuf bytes.Buffer
	mwBad := multipart.NewWriter(&badBuf)
	_ = mwBad.WriteField("libraryId", strconv.FormatInt(lib1.ID, 10))
	_ = mwBad.WriteField("pathId", strconv.FormatInt(lib1.Paths[0].ID, 10))
	fwBad, _ := mwBad.CreateFormFile("file", "evil.exe")
	_, _ = fwBad.Write([]byte("MZ"))
	_ = mwBad.Close()
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/files/upload", &badBuf)
	reqBad.Header.Set("Authorization", "Bearer "+tok)
	reqBad.Header.Set("Content-Type", mwBad.FormDataContentType())
	rrBad := httptest.NewRecorder()
	h.ServeHTTP(rrBad, reqBad)
	if rrBad.Code != 400 {
		t.Fatalf("expected 400 for disallowed extension, got %d %s", rrBad.Code, rrBad.Body)
	}

	var goodBuf bytes.Buffer
	mwGood := multipart.NewWriter(&goodBuf)
	_ = mwGood.WriteField("libraryId", strconv.FormatInt(lib1.ID, 10))
	_ = mwGood.WriteField("pathId", strconv.FormatInt(lib1.Paths[0].ID, 10))
	fwGood, _ := mwGood.CreateFormFile("file", "uploaded.epub")
	epubTmp := filepath.Join(t.TempDir(), "src.epub")
	buildTestEPUB(t, epubTmp)
	epubBytes, _ := os.ReadFile(epubTmp)
	_, _ = fwGood.Write(epubBytes)
	_ = mwGood.Close()
	reqGood := httptest.NewRequest(http.MethodPost, "/api/v1/files/upload", &goodBuf)
	reqGood.Header.Set("Authorization", "Bearer "+tok)
	reqGood.Header.Set("Content-Type", mwGood.FormDataContentType())
	rrGood := httptest.NewRecorder()
	h.ServeHTTP(rrGood, reqGood)
	if rrGood.Code != 200 {
		t.Fatalf("upload failed: %d %s", rrGood.Code, rrGood.Body)
	}
	var upResp struct {
		Imported []int64 `json:"imported"`
	}
	_ = json.Unmarshal(rrGood.Body.Bytes(), &upResp)
	if len(upResp.Imported) != 1 {
		t.Fatalf("expected 1 imported book, got %+v", upResp)
	}
	b1 := upResp.Imported[0]

	// 2. Move book via {moves: [{bookId, targetLibraryId, targetLibraryPathId}]}
	rr := doReq(h, http.MethodPost, "/api/v1/files/move", tok, map[string]any{
		"moves": []map[string]any{{
			"bookId":              b1,
			"targetLibraryId":     lib2.ID,
			"targetLibraryPathId": lib2.Paths[0].ID,
		}},
	})
	if rr.Code != 204 {
		t.Fatalf("files/move failed: %d %s", rr.Code, rr.Body)
	}
	movedPath := filepath.Join(dir2, "uploaded.epub")
	if _, err := os.Stat(movedPath); err != nil {
		t.Fatalf("expected file moved to %s: %v", movedPath, err)
	}

	// 3. Bulk upload cover via multipart form bookIds for 2 books + backup-cover
	p2 := filepath.Join(dir2, "second.epub")
	buildTestEPUB(t, p2)
	b2 := insertTestBook(t, srv.Store, lib2.ID, lib2.Paths[0].ID, p2, "second.epub", "Second", "h2")

	img := image.NewRGBA(image.Rect(0, 0, 20, 20))
	img.Set(0, 0, color.RGBA{R: 120, G: 80, B: 40, A: 255})
	var imgBuf bytes.Buffer
	_ = png.Encode(&imgBuf, img)

	var covBuf bytes.Buffer
	mwCov := multipart.NewWriter(&covBuf)
	_ = mwCov.WriteField("bookIds", fmt.Sprintf("%d,%d", b1, b2))
	fwCov, _ := mwCov.CreateFormFile("file", "cover.png")
	_, _ = fwCov.Write(imgBuf.Bytes())
	_ = mwCov.Close()
	reqCov := httptest.NewRequest(http.MethodPost, "/api/v1/books/bulk-upload-cover", &covBuf)
	reqCov.Header.Set("Authorization", "Bearer "+tok)
	reqCov.Header.Set("Content-Type", mwCov.FormDataContentType())
	rrCov := httptest.NewRecorder()
	h.ServeHTTP(rrCov, reqCov)
	if rrCov.Code != 204 {
		t.Fatalf("bulk-upload-cover failed: %d %s", rrCov.Code, rrCov.Body)
	}
	if !srv.Layout.HasCover(b1) || !srv.Layout.HasCover(b2) {
		t.Fatalf("expected both b1 and b2 to have covers saved")
	}

	// Overwrite cover with custom cover -> backup-cover should exist and serve
	rr = doReq(h, http.MethodPost, fmt.Sprintf("/api/v1/books/%d/generate-custom-cover", b1), tok, nil)
	if rr.Code != 204 {
		t.Fatalf("generate-custom-cover failed: %d %s", rr.Code, rr.Body)
	}
	rr = doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/media/book/%d/backup-cover", b1), tok, nil)
	if rr.Code != 200 || rr.Body.Len() == 0 {
		t.Fatalf("backup-cover failed: %d len=%d", rr.Code, rr.Body.Len())
	}

	// Non-destructive regenerate-cover on a book with missing file keeps existing cover
	rr = doReq(h, http.MethodPost, "/api/v1/books/regenerate-covers?missingOnly=true", tok, nil)
	if rr.Code != 204 {
		t.Fatalf("regenerate-covers?missingOnly=true failed: %d", rr.Code)
	}

	// 4. Attach & Detach
	subDir := t.TempDir()
	p3 := filepath.Join(subDir, "extra.pdf")
	buildMinimalPDF(t, p3)
	b3, err := srv.Store.InsertBook(context.Background(), store.BookInsert{
		LibraryID:     lib2.ID,
		LibraryPathID: &lib2.Paths[0].ID,
		Title:         "Extra PDF",
		File:          store.FileInsert{FileName: "extra.pdf", FilePath: p3, BookType: "PDF", Extension: ".pdf", FileSizeKb: 1, FileHash: "h3", IsBook: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	rr = doReq(h, http.MethodPost, fmt.Sprintf("/api/v1/books/%d/attach-file", b1), tok, map[string]any{
		"sourceBookIds": []int64{b3},
		"moveFiles":     true,
	})
	if rr.Code != 200 {
		t.Fatalf("attach-file failed: %d %s", rr.Code, rr.Body)
	}
	var attachResp struct {
		UpdatedBook          map[string]any `json:"updatedBook"`
		DeletedSourceBookIds []int64        `json:"deletedSourceBookIds"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &attachResp)
	if attachResp.UpdatedBook == nil || len(attachResp.DeletedSourceBookIds) != 1 || attachResp.DeletedSourceBookIds[0] != b3 {
		t.Fatalf("unexpected attach-file response: %s", rr.Body)
	}
	if _, err := os.Stat(filepath.Join(dir2, "extra.pdf")); err != nil {
		t.Fatalf("expected attached file moved into target dir: %v", err)
	}

	// Detach the attached PDF file
	files, _ := srv.Store.ListBookFiles(context.Background(), b1, nil)
	var pdfFileID int64
	for _, f := range files {
		if strings.EqualFold(f.BookType, "PDF") {
			pdfFileID = f.ID
		}
	}
	if pdfFileID == 0 {
		t.Fatalf("attached PDF file not found on b1")
	}
	rr = doReq(h, http.MethodPost, fmt.Sprintf("/api/v1/books/%d/files/%d/detach", b1, pdfFileID), tok, map[string]any{"copyMetadata": true})
	if rr.Code != 200 {
		t.Fatalf("detach failed: %d %s", rr.Code, rr.Body)
	}
	var detachResp struct {
		SourceBook map[string]any `json:"sourceBook"`
		NewBook    map[string]any `json:"newBook"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &detachResp)
	if detachResp.SourceBook == nil || detachResp.NewBook == nil {
		t.Fatalf("unexpected detach response: %s", rr.Body)
	}

	// 5. Delete books returns {deleted, failedFileDeletions}
	rr = doReq(h, http.MethodDelete, "/api/v1/books", tok, map[string]any{"bookIds": []int64{b2}})
	if rr.Code != 200 {
		t.Fatalf("DELETE /api/v1/books failed: %d %s", rr.Code, rr.Body)
	}
	var delResp model.SuccessResponse[any]
	_ = delResp
	var delBody struct {
		Deleted             []int64 `json:"deleted"`
		FailedFileDeletions []int64 `json:"failedFileDeletions"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &delBody); err != nil {
		t.Fatal(err)
	}
	if len(delBody.Deleted) != 1 || delBody.Deleted[0] != b2 || delBody.FailedFileDeletions == nil {
		t.Fatalf("unexpected delete response: %s", rr.Body)
	}
}

func TestMilestone2EmailPaginationBookmarksNotebookMetadataTask(t *testing.T) {
	srv, h, tok := setupAdmin(t)
	dir := t.TempDir()
	lib, err := srv.Store.CreateLibrary(context.Background(), model.CreateLibraryRequest{
		Name: "L", Paths: []model.LibraryPath{{Path: dir}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ep := filepath.Join(dir, "n.epub")
	buildTestEPUB(t, ep)
	bookID := insertTestBook(t, srv.Store, lib.ID, lib.Paths[0].ID, ep, "n.epub", "Notebook Book", "hn")

	// 1. Email Provider & Recipient DTO tags + PUT /{id}
	rr := doReq(h, http.MethodPost, "/api/v1/email/providers", tok, map[string]any{
		"name":            "Primary",
		"host":            "smtp.example.com",
		"port":            587,
		"username":        "u",
		"password":        "secret",
		"fromAddress":     "u@example.com",
		"auth":            true,
		"startTls":        true,
		"defaultProvider": true,
	})
	if rr.Code != 200 {
		t.Fatalf("create email provider: %d %s", rr.Code, rr.Body)
	}
	var prov map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &prov)
	if prov["auth"] != true || prov["startTls"] != true || prov["defaultProvider"] != true || int64(prov["userId"].(float64)) == 0 {
		t.Fatalf("unexpected email provider DTO: %+v", prov)
	}
	provID := int64(prov["id"].(float64))
	rr = doReq(h, http.MethodPut, fmt.Sprintf("/api/v1/email/providers/%d", provID), tok, map[string]any{
		"name": "UpdatedSMTP", "host": "smtp2.example.com", "port": 587, "auth": false, "startTls": true, "defaultProvider": true,
	})
	if rr.Code != 200 {
		t.Fatalf("PUT email provider: %d %s", rr.Code, rr.Body)
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &prov)
	if prov["name"] != "UpdatedSMTP" || prov["auth"] != false {
		t.Fatalf("PUT email provider did not update id=%d: %+v", provID, prov)
	}

	rr = doReq(h, http.MethodPost, "/api/v1/email/recipients", tok, map[string]any{
		"name": "Kindle", "email": "k@kindle.com", "defaultRecipient": true,
	})
	if rr.Code != 200 {
		t.Fatalf("create recipient: %d %s", rr.Code, rr.Body)
	}
	var rec map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &rec)
	if rec["defaultRecipient"] != true {
		t.Fatalf("expected defaultRecipient=true: %+v", rec)
	}

	// 2. Bookmarks & Annotations return 200 DTOs on PUT
	rr = doReq(h, http.MethodPost, "/api/v1/bookmarks", tok, map[string]any{
		"bookId": bookID, "title": "BM1", "cfi": "epubcfi(/6/2)", "pageNumber": 5, "color": "#ff0", "notes": "hello", "priority": 2,
	})
	if rr.Code != 200 {
		t.Fatalf("create bookmark: %d %s", rr.Code, rr.Body)
	}
	var bm map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &bm)
	bmID := int64(bm["id"].(float64))
	if int(bm["pageNumber"].(float64)) != 5 || int(bm["priority"].(float64)) != 2 {
		t.Fatalf("unexpected bookmark DTO: %+v", bm)
	}
	rr = doReq(h, http.MethodPut, fmt.Sprintf("/api/v1/bookmarks/%d", bmID), tok, map[string]any{
		"title": "BM1-edited", "priority": 1,
	})
	if rr.Code != 200 {
		t.Fatalf("PUT bookmark: %d %s", rr.Code, rr.Body)
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &bm)
	if bm["title"] != "BM1-edited" || int(bm["priority"].(float64)) != 1 {
		t.Fatalf("PUT bookmark response mismatch: %+v", bm)
	}

	rr = doReq(h, http.MethodPost, "/api/v1/annotations", tok, map[string]any{
		"bookId": bookID, "cfi": "epubcfi(/6/4)", "text": "highlight text", "color": "yellow", "style": "highlight",
	})
	if rr.Code != 200 {
		t.Fatalf("create annotation: %d %s", rr.Code, rr.Body)
	}
	var ann map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &ann)
	annID := int64(ann["id"].(float64))
	rr = doReq(h, http.MethodPut, fmt.Sprintf("/api/v1/annotations/%d", annID), tok, map[string]any{
		"note": "updated note",
	})
	if rr.Code != 200 {
		t.Fatalf("PUT annotation: %d %s", rr.Code, rr.Body)
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &ann)
	if ann["note"] != "updated note" || ann["text"] != "highlight text" {
		t.Fatalf("PUT annotation mismatch: %+v", ann)
	}

	// 3. Notebook filtering + VIA_DTO pagination
	rr = doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/notebook?types=BOOKMARK&bookId=%d&page=0&size=10", bookID), tok, nil)
	if rr.Code != 200 {
		t.Fatalf("GET /api/v1/notebook: %d %s", rr.Code, rr.Body)
	}
	var nbPage struct {
		Content []map[string]any `json:"content"`
		Page    map[string]any   `json:"page"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &nbPage)
	if nbPage.Page == nil || int(nbPage.Page["totalElements"].(float64)) != 1 || len(nbPage.Content) != 1 {
		t.Fatalf("unexpected notebook page: %s", rr.Body)
	}
	if nbPage.Content[0]["bookTitle"] != "Notebook Book" || nbPage.Content[0]["primaryBookType"] != "EPUB" {
		t.Fatalf("missing bookTitle/primaryBookType on notebook entry: %+v", nbPage.Content[0])
	}

	// 4. Audit logs & Reading sessions VIA_DTO pagination
	rr = doReq(h, http.MethodGet, "/api/v1/audit-logs?page=0&size=10", tok, nil)
	if rr.Code != 200 {
		t.Fatalf("GET /api/v1/audit-logs: %d %s", rr.Code, rr.Body)
	}
	var auditPage map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &auditPage)
	if _, ok := auditPage["page"]; !ok {
		t.Fatalf("expected nested page object on audit-logs: %s", rr.Body)
	}

	rr = doReq(h, http.MethodPost, "/api/v1/reading-sessions", tok, map[string]any{
		"bookId": bookID, "bookType": "EPUB", "durationSeconds": 120, "startProgress": 10.0, "endProgress": 25.0, "progressDelta": 15.0,
	})
	if rr.Code != 200 {
		t.Fatalf("create reading session: %d %s", rr.Code, rr.Body)
	}
	rr = doReq(h, http.MethodGet, fmt.Sprintf("/api/v1/reading-sessions/book/%d?page=0&size=5", bookID), tok, nil)
	if rr.Code != 200 {
		t.Fatalf("GET reading-sessions/book: %d %s", rr.Code, rr.Body)
	}
	var rsPage struct {
		Content []map[string]any `json:"content"`
		Page    map[string]any   `json:"page"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &rsPage)
	if rsPage.Page == nil || len(rsPage.Content) != 1 || rsPage.Content[0]["bookTitle"] != "Notebook Book" || rsPage.Content[0]["startTime"] == "" {
		t.Fatalf("unexpected reading-sessions/book page: %s", rr.Body)
	}

	// 5. Metadata review task {task: {id, proposals: [{proposalId, metadataJson}]}}
	_, err = srv.Store.DB.ExecContext(context.Background(), `INSERT INTO metadata_fetch_jobs (id, user_id, status) VALUES ('job-1', 1, 'COMPLETED')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = srv.Store.DB.ExecContext(context.Background(), `INSERT INTO metadata_fetch_proposals (job_id, book_id, provider, status, metadata_json) VALUES ('job-1', ?, 'Google', 'FETCHED', '{"title":"Fetched"}')`, bookID)
	if err != nil {
		t.Fatal(err)
	}
	rr = doReq(h, http.MethodGet, "/api/metadata/tasks/job-1", tok, nil)
	if rr.Code != 200 {
		t.Fatalf("GET /api/metadata/tasks/job-1: %d %s", rr.Code, rr.Body)
	}
	var mtResp struct {
		Task struct {
			ID        string `json:"id"`
			Proposals []struct {
				ProposalID   int64          `json:"proposalId"`
				MetadataJSON map[string]any `json:"metadataJson"`
			} `json:"proposals"`
		} `json:"task"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &mtResp); err != nil {
		t.Fatal(err)
	}
	if mtResp.Task.ID != "job-1" || len(mtResp.Task.Proposals) != 1 || mtResp.Task.Proposals[0].ProposalID == 0 || mtResp.Task.Proposals[0].MetadataJSON["title"] != "Fetched" {
		t.Fatalf("unexpected metadata task envelope: %s", rr.Body)
	}
}
