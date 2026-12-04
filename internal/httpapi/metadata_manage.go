package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
)

type metadataManageConsolidateRequest struct {
	MetadataType   string   `json:"metadataType"`
	TargetValues   []string `json:"targetValues"`
	ValuesToMerge  []string `json:"valuesToMerge"`
	SelectAll      bool     `json:"selectAll"`
	Search         string   `json:"search"`
	ExcludedValues []string `json:"excludedValues"`
}

type metadataManageDeleteRequest struct {
	MetadataType   string   `json:"metadataType"`
	ValuesToDelete []string `json:"valuesToDelete"`
	SelectAll      bool     `json:"selectAll"`
	Search         string   `json:"search"`
	ExcludedValues []string `json:"excludedValues"`
}

func (s *Server) consolidateMetadata(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireLibraryManage(w, r); !ok {
		return
	}
	var body metadataManageConsolidateRequest
	if err := readJSON(r, &body); err != nil || strings.TrimSpace(body.MetadataType) == "" {
		writeErr(w, 400, "metadataType is required")
		return
	}
	values := body.ValuesToMerge
	if body.SelectAll {
		all, err := s.Store.ListMetadataNames(r.Context(), body.MetadataType, body.Search)
		if err != nil {
			storeErr(w, err)
			return
		}
		excl := map[string]bool{}
		for _, v := range body.ExcludedValues {
			excl[strings.ToLower(v)] = true
		}
		values = nil
		for _, v := range all {
			if excl[strings.ToLower(v)] {
				continue
			}
			values = append(values, v)
		}
	}
	affected, err := s.Store.BookIDsWithMetadataNames(r.Context(), body.MetadataType, values)
	if err != nil {
		storeErr(w, err)
		return
	}
	if err := s.Store.ConsolidateMetadataNames(r.Context(), body.MetadataType, body.TargetValues, values); err != nil {
		storeErr(w, err)
		return
	}
	s.persistBooksAfterManage(r.Context(), affected)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteMetadataValues(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireLibraryManage(w, r); !ok {
		return
	}
	var body metadataManageDeleteRequest
	if err := readJSON(r, &body); err != nil || strings.TrimSpace(body.MetadataType) == "" {
		writeErr(w, 400, "metadataType is required")
		return
	}
	values := body.ValuesToDelete
	if body.SelectAll {
		all, err := s.Store.ListMetadataNames(r.Context(), body.MetadataType, body.Search)
		if err != nil {
			storeErr(w, err)
			return
		}
		excl := map[string]bool{}
		for _, v := range body.ExcludedValues {
			excl[strings.ToLower(v)] = true
		}
		values = nil
		for _, v := range all {
			if excl[strings.ToLower(v)] {
				continue
			}
			values = append(values, v)
		}
	}
	affected, err := s.Store.BookIDsWithMetadataNames(r.Context(), body.MetadataType, values)
	if err != nil {
		storeErr(w, err)
		return
	}
	if err := s.Store.DeleteMetadataNames(r.Context(), body.MetadataType, values); err != nil {
		storeErr(w, err)
		return
	}
	s.persistBooksAfterManage(r.Context(), affected)
	w.WriteHeader(http.StatusNoContent)
}

// persistBooksAfterManage rewrites on-disk tags (when enabled) and optionally
// moves files to the library naming pattern — matching MetadataManagementService.writeMetadataToFile.
func (s *Server) persistBooksAfterManage(ctx context.Context, bookIDs []int64) {
	for _, id := range bookIDs {
		book, err := s.Store.GetBook(ctx, id, 0)
		if err != nil || book == nil || book.Metadata == nil {
			continue
		}
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					slog.Warn("persist after manage panic", "bookId", id, "panic", rec)
				}
			}()
			s.persistMetadataToDisk(ctx, id, *book.Metadata)
		}()
	}
}
