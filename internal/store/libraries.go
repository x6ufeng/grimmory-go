package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

func (s *Store) ListLibraries(ctx context.Context) ([]model.Library, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM library ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	var out []model.Library
	for _, id := range ids {
		lib, err := s.GetLibrary(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *lib)
	}
	if out == nil {
		out = []model.Library{}
	}
	return out, nil
}

func (s *Store) GetLibrary(ctx context.Context, id int64) (*model.Library, error) {
	lib := &model.Library{ID: id}
	var icon, iconType, pattern, org, src, sortJSON, fmtPri, allowed sql.NullString
	var watch bool
	err := s.DB.QueryRowContext(ctx, `SELECT name, icon, icon_type, file_naming_pattern, watch, format_priority, allowed_formats, organization_mode, metadata_source, sort_json
		FROM library WHERE id=?`, id).Scan(&lib.Name, &icon, &iconType, &pattern, &watch, &fmtPri, &allowed, &org, &src, &sortJSON)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	lib.Watch = watch
	lib.Icon = icon.String
	lib.IconType = iconType.String
	lib.FileNamingPattern = pattern.String
	lib.OrganizationMode = org.String
	lib.MetadataSource = src.String
	if sortJSON.Valid && sortJSON.String != "" {
		var v any
		_ = json.Unmarshal([]byte(sortJSON.String), &v)
		lib.Sort = v
	}
	if fmtPri.Valid && fmtPri.String != "" {
		_ = json.Unmarshal([]byte(fmtPri.String), &lib.FormatPriority)
	}
	if allowed.Valid && allowed.String != "" {
		_ = json.Unmarshal([]byte(allowed.String), &lib.AllowedFormats)
	}
	prows, err := s.DB.QueryContext(ctx, `SELECT id, library_id, path FROM library_path WHERE library_id=?`, id)
	if err != nil {
		return nil, err
	}
	defer prows.Close()
	for prows.Next() {
		var p model.LibraryPath
		if err := prows.Scan(&p.ID, &p.LibraryID, &p.Path); err != nil {
			return nil, err
		}
		lib.Paths = append(lib.Paths, p)
	}
	if lib.Paths == nil {
		lib.Paths = []model.LibraryPath{}
	}
	return lib, nil
}

func (s *Store) CreateLibrary(ctx context.Context, req model.CreateLibraryRequest) (*model.Library, error) {
	pri, _ := json.Marshal(req.FormatPriority)
	all, _ := json.Marshal(req.AllowedFormats)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO library (name, icon, icon_type, watch, format_priority, allowed_formats, organization_mode, metadata_source)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, req.Name, emptyNil(req.Icon), emptyNil(req.IconType), req.Watch, string(pri), string(all), emptyNil(req.OrganizationMode), emptyNil(req.MetadataSource))
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	for _, p := range req.Paths {
		path := strings.TrimSpace(p.Path)
		if path == "" {
			continue
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO library_path (library_id, path) VALUES (?, ?)`, id, path); err != nil {
			return nil, err
		}
	}
	if err := s.AssignLibraryToAllAdmins(ctx, id); err != nil {
		return nil, err
	}
	return s.GetLibrary(ctx, id)
}

func (s *Store) UpdateLibrary(ctx context.Context, id int64, req model.CreateLibraryRequest) (*model.Library, error) {
	if _, err := s.GetLibrary(ctx, id); err != nil {
		return nil, err
	}
	pri, _ := json.Marshal(req.FormatPriority)
	all, _ := json.Marshal(req.AllowedFormats)
	_, err := s.DB.ExecContext(ctx, `UPDATE library SET name=?, icon=?, icon_type=?, watch=?, format_priority=?, allowed_formats=?, organization_mode=?, metadata_source=? WHERE id=?`,
		req.Name, emptyNil(req.Icon), emptyNil(req.IconType), req.Watch, string(pri), string(all), emptyNil(req.OrganizationMode), emptyNil(req.MetadataSource), id)
	if err != nil {
		return nil, err
	}
	if req.Paths != nil {
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM library_path WHERE library_id=?`, id); err != nil {
			return nil, err
		}
		for _, p := range req.Paths {
			path := strings.TrimSpace(p.Path)
			if path == "" {
				continue
			}
			if _, err := s.DB.ExecContext(ctx, `INSERT INTO library_path (library_id, path) VALUES (?, ?)`, id, path); err != nil {
				return nil, err
			}
		}
	}
	return s.GetLibrary(ctx, id)
}

func (s *Store) SetFileNamingPattern(ctx context.Context, id int64, pattern string) (*model.Library, error) {
	if _, err := s.DB.ExecContext(ctx, `UPDATE library SET file_naming_pattern=? WHERE id=?`, pattern, id); err != nil {
		return nil, err
	}
	return s.GetLibrary(ctx, id)
}

func (s *Store) DeleteLibrary(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM library WHERE id=?`, id)
	return err
}

func emptyNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}
