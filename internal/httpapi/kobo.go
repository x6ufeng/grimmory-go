package httpapi

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/x6ufeng/grimmory-go/internal/model"
)

//go:embed kobo_resources.json
var koboResourcesJSON []byte

type koboSettings struct {
	ConvertToKepub                bool `json:"convertToKepub"`
	ConversionLimitInMb           int  `json:"conversionLimitInMb"`
	ConvertCbxToEpub              bool `json:"convertCbxToEpub"`
	ConversionLimitInMbForCbx     int  `json:"conversionLimitInMbForCbx"`
	ForceEnableHyphenation        bool `json:"forceEnableHyphenation"`
	ConversionImageCompressionPct int  `json:"conversionImageCompressionPercentage"`
	ForwardToKoboStore            bool `json:"forwardToKoboStore"`
}

func defaultKoboSettings() koboSettings {
	return koboSettings{
		ConvertToKepub:                true,
		ConversionLimitInMb:           100,
		ConvertCbxToEpub:              false,
		ConversionLimitInMbForCbx:     100,
		ConversionImageCompressionPct: 85,
		ForwardToKoboStore:            true,
	}
}

func (s *Server) getKoboSettings(r *http.Request) koboSettings {
	st := defaultKoboSettings()
	raw, err := s.Store.ListAppSettings(r.Context())
	if err != nil {
		return st
	}
	for k, v := range raw {
		if normalizeSettingName(k) != "koboSettings" {
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			continue
		}
		var parsed koboSettings
		if err := json.Unmarshal(b, &parsed); err == nil {
			def := defaultKoboSettings()
			if parsed.ConversionLimitInMb == 0 {
				parsed.ConversionLimitInMb = def.ConversionLimitInMb
			}
			if parsed.ConversionLimitInMbForCbx == 0 {
				parsed.ConversionLimitInMbForCbx = def.ConversionLimitInMbForCbx
			}
			if parsed.ConversionImageCompressionPct == 0 {
				parsed.ConversionImageCompressionPct = def.ConversionImageCompressionPct
			}
			return parsed
		}
	}
	return st
}

// koboInit mirrors upstream KoboInitializationService: full Kobo store
// resource map with the business routes pointed at this server, plus the
// x-kobo-apitoken header Kobo devices expect.
func (s *Server) koboInit(w http.ResponseWriter, r *http.Request) {
	token := pathParam(r, "token")
	base := publicBase(r)
	var resources map[string]any
	if err := json.Unmarshal(koboResourcesJSON, &resources); err != nil {
		resources = map[string]any{}
	}
	route := func(segments ...string) string {
		parts := append([]string{base, "api", "kobo", token}, segments...)
		return strings.Join(parts, "/")
	}
	resources["delete_entitlement"] = route("v1", "library", "{Ids}")
	resources["get_tests_request"] = route("v1", "analytics", "gettests")
	resources["library_book"] = route("v1", "user", "library", "books", "{LibraryItemId}")
	resources["library_metadata"] = route("v1", "library", "{Ids}", "metadata")
	resources["library_search"] = route("v1", "library", "search")
	resources["library_sync"] = route("v1", "library", "sync")
	resources["post_analytics_event"] = route("v1", "analytics", "event")
	resources["reading_state"] = route("v1", "library", "{Ids}", "state")
	resources["user_profile"] = route("v1", "user", "profile")
	resources["user_ratings"] = route("v1", "products", "{ProductId}", "rating", "{Rating}")
	resources["deals"] = route("v1", "deals")
	resources["image_host"] = base
	resources["image_url_template"] = route("v1", "books", "{ImageId}", "thumbnail", "{Width}", "{Height}", "false", "image.jpg")
	resources["image_url_quality_template"] = route("v1", "books", "{ImageId}", "thumbnail", "{Width}", "{Height}", "{Quality}", "{IsGreyscale}", "image.jpg")

	w.Header().Set("x-kobo-apitoken", "e30=")
	writeJSON(w, 200, map[string]any{"Resources": resources})
}

// koboMetadata returns the Kobo-specific metadata structure (not the internal
// Book DTO) as a single-element list, matching upstream.
func (s *Server) koboMetadata(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, 401, "Unauthorized")
		return
	}
	id, _ := pathInt64(r, "bookId")
	b, err := s.Store.GetBook(r.Context(), id, u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, []any{s.koboBookMetadata(r, b)})
}

func (s *Server) koboBookMetadata(r *http.Request, b *model.Book) map[string]any {
	id := fmt.Sprintf("%d", b.ID)
	md := b.Metadata
	primary := b.PrimaryFile
	format := "EPUB3"
	var size int64
	if primary != nil {
		if primary.FileSizeKb != nil {
			size = *primary.FileSizeKb * 1024
		}
		ks := s.getKoboSettings(r)
		fixedLayout := md != nil && md.IsFixedLayout != nil && *md.IsFixedLayout
		switch strings.ToUpper(primary.BookType) {
		case "EPUB":
			if fixedLayout {
				format = "EPUB3FL"
			} else if ks.ConvertToKepub {
				format = "KEPUB"
			}
		case "CBX", "CBZ", "CBR", "CB7":
			if ks.ConvertCbxToEpub {
				format = "EPUB3"
			}
		}
	}
	var series any
	if md != nil && md.SeriesName != "" {
		num := "1"
		numFloat := 1.0
		if md.SeriesNumber != nil {
			numFloat = *md.SeriesNumber
			num = strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.4f", numFloat), "0"), ".")
			if num == "" || num == "-" {
				num = "0"
			}
		}
		series = map[string]any{
			"Id":          fmt.Sprintf("series_%d", hashString(md.SeriesName)),
			"Name":        md.SeriesName,
			"Number":      num,
			"NumberFloat": numFloat,
		}
	} else {
		series = map[string]any{"Id": "", "Name": "", "Number": "", "NumberFloat": 0.0}
	}
	var publisher any
	if md != nil && md.Publisher != "" {
		publisher = map[string]any{"Name": md.Publisher, "Imprint": md.Publisher}
	}
	var contributors []string
	if md != nil && len(md.Authors) > 0 {
		contributors = md.Authors
	} else {
		contributors = []string{}
	}
	isbn := ""
	if md != nil {
		isbn = md.Isbn13
		if isbn == "" {
			isbn = md.Isbn10
		}
	}
	genre := "00000000-0000-0000-0000-000000000001"
	if md != nil && len(md.Categories) > 0 {
		genre = md.Categories[0]
	}
	slug := ""
	title := b.Title
	if md != nil {
		if md.Title != "" {
			title = md.Title
		}
		slug = koboSlugify(title)
	}
	desc := ""
	subtitle := ""
	lang := "en"
	if md != nil {
		desc = md.Description
		subtitle = md.Subtitle
		if md.Language != "" {
			lang = md.Language
		}
	}
	coverID := fmt.Sprintf("BL-%d", b.ID)
	var pubDate any
	if md != nil && md.PublishedDate != nil && *md.PublishedDate != "" {
		pubDate = *md.PublishedDate + "T00:00:00Z"
	}
	return map[string]any{
		"CrossRevisionId":   id,
		"RevisionId":        id,
		"Publisher":         publisher,
		"PublicationDate":   pubDate,
		"Language":          lang,
		"Isbn":              isbn,
		"Genre":             genre,
		"Slug":              slug,
		"CoverImageId":      coverID,
		"IsSocialEnabled":   true,
		"WorkId":            id,
		"ExternalIds":       []any{},
		"IsPreOrder":        false,
		"ContributorRoles":  []any{},
		"IsInternetArchive": false,
		"EntitlementId":     id,
		"Title":             title,
		"Description":       desc,
		"Subtitle":          subtitle,
		"Categories":        []string{genre},
		"DownloadUrls": []map[string]any{{
			"DrmType":  "None",
			"Format":   format,
			"Url":      publicBase(r) + fmt.Sprintf("/api/kobo/%s/v1/books/%d/download", pathParam(r, "token"), b.ID),
			"Size":     size,
			"Platform": "Generic",
		}},
		"Contributors":            contributors,
		"Series":                  series,
		"CurrentDisplayPrice":     map[string]any{"TotalAmount": 0.0, "CurrencyCode": "USD"},
		"CurrentLoveDisplayPrice": map[string]any{"TotalAmount": 0.0, "CurrencyCode": "USD"},
		"IsEligibleForKoboLove":   false,
		"PhoneticPronunciations":  map[string]any{},
	}
}

func hashString(s string) int32 {
	var h int32
	for _, c := range s {
		h = 31*h + c
	}
	return h
}

var nonAlnumLower = regexp.MustCompile(`[^a-z0-9]+`)

func koboSlugify(s string) string {
	return nonAlnumLower.ReplaceAllString(strings.ToLower(s), "-")
}

// koboGetState returns the reading state list for a book, built from stored
// Kobo state and/or web-reader progress (upstream returns a list).
func (s *Server) koboGetState(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, 401, "Unauthorized")
		return
	}
	id, _ := pathInt64(r, "bookId")
	states := []any{}
	if st, err := s.Store.GetKoboState(r.Context(), u.ID, id); err == nil && st != nil {
		states = append(states, st)
	} else {
		states = append(states, s.buildReadingStateFromProgress(r, u.ID, id))
	}
	writeJSON(w, 200, states)
}

func (s *Server) buildReadingStateFromProgress(r *http.Request, userID, bookID int64) map[string]any {
	now := time.Now().UTC().Format(time.RFC3339)
	id := fmt.Sprintf("%d", bookID)
	state := map[string]any{
		"EntitlementId":     id,
		"Created":           now,
		"LastModified":      now,
		"PriorityTimestamp": now,
		"StatusInfo": map[string]any{
			"LastModified":        now,
			"Status":              "ReadyToRead",
			"TimesStartedReading": 0,
		},
		"Statistics": map[string]any{"LastModified": now},
		"CurrentBookmark": map[string]any{
			"LastModified":                 now,
			"ProgressPercent":              0,
			"ContentSourceProgressPercent": 0,
			"Location":                     map[string]any{"Value": "", "Type": "XPointer", "Source": ""},
		},
	}
	if b, err := s.Store.GetBook(r.Context(), bookID, userID); err == nil && b != nil {
		if pct, loc := koboProgressFromBook(b); pct != nil {
			state["CurrentBookmark"] = map[string]any{
				"LastModified":                 now,
				"ProgressPercent":              *pct,
				"ContentSourceProgressPercent": *pct,
				"Location":                     map[string]any{"Value": loc, "Type": "XPointer", "Source": ""},
			}
			if b.ReadStatus != nil {
				state["StatusInfo"] = map[string]any{
					"LastModified":        now,
					"Status":              koboStatusFromReadStatus(*b.ReadStatus),
					"TimesStartedReading": 1,
				}
			}
		}
	}
	return state
}

func koboProgressFromBook(b *model.Book) (*int, string) {
	raw := b.KoboProgress
	if raw == nil {
		return nil, ""
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, ""
	}
	var pct *int
	if v, ok := m["progressPercent"].(float64); ok {
		p := int(v)
		pct = &p
	} else if v, ok := m["koboProgressPercent"].(float64); ok {
		p := int(v)
		pct = &p
	}
	loc, _ := m["location"].(string)
	if loc == "" {
		loc, _ = m["koboLocation"].(string)
	}
	return pct, loc
}

func koboStatusFromReadStatus(s string) string {
	switch strings.ToUpper(s) {
	case "READ":
		return "Finished"
	case "READING":
		return "Reading"
	default:
		return "ReadyToRead"
	}
}

// koboPutState accepts the device's reading states, persists them, and
// mirrors progress into the unified user progress so web/KOReader see it.
func (s *Server) koboPutState(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, 401, "Unauthorized")
		return
	}
	id, _ := pathInt64(r, "bookId")
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	var states []map[string]any
	var body struct {
		ReadingStates []map[string]any `json:"ReadingStates"`
	}
	if err := json.Unmarshal(raw, &body); err == nil && len(body.ReadingStates) > 0 {
		states = body.ReadingStates
	} else {
		var single map[string]any
		if err := json.Unmarshal(raw, &single); err == nil && single != nil {
			states = []map[string]any{single}
		}
	}
	if len(states) == 0 {
		writeErr(w, 400, "Invalid request body")
		return
	}
	updateResults := make([]map[string]any, 0, len(states))
	for _, st := range states {
		if err := s.Store.SaveKoboState(r.Context(), u.ID, id, st); err != nil {
			storeErr(w, err)
			return
		}
		s.mirrorKoboStateToProgress(r, u.ID, id, st)
		entID := fmt.Sprintf("%d", id)
		if sID, ok := st["EntitlementId"].(string); ok && sID != "" {
			entID = sID
		}
		updateResults = append(updateResults, map[string]any{
			"EntitlementId":         entID,
			"CurrentBookmarkResult": map[string]any{"Result": "Success"},
			"StatisticsResult":      map[string]any{"Result": "Success"},
			"StatusInfoResult":      map[string]any{"Result": "Success"},
		})
	}
	writeJSON(w, 200, map[string]any{
		"RequestResult": "Success",
		"UpdateResults": updateResults,
	})
}

func (s *Server) mirrorKoboStateToProgress(r *http.Request, userID, bookID int64, st map[string]any) {
	pct := 0.0
	loc := ""
	status := ""
	if bm, ok := st["CurrentBookmark"].(map[string]any); ok {
		if v, ok := bm["ProgressPercent"].(float64); ok {
			pct = v
		} else if v, ok := bm["ContentSourceProgressPercent"].(float64); ok {
			pct = v
		}
		if l, ok := bm["Location"].(map[string]any); ok {
			loc, _ = l["Value"].(string)
		}
	}
	if si, ok := st["StatusInfo"].(map[string]any); ok {
		status, _ = si["Status"].(string)
	}
	readStatus := "UNREAD"
	switch strings.ToLower(status) {
	case "finished":
		readStatus = "READ"
	case "reading":
		readStatus = "READING"
	}
	if pct > 0 && readStatus == "UNREAD" {
		readStatus = "READING"
	}
	progress := map[string]any{
		"progressPercent": pct,
		"location":        loc,
		"status":          status,
		"lastModified":    time.Now().UTC().Format(time.RFC3339),
	}
	_ = s.Store.SaveKoboProgress(r.Context(), userID, bookID, progress, readStatus, pct)
}

// koboDeviceAuth mirrors upstream: requires UserKey, returns access/refresh
// tokens plus a tracking id.
func (s *Server) koboDeviceAuth(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UserKey string `json:"UserKey"`
	}
	_ = readJSON(r, &body)
	if body.UserKey == "" {
		writeErr(w, 400, "UserKey is required")
		return
	}
	writeJSON(w, 200, map[string]any{
		"AccessToken":  randomToken(24),
		"RefreshToken": randomToken(24),
		"TokenType":    "Bearer",
		"TrackingId":   uuid.NewString(),
		"UserKey":      body.UserKey,
	})
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

func (s *Server) koboProfile(w http.ResponseWriter, r *http.Request) {
	u, ok := currentUser(r)
	if !ok {
		writeErr(w, 401, "Unauthorized")
		return
	}
	writeJSON(w, 200, map[string]any{
		"Name":    u.Username,
		"Email":   "",
		"UserKey": fmt.Sprintf("%d", u.ID),
	})
}
