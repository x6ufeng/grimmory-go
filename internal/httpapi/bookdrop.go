package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/bookdrop"
	"github.com/x6ufeng/grimmory-go/internal/metaapply"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/pathpattern"
	"github.com/x6ufeng/grimmory-go/internal/scan"
)

type bookdropSelection struct {
	SelectAll   bool    `json:"selectAll"`
	ExcludedIDs []int64 `json:"excludedIds"`
	SelectedIDs []int64 `json:"selectedIds"`
}

type bookdropFinalizeFile struct {
	FileID    int64              `json:"fileId"`
	LibraryID int64              `json:"libraryId"`
	PathID    int64              `json:"pathId"`
	Metadata  model.BookMetadata `json:"metadata"`
}

type bookdropFinalizeRequest struct {
	SelectAll        bool                   `json:"selectAll"`
	ExcludedIDs      []int64                `json:"excludedIds"`
	Files            []bookdropFinalizeFile `json:"files"`
	DefaultLibraryID int64                  `json:"defaultLibraryId"`
	DefaultPathID    int64                  `json:"defaultPathId"`
}

type bookdropFileResult struct {
	FileName string `json:"fileName"`
	Success  bool   `json:"success"`
	Message  string `json:"message"`
}

type bookdropFinalizeResult struct {
	TotalFiles            int                  `json:"totalFiles"`
	SuccessfullyImported  int                  `json:"successfullyImported"`
	Failed                int                  `json:"failed"`
	ProcessedAt           string               `json:"processedAt"`
	Results               []bookdropFileResult `json:"results"`
}

type bookdropPatternRequest struct {
	Pattern     string  `json:"pattern"`
	SelectAll   bool    `json:"selectAll"`
	ExcludedIDs []int64 `json:"excludedIds"`
	SelectedIDs []int64 `json:"selectedIds"`
	Preview     bool    `json:"preview"`
}

type bookdropBulkEditRequest struct {
	Fields         map[string]any `json:"fields"`
	EnabledFields  []string       `json:"enabledFields"`
	MergeArrays    bool           `json:"mergeArrays"`
	SelectAll      bool           `json:"selectAll"`
	ExcludedIDs    []int64        `json:"excludedIds"`
	SelectedIDs    []int64        `json:"selectedIds"`
}

func (s *Server) listBookdrop(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 50)
	if size <= 0 {
		size = 50
	}
	if size > 200 {
		size = 200
	}
	status := r.URL.Query().Get("status")
	items, total, err := s.Store.ListBookdropPage(r.Context(), status, page, size)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, model.NewNestedPage(items, total, page, size))
}

func (s *Server) bookdropNotify(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	writeJSON(w, 200, s.bookdropSummary(r.Context()))
}

func (s *Server) bookdropSummary(ctx context.Context) map[string]any {
	pending, _ := s.Store.CountBookdrop(ctx, "PENDING_REVIEW")
	total, _ := s.Store.CountBookdrop(ctx, "")
	return map[string]any{
		"pendingCount":  pending,
		"totalCount":    total,
		"lastUpdatedAt": time.Now().UTC().Format(time.RFC3339),
	}
}

func (s *Server) broadcastBookdrop() {
	if s.Hub == nil {
		return
	}
	summary := s.bookdropSummary(context.Background())
	s.broadcastToPermissions("/user/queue/bookdrop-file", summary, "admin", "manageLibrary", "accessBookdrop")
}

func (s *Server) rescanBookdrop(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	_, _ = scan.Bookdrop(r.Context(), s.Store, s.Layout)
	s.broadcastBookdrop()
	w.WriteHeader(http.StatusOK)
}

func (s *Server) discardBookdropFiles(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	var body bookdropSelection
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	ids, err := s.Store.ResolveBookdropIDs(r.Context(), body.SelectAll, body.ExcludedIDs, body.SelectedIDs)
	if err != nil {
		storeErr(w, err)
		return
	}
	files, err := s.Store.ListBookdropByIDs(r.Context(), ids)
	if err != nil {
		storeErr(w, err)
		return
	}
	if s.Watcher != nil {
		s.Watcher.PauseBookdrop()
		defer s.Watcher.ResumeBookdrop()
	}
	for _, f := range files {
		if f.FilePath != "" {
			_ = os.Remove(f.FilePath)
		}
	}
	if err := s.Store.DeleteBookdrops(r.Context(), ids); err != nil {
		storeErr(w, err)
		return
	}
	s.broadcastBookdrop()
	w.WriteHeader(http.StatusOK)
}

func (s *Server) finalizeBookdrop(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	var body bookdropFinalizeRequest
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	metaByID := map[int64]bookdropFinalizeFile{}
	for _, f := range body.Files {
		metaByID[f.FileID] = f
	}
	var ids []int64
	var err error
	if body.SelectAll {
		ids, err = s.Store.ResolveBookdropIDs(r.Context(), true, body.ExcludedIDs, nil)
	} else {
		ids = make([]int64, 0, len(body.Files))
		for _, f := range body.Files {
			ids = append(ids, f.FileID)
		}
	}
	if err != nil {
		storeErr(w, err)
		return
	}
	if s.Watcher != nil {
		s.Watcher.PauseBookdrop()
		defer s.Watcher.ResumeBookdrop()
	}
	result := bookdropFinalizeResult{
		ProcessedAt: time.Now().UTC().Format(time.RFC3339),
		Results:     []bookdropFileResult{},
	}
	for _, id := range ids {
		f, gerr := s.Store.GetBookdrop(r.Context(), id)
		if gerr != nil || f == nil {
			result.Failed++
			result.TotalFiles++
			result.Results = append(result.Results, bookdropFileResult{
				FileName: "unknown", Success: false, Message: "File not found in bookdrop",
			})
			continue
		}
		fileReq, hasReq := metaByID[id]
		libID := body.DefaultLibraryID
		pathID := body.DefaultPathID
		origMD := bookdropMetadataFromAny(f.OriginalMetadata)
		fetchedMD := bookdropMetadataFromAny(f.FetchedMetadata)
		baseMD := metaapply.Apply(origMD, fetchedMD, metaapply.Locks{}, metaapply.Options{ReplaceMode: metaapply.ReplaceWhenProvided})
		var md model.BookMetadata
		if hasReq {
			if fileReq.LibraryID != 0 {
				libID = fileReq.LibraryID
			}
			if fileReq.PathID != 0 {
				pathID = fileReq.PathID
			}
			md = metaapply.Apply(baseMD, fileReq.Metadata, metaapply.Locks{}, metaapply.Options{ReplaceMode: metaapply.ReplaceWhenProvided})
		} else {
			md = baseMD
		}
		if u, ok := currentUser(r); ok && libID > 0 && !s.userCanAccessLibrary(r.Context(), u, libID) {
			result.Failed++
			result.TotalFiles++
			result.Results = append(result.Results, bookdropFileResult{
				FileName: f.FileName, Success: false, Message: "Forbidden",
			})
			continue
		}
		fr := s.finalizeOneBookdrop(r.Context(), f, libID, pathID, md)
		result.Results = append(result.Results, fr)
		result.TotalFiles++
		if fr.Success {
			result.SuccessfullyImported++
		} else {
			result.Failed++
		}
	}
	s.broadcastBookdrop()
	writeJSON(w, 200, result)
}

func (s *Server) finalizeOneBookdrop(ctx context.Context, f *model.BookdropFile, libraryID, pathID int64, md model.BookMetadata) bookdropFileResult {
	if libraryID == 0 {
		return bookdropFileResult{FileName: f.FileName, Success: false, Message: "libraryId is required"}
	}
	lib, err := s.Store.GetLibrary(ctx, libraryID)
	if err != nil || lib == nil {
		return bookdropFileResult{FileName: f.FileName, Success: false, Message: "Library not found"}
	}
	libRoot := ""
	var pathPtr *int64
	for i := range lib.Paths {
		if pathID == 0 || lib.Paths[i].ID == pathID {
			libRoot = lib.Paths[i].Path
			id := lib.Paths[i].ID
			pathPtr = &id
			break
		}
	}
	if libRoot == "" {
		return bookdropFileResult{FileName: f.FileName, Success: false, Message: "Library path not found"}
	}
	src := f.FilePath
	if _, err := os.Stat(src); err != nil {
		_ = s.Store.DeleteBookdrop(ctx, f.ID)
		return bookdropFileResult{FileName: f.FileName, Success: false, Message: "Source file does not exist in bookdrop folder"}
	}
	if md.Title == "" {
		base := filepath.Base(src)
		md.Title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	pattern := strings.TrimSpace(lib.FileNamingPattern)
	if pattern == "" {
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
		ISBN13: md.Isbn13, ISBN10: md.Isbn10, CurrentFilename: filepath.Base(src),
	})
	target, err := pathpattern.SafeJoin(libRoot, rel)
	if err != nil {
		return bookdropFileResult{FileName: f.FileName, Success: false, Message: err.Error()}
	}
	if _, err := os.Stat(target); err == nil {
		return bookdropFileResult{FileName: filepath.Base(target), Success: false, Message: "File already exists in the library '" + lib.Name + "'"}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return bookdropFileResult{FileName: f.FileName, Success: false, Message: err.Error()}
	}
	s.suppressWatchPath(target)
	if err := copyFileBytes(src, target); err != nil {
		return bookdropFileResult{FileName: f.FileName, Success: false, Message: "Copy failed: " + err.Error()}
	}
	bookID, err := scan.ImportOne(ctx, s.Store, s.Layout, libraryID, pathPtr, target)
	if err != nil {
		_ = os.Remove(target)
		return bookdropFileResult{FileName: f.FileName, Success: false, Message: "Import failed: " + err.Error()}
	}
	_ = s.Store.ReplaceMetadata(ctx, bookID, md, true)
	if !s.Layout.HasCover(bookID) && strings.TrimSpace(md.ThumbnailURL) != "" {
		if fetched, ferr := s.fetchSafeURL(ctx, md.ThumbnailURL, 15<<20); ferr == nil && len(fetched) > 0 {
			if h, herr := s.Layout.SaveCover(bookID, bytes.NewReader(fetched)); herr == nil {
				_ = s.Store.SetCoverHash(ctx, bookID, h)
			}
		}
	}
	_ = os.Remove(src)
	_ = s.Store.DeleteBookdrop(ctx, f.ID)
	if book, err := s.Store.GetBook(ctx, bookID, 0); err == nil && book != nil {
		s.broadcastBookAdd(book)
	}
	return bookdropFileResult{FileName: filepath.Base(target), Success: true, Message: "Imported successfully"}
}

func (s *Server) extractBookdropPattern(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	var body bookdropPatternRequest
	if err := readJSON(r, &body); err != nil || strings.TrimSpace(body.Pattern) == "" {
		writeErr(w, 400, "pattern is required")
		return
	}
	ids, err := s.Store.ResolveBookdropIDs(r.Context(), body.SelectAll, body.ExcludedIDs, body.SelectedIDs)
	if err != nil {
		storeErr(w, err)
		return
	}
	files, err := s.Store.ListBookdropByIDs(r.Context(), ids)
	if err != nil {
		storeErr(w, err)
		return
	}
	work := files
	if body.Preview && len(work) > 5 {
		work = work[:5]
	}
	type fileResult struct {
		FileID            int64               `json:"fileId"`
		FileName          string              `json:"fileName"`
		Success           bool                `json:"success"`
		ExtractedMetadata *model.BookMetadata `json:"extractedMetadata"`
		ErrorMessage      *string             `json:"errorMessage"`
	}
	results := make([]fileResult, 0, len(work))
	okCount := 0
	for _, f := range work {
		extracted, err := bookdrop.ExtractFromFilename(f.FileName, body.Pattern)
		fr := fileResult{FileID: f.ID, FileName: f.FileName}
		if err != nil {
			msg := err.Error()
			fr.ErrorMessage = &msg
		} else if extracted == nil {
			msg := "Pattern did not match filename structure. Check if the pattern aligns with the filename format."
			fr.ErrorMessage = &msg
		} else {
			fr.Success = true
			fr.ExtractedMetadata = extracted
			okCount++
			if !body.Preview {
				cur := bookdropMetadataFromAny(f.FetchedMetadata)
				bookdrop.MergeMetadata(&cur, extracted)
				_ = s.Store.SetBookdropFetchedMetadata(r.Context(), f.ID, cur)
			}
		}
		results = append(results, fr)
	}
	writeJSON(w, 200, map[string]any{
		"totalFiles":            len(ids),
		"successfullyExtracted": okCount,
		"failed":                len(work) - okCount,
		"results":               results,
	})
}

func (s *Server) bulkEditBookdrop(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	var body bookdropBulkEditRequest
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	ids, err := s.Store.ResolveBookdropIDs(r.Context(), body.SelectAll, body.ExcludedIDs, body.SelectedIDs)
	if err != nil {
		storeErr(w, err)
		return
	}
	enabled := map[string]bool{}
	for _, f := range body.EnabledFields {
		enabled[f] = true
	}
	updates := bookdropMetadataFromMap(body.Fields)
	success, failed := 0, 0
	for _, id := range ids {
		f, err := s.Store.GetBookdrop(r.Context(), id)
		if err != nil || f == nil {
			failed++
			continue
		}
		cur := bookdropMetadataFromAny(f.FetchedMetadata)
		applyBookdropBulkFields(&cur, updates, enabled, body.MergeArrays)
		if err := s.Store.SetBookdropFetchedMetadata(r.Context(), id, cur); err != nil {
			failed++
			continue
		}
		success++
	}
	writeJSON(w, 200, map[string]any{
		"totalFiles":           len(ids),
		"successfullyUpdated":  success,
		"failed":               failed,
	})
}

func (s *Server) deleteBookdropFile(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireBookdrop(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	f, err := s.Store.GetBookdrop(r.Context(), id)
	if err == nil && f != nil && f.FilePath != "" {
		_ = os.Remove(f.FilePath)
	}
	if err := s.Store.DeleteBookdrop(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	s.broadcastBookdrop()
	w.WriteHeader(http.StatusOK)
}

func (s *Server) bookdropCover(w http.ResponseWriter, r *http.Request) {
	id, _ := pathInt64(r, "bookdropId")
	f, err := s.Store.GetBookdrop(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	info, err := metadataparse(f.FilePath)
	if err != nil || len(info) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(info))
	_, _ = w.Write(info)
}

func (s *Server) requireBookdrop(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	u, ok := requireUser(w, r)
	if !ok {
		return u, false
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessBookdrop {
		writeErr(w, 403, "Forbidden")
		return u, false
	}
	return u, true
}

func bookdropMetadataFromAny(v any) model.BookMetadata {
	if v == nil {
		return model.BookMetadata{}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return model.BookMetadata{}
	}
	var md model.BookMetadata
	_ = json.Unmarshal(b, &md)
	return md
}

func bookdropMetadataFromMap(m map[string]any) model.BookMetadata {
	if m == nil {
		return model.BookMetadata{}
	}
	b, _ := json.Marshal(m)
	var md model.BookMetadata
	_ = json.Unmarshal(b, &md)
	return md
}

func applyBookdropBulkFields(cur *model.BookMetadata, updates model.BookMetadata, enabled map[string]bool, mergeArrays bool) {
	if enabled["seriesName"] && updates.SeriesName != "" {
		cur.SeriesName = updates.SeriesName
	}
	if enabled["seriesTotal"] && updates.SeriesTotal != nil {
		cur.SeriesTotal = updates.SeriesTotal
	}
	if enabled["publisher"] && updates.Publisher != "" {
		cur.Publisher = updates.Publisher
	}
	if enabled["language"] && updates.Language != "" {
		cur.Language = updates.Language
	}
	if enabled["authors"] && updates.Authors != nil {
		cur.Authors = mergeStringLists(cur.Authors, updates.Authors, mergeArrays)
	}
	if enabled["categories"] && updates.Categories != nil {
		cur.Categories = mergeStringLists(cur.Categories, updates.Categories, mergeArrays)
	}
	if enabled["moods"] && updates.Moods != nil {
		cur.Moods = mergeStringLists(cur.Moods, updates.Moods, mergeArrays)
	}
	if enabled["tags"] && updates.Tags != nil {
		cur.Tags = mergeStringLists(cur.Tags, updates.Tags, mergeArrays)
	}
}

func mergeStringLists(cur, neu []string, merge bool) []string {
	if !merge || cur == nil {
		return append([]string{}, neu...)
	}
	out := append([]string{}, cur...)
	seen := map[string]bool{}
	for _, v := range out {
		seen[strings.ToLower(v)] = true
	}
	for _, v := range neu {
		k := strings.ToLower(v)
		if !seen[k] {
			out = append(out, v)
			seen[k] = true
		}
	}
	return out
}
