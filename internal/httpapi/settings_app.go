package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/metadata"
)

// settingAlias maps every name the Angular client or the original Java
// backend might send (enum name, db key, or camelCase field) onto the
// camelCase AppSettings JSON field the frontend reads back.
var settingAliases = map[string]string{
	"OIDC_PROVIDER_DETAILS": "oidcProviderDetails", "oidc_provider_details": "oidcProviderDetails", "oidcProviderDetails": "oidcProviderDetails",
	"OIDC_PROVIDER_CLIENT_SECRET": "oidcProviderClientSecret", "oidc_provider_client_secret": "oidcProviderClientSecret", "oidcProviderClientSecret": "oidcProviderClientSecret",
	"OIDC_REDIRECT_URIS": "oidcRedirectUris", "oidc_redirect_uris": "oidcRedirectUris", "oidcRedirectUris": "oidcRedirectUris",
	"OIDC_ENABLED": "oidcEnabled", "oidc_enabled": "oidcEnabled", "oidcEnabled": "oidcEnabled",
	"OIDC_AUTO_PROVISION_DETAILS": "oidcAutoProvisionDetails", "oidc_auto_provision_details": "oidcAutoProvisionDetails", "oidcAutoProvisionDetails": "oidcAutoProvisionDetails",
	"OIDC_SESSION_DURATION_HOURS": "oidcSessionDurationHours", "oidc_session_duration_hours": "oidcSessionDurationHours", "oidcSessionDurationHours": "oidcSessionDurationHours",
	"OIDC_GROUP_SYNC_MODE": "oidcGroupSyncMode", "oidc_group_sync_mode": "oidcGroupSyncMode", "oidcGroupSyncMode": "oidcGroupSyncMode",
	"OIDC_FORCE_ONLY_MODE": "oidcForceOnlyMode", "oidc_force_only_mode": "oidcForceOnlyMode", "oidcForceOnlyMode": "oidcForceOnlyMode",
	"KOBO_SETTINGS": "koboSettings", "kobo_settings": "koboSettings", "koboSettings": "koboSettings",
	"OPDS_SERVER_ENABLED": "opdsServerEnabled", "opds_server_enabled": "opdsServerEnabled", "opdsServerEnabled": "opdsServerEnabled",
	"KOMGA_API_ENABLED": "komgaApiEnabled", "komga_api_enabled": "komgaApiEnabled", "komgaApiEnabled": "komgaApiEnabled",
	"KOMGA_GROUP_UNKNOWN": "komgaGroupUnknown", "komga_group_unknown": "komgaGroupUnknown", "komgaGroupUnknown": "komgaGroupUnknown",
	"LIBRARY_METADATA_REFRESH_OPTIONS": "libraryMetadataRefreshOptions", "library_metadata_refresh_options": "libraryMetadataRefreshOptions", "libraryMetadataRefreshOptions": "libraryMetadataRefreshOptions",
	"METADATA_PROVIDER_SETTINGS": "metadataProviderSettings", "metadata_provider_settings": "metadataProviderSettings", "metadataProviderSettings": "metadataProviderSettings",
	"METADATA_MATCH_WEIGHTS": "metadataMatchWeights", "metadata_match_weights": "metadataMatchWeights", "metadataMatchWeights": "metadataMatchWeights",
	"METADATA_PERSISTENCE_SETTINGS": "metadataPersistenceSettings", "metadata_persistence_settings_v2": "metadataPersistenceSettings", "metadata_persistence_settings": "metadataPersistenceSettings", "metadataPersistenceSettings": "metadataPersistenceSettings",
	"METADATA_PUBLIC_REVIEWS_SETTINGS": "metadataPublicReviewsSettings", "metadata_public_reviews_settings": "metadataPublicReviewsSettings", "metadataPublicReviewsSettings": "metadataPublicReviewsSettings",
	"METADATA_DOWNLOAD_ON_BOOKDROP": "metadataDownloadOnBookdrop", "metadata_download_on_bookdrop": "metadataDownloadOnBookdrop", "metadataDownloadOnBookdrop": "metadataDownloadOnBookdrop",
	"METADATA_PROVIDER_SPECIFIC_FIELDS": "metadataProviderSpecificFields", "metadata_provider_specific_fields": "metadataProviderSpecificFields", "metadataProviderSpecificFields": "metadataProviderSpecificFields",
	"QUICK_BOOK_MATCH": "defaultMetadataRefreshOptions", "quick_book_match": "defaultMetadataRefreshOptions", "defaultMetadataRefreshOptions": "defaultMetadataRefreshOptions",
	"UPLOAD_FILE_PATTERN": "uploadPattern", "upload_file_pattern": "uploadPattern", "uploadPattern": "uploadPattern",
	"MOVE_FILE_PATTERN": "moveFilePattern", "move_file_pattern": "moveFilePattern", "moveFilePattern": "moveFilePattern",
	"COVER_CROPPING_SETTINGS": "coverCroppingSettings", "cover_cropping_settings": "coverCroppingSettings", "coverCroppingSettings": "coverCroppingSettings",
	"AUTO_BOOK_SEARCH": "autoBookSearch", "auto_book_search": "autoBookSearch", "autoBookSearch": "autoBookSearch",
	"SIMILAR_BOOK_RECOMMENDATION": "similarBookRecommendation", "similar_book_recommendation": "similarBookRecommendation", "similarBookRecommendation": "similarBookRecommendation",
	"PDF_CACHE_SIZE_IN_MB": "pdfCacheSizeInMb", "pdf_cache_size_in_mb": "pdfCacheSizeInMb", "pdfCacheSizeInMb": "pdfCacheSizeInMb",
	"MAX_FILE_UPLOAD_SIZE_IN_MB": "maxFileUploadSizeInMb", "max_file_upload_size_in_mb": "maxFileUploadSizeInMb", "maxFileUploadSizeInMb": "maxFileUploadSizeInMb",
	"SIDEBAR_LIBRARY_SORTING": "sidebarLibrarySorting", "sidebar_library_sorting": "sidebarLibrarySorting",
	"SIDEBAR_SHELF_SORTING": "sidebarShelfSorting", "sidebar_shelf_sorting": "sidebarShelfSorting",
}

type settingRequest struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
	// Also accept the older {key, newValue} shape if a client sends it.
	Key      string `json:"key"`
	NewValue any    `json:"newValue"`
}

func normalizeSettingName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if mapped, ok := settingAliases[name]; ok {
		return mapped
	}
	return name
}

func (s *Server) loadAppSettings(ctx context.Context) (map[string]any, error) {
	raw, err := s.Store.ListAppSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for k, v := range raw {
		out[normalizeSettingName(k)] = v
	}
	return s.enrichAppSettings(ctx, out), nil
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	settings, err := s.loadAppSettings(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	if !u.Permissions.Admin {
		delete(settings, "oidcProviderClientSecret")
		if mps := asMap(settings["metadataProviderSettings"]); mps != nil {
			redacted := make(map[string]any, len(mps))
			for prov, raw := range mps {
				pm := asMap(raw)
				if pm == nil {
					redacted[prov] = raw
					continue
				}
				cp := make(map[string]any, len(pm))
				for k, v := range pm {
					if k == "apiKey" || k == "cookie" {
						continue
					}
					cp[k] = v
				}
				redacted[prov] = cp
			}
			settings["metadataProviderSettings"] = redacted
		}
	}
	writeJSON(w, 200, settings)
}

func isMetadataSettingKey(name string) bool {
	return strings.HasPrefix(name, "metadata") ||
		name == "defaultMetadataRefreshOptions" ||
		name == "libraryMetadataRefreshOptions" ||
		name == "coverCroppingSettings" ||
		name == "autoBookSearch"
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageGlobalPreferences && !u.Permissions.CanManageMetadataConfig {
		writeErr(w, 403, "Forbidden")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	updates, err := parseSettingUpdates(body)
	if err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if len(updates) == 0 {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanManageGlobalPreferences {
		for name := range updates {
			if !isMetadataSettingKey(name) {
				writeErr(w, 403, "Forbidden")
				return
			}
		}
	}
	for name, value := range updates {
		if name == "diskType" {
			continue // diskType is derived from DISK_TYPE, not stored
		}
		if err := s.Store.PutAppSetting(r.Context(), name, value); err != nil {
			storeErr(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseSettingUpdates(body []byte) (map[string]any, error) {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	out := map[string]any{}
	if body[0] == '[' {
		var reqs []settingRequest
		if err := json.Unmarshal(body, &reqs); err != nil {
			return nil, err
		}
		for _, req := range reqs {
			name := firstNonEmpty(req.Name, req.Key)
			val := req.Value
			if val == nil {
				val = req.NewValue
			}
			name = normalizeSettingName(name)
			if name == "" {
				continue
			}
			out[name] = val
		}
		return out, nil
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	for k, v := range raw {
		out[normalizeSettingName(k)] = v
	}
	return out, nil
}

func (s *Server) enrichAppSettings(ctx context.Context, settings map[string]any) map[string]any {
	if settings == nil {
		settings = map[string]any{}
	}

	disk := strings.ToUpper(strings.TrimSpace(s.Cfg.DiskType))
	if disk == "" {
		disk = "LOCAL"
	}
	settings["diskType"] = disk
	settings["remoteAuthEnabled"] = s.Cfg.RemoteAuth.Enabled

	if _, ok := settings["autoBookSearch"]; !ok {
		settings["autoBookSearch"] = false
	}
	if _, ok := settings["similarBookRecommendation"]; !ok {
		settings["similarBookRecommendation"] = true
	}
	if _, ok := settings["opdsServerEnabled"]; !ok {
		settings["opdsServerEnabled"] = false
	}
	if _, ok := settings["komgaApiEnabled"]; !ok {
		settings["komgaApiEnabled"] = false
	}
	if _, ok := settings["komgaGroupUnknown"]; !ok {
		settings["komgaGroupUnknown"] = true
	}
	if _, ok := settings["metadataDownloadOnBookdrop"]; !ok {
		settings["metadataDownloadOnBookdrop"] = true
	}
	if _, ok := settings["oidcEnabled"]; !ok {
		settings["oidcEnabled"] = false
	}
	if _, ok := settings["oidcForceOnlyMode"]; !ok {
		settings["oidcForceOnlyMode"] = false
	}
	if s.Cfg.OIDC.ForceDisable {
		settings["oidcEnabled"] = false
		settings["oidcForceOnlyMode"] = false
	}
	if _, ok := settings["oidcGroupSyncMode"]; !ok {
		settings["oidcGroupSyncMode"] = "DISABLED"
	}
	if _, ok := settings["maxFileUploadSizeInMb"]; !ok {
		settings["maxFileUploadSizeInMb"] = 100
	}
	if _, ok := settings["uploadPattern"]; !ok {
		settings["uploadPattern"] = "{authors}/<{series}/><{seriesIndex} - >{title}/{title}< - {authors}>< ({year})>"
	}
	if _, ok := settings["libraryMetadataRefreshOptions"]; !ok {
		settings["libraryMetadataRefreshOptions"] = []any{}
	}

	settings["metadataProviderSettings"] = enrichMetadataProviderSettings(
		asMap(settings["metadataProviderSettings"]),
		s.Cfg.KoboFetcherURL != "",
		firstNonEmpty(s.Cfg.KoboStore, metadata.DefaultKoboStore, "us/en"),
	)
	if _, ok := settings["metadataPersistenceSettings"]; !ok || settings["metadataPersistenceSettings"] == nil {
		settings["metadataPersistenceSettings"] = defaultMetadataPersistence()
	} else if cur := asMap(settings["metadataPersistenceSettings"]); cur != nil {
		def := defaultMetadataPersistence()
		// Fill missing nested keys so the UI can enable write-back toggles.
		if _, ok := cur["saveToOriginalFile"]; !ok {
			cur["saveToOriginalFile"] = def["saveToOriginalFile"]
		} else if sto := asMap(cur["saveToOriginalFile"]); sto != nil {
			defSto := asMap(def["saveToOriginalFile"])
			for _, key := range []string{"epub", "pdf", "cbx", "audiobook"} {
				if _, ok := sto[key]; !ok {
					sto[key] = defSto[key]
				} else if fm := asMap(sto[key]); fm != nil {
					if _, ok := fm["enabled"]; !ok {
						fm["enabled"] = false
					}
					if _, ok := fm["maxFileSizeInMb"]; !ok {
						fm["maxFileSizeInMb"] = 250
					}
					sto[key] = fm
				}
			}
			cur["saveToOriginalFile"] = sto
		}
		if _, ok := cur["sidecarSettings"]; !ok {
			cur["sidecarSettings"] = def["sidecarSettings"]
		} else if sc := asMap(cur["sidecarSettings"]); sc != nil {
			for k, v := range asMap(def["sidecarSettings"]) {
				if _, ok := sc[k]; !ok {
					sc[k] = v
				}
			}
			cur["sidecarSettings"] = sc
		}
		if _, ok := cur["convertCbrCb7ToCbz"]; !ok {
			cur["convertCbrCb7ToCbz"] = false
		}
		if _, ok := cur["moveFilesToLibraryPattern"]; !ok {
			cur["moveFilesToLibraryPattern"] = false
		}
		settings["metadataPersistenceSettings"] = cur
	}
	return settings
}

func enrichMetadataProviderSettings(mps map[string]any, koboFetcherConfigured bool, defaultStore string) map[string]any {
	if mps == nil {
		mps = map[string]any{}
	}
	ensureProvider := func(key string, extra map[string]any, defaultEnabled bool) {
		cur := asMap(mps[key])
		if cur == nil {
			cur = map[string]any{}
		}
		if _, ok := cur["enabled"]; !ok {
			cur["enabled"] = defaultEnabled
		}
		for k, v := range extra {
			if _, ok := cur[k]; !ok {
				cur[k] = v
			}
		}
		mps[key] = cur
	}

	ensureProvider("openLibrary", nil, false)
	ensureProvider("amazon", map[string]any{"cookie": "", "domain": "com"}, false)
	// Accept both spellings used by older payloads.
	if _, ok := mps["goodReads"]; !ok {
		if gr, ok := mps["goodreads"]; ok {
			mps["goodReads"] = gr
		}
	}
	ensureProvider("goodReads", nil, true)
	ensureProvider("google", map[string]any{"language": "", "apiKey": ""}, true)
	ensureProvider("hardcover", map[string]any{"apiKey": ""}, false)
	ensureProvider("comicvine", map[string]any{"apiKey": ""}, false)
	ensureProvider("douban", nil, false)
	ensureProvider("lubimyczytac", nil, false)
	ensureProvider("ranobedb", map[string]any{"preferRomaji": false}, false)
	ensureProvider("audible", map[string]any{"domain": "com"}, false)
	ensureProvider("appleBooks", map[string]any{"country": "US"}, false)
	ensureProvider("kobo", map[string]any{"store": defaultStore}, koboFetcherConfigured)
	kobo := asMap(mps["kobo"])
	if store, _ := kobo["store"].(string); strings.TrimSpace(store) == "" {
		kobo["store"] = defaultStore
		mps["kobo"] = kobo
	}
	return mps
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}
