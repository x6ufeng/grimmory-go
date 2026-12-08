package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"os"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/sidecar"
)

func (s *Server) importSidecar(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	id, _ := pathInt64(r, "bookId")
	u, _ := currentUser(r)
	if _, err := s.Store.GetBook(r.Context(), id, u.ID); err != nil {
		storeErr(w, err)
		return
	}
	f, err := s.Store.GetPrimaryFile(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	doc, err := sidecar.Read(f.FilePath)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, 404, "No sidecar file found for book")
			return
		}
		storeErr(w, err)
		return
	}
	md := sidecar.ToModel(doc)
	md.BookID = id
	if md.Title == "" && len(md.Authors) == 0 && md.Isbn13 == "" {
		writeErr(w, 400, "Sidecar metadata is empty")
		return
	}
	if err := s.Store.ReplaceMetadata(r.Context(), id, md, true); err != nil {
		storeErr(w, err)
		return
	}
	if coverBytes, err := sidecar.ReadCover(f.FilePath, doc); err == nil && len(coverBytes) > 0 {
		if h, err := s.Layout.SaveCover(id, bytes.NewReader(coverBytes)); err == nil {
			_ = s.Store.SetCoverHash(r.Context(), id, h)
			s.broadcastCoverUpdate(id, h)
		}
	}
	s.persistMetadataToDisk(r.Context(), id, md)
	_ = s.moveBookToLibraryPattern(r.Context(), id, md)
	if b, err := s.Store.GetBook(r.Context(), id, u.ID); err == nil {
		s.broadcastBookUpdate(b)
	}
	writeJSON(w, 200, map[string]string{"message": "Sidecar metadata imported successfully"})
}

func (s *Server) bulkExportSidecars(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	libraryID, err := pathInt64(r, "libraryId")
	if err != nil || libraryID == 0 {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	if _, err := s.Store.GetLibrary(r.Context(), libraryID); err != nil {
		storeErr(w, err)
		return
	}
	u, _ := currentUser(r)
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, &libraryID, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	ps := s.persistenceSettings(r.Context())
	exported := 0
	for _, b := range books {
		f, err := s.Store.GetPrimaryFile(r.Context(), b.ID)
		if err != nil {
			continue
		}
		md := model.BookMetadata{BookID: b.ID}
		if b.Metadata != nil {
			md = *b.Metadata
			md.BookID = b.ID
		}
		var coverBytes []byte
		if ps.SidecarSettings.IncludeCoverFile {
			coverBytes = s.loadCoverJPEG(b.ID)
		}
		if _, err := sidecar.WriteWithCover(f.FilePath, md, coverBytes, ps.SidecarSettings.IncludeCoverFile); err != nil {
			slog.Warn("bulk sidecar export failed", "bookId", b.ID, "err", err)
			continue
		}
		exported++
	}
	writeJSON(w, 200, map[string]any{
		"message":  "Bulk export completed",
		"exported": exported,
	})
}

func (s *Server) bulkImportSidecars(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireMetadataEdit(w, r); !ok {
		return
	}
	libraryID, err := pathInt64(r, "libraryId")
	if err != nil || libraryID == 0 {
		writeErr(w, 400, "invalid libraryId")
		return
	}
	if _, err := s.Store.GetLibrary(r.Context(), libraryID); err != nil {
		storeErr(w, err)
		return
	}
	u, _ := currentUser(r)
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, &libraryID, "", 0, 0, "")
	if err != nil {
		storeErr(w, err)
		return
	}
	imported := 0
	for _, b := range books {
		f, err := s.Store.GetPrimaryFile(r.Context(), b.ID)
		if err != nil {
			continue
		}
		doc, err := sidecar.Read(f.FilePath)
		if err != nil {
			continue
		}
		md := sidecar.ToModel(doc)
		md.BookID = b.ID
		if md.Title == "" && len(md.Authors) == 0 && md.Isbn13 == "" && md.Isbn10 == "" {
			continue
		}
		if err := s.Store.ReplaceMetadata(r.Context(), b.ID, md, true); err != nil {
			slog.Warn("bulk sidecar import failed", "bookId", b.ID, "err", err)
			continue
		}
		if coverBytes, err := sidecar.ReadCover(f.FilePath, doc); err == nil && len(coverBytes) > 0 {
			if h, err := s.Layout.SaveCover(b.ID, bytes.NewReader(coverBytes)); err == nil {
				_ = s.Store.SetCoverHash(r.Context(), b.ID, h)
				s.broadcastCoverUpdate(b.ID, h)
			}
		}
		s.persistMetadataToDisk(r.Context(), b.ID, md)
		_ = s.moveBookToLibraryPattern(r.Context(), b.ID, md)
		if updated, err := s.Store.GetBook(r.Context(), b.ID, u.ID); err == nil {
			s.broadcastBookUpdate(updated)
		}
		imported++
	}
	writeJSON(w, 200, map[string]any{
		"message":  "Bulk import completed",
		"imported": imported,
	})
}
