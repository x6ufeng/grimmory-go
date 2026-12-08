package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/rules"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

const (
	defaultBrowsePageSize = 60
	browseJSONType        = "application/json"
	booksPagePath         = "/api/v1/books/page"
	booksFacetsPath       = "/api/v1/books/facets"
)

var browseSortKeys = []string{
	"random", "title", "subtitle", "authorName", "authorSortName", "seriesName",
	"addedOn", "lastReadTime", "publishedDate", "personalRating", "readingProgress",
	"publisher", "seriesNumber", "pageCount", "narrator", "language", "readStatus",
	"dateFinished", "amazonRating", "amazonReviewCount", "goodreadsRating",
	"goodreadsReviewCount", "hardcoverRating", "hardcoverReviewCount",
	"ranobedbRating", "lubimyczytacRating", "audibleRating", "audibleReviewCount",
	"applebooksRating", "applebooksReviewCount",
}

var browseFacetKeys = []string{
	"author", "genre", "tag", "mood", "series", "publisher", "language", "narrator",
	"file_type", "read_status", "personal_rating", "library", "shelf", "age_rating",
	"content_rating", "match_score", "published_year", "file_size", "page_count",
	"shelf_status", "amazon_rating", "goodreads_rating", "hardcover_rating",
	"ranobedb_rating", "lubimyczytac_rating", "audible_rating", "applebooks_rating",
	"comic_character", "comic_team", "comic_location", "comic_creator",
}

var rangeFacetKeys = map[string]bool{
	"personal_rating": true, "age_rating": true, "match_score": true,
	"published_year": true, "file_size": true, "page_count": true,
	"amazon_rating": true, "goodreads_rating": true, "hardcover_rating": true,
	"ranobedb_rating": true, "lubimyczytac_rating": true, "audible_rating": true,
	"applebooks_rating": true,
}

type browseCursor struct {
	Offset int   `json:"o"`
	Seed   int64 `json:"s,omitempty"`
}

type facetSel struct {
	Key      string
	Include  []string
	Exclude  []string
	MatchAll bool
}

type sortTerm struct {
	Key        string
	Descending bool
}

type browseQuery struct {
	Query          string
	Size           int
	Offset         int
	Seed           int64
	Sort           []sortTerm
	Facets         []facetSel
	CollapseSeries bool
	LibraryID      *int64
	MagicFilter    string
	Raw            url.Values
}

type browseResult struct {
	Books        []model.Book
	Total        int
	TotalMembers *int
	Size         int
	Offset       int
	Cursor       string
	Links        []model.BrowseLink
}

func (s *Server) pageBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	res, err := s.runBookBrowse(r, u, true)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, model.NewBrowsePage(res.Books, res.Total, res.Offset, res.Size, res.Cursor, res.Links, res.TotalMembers))
}

func (s *Server) bookIDs(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	res, err := s.runBookBrowse(r, u, false)
	if err != nil {
		storeErr(w, err)
		return
	}
	ids := make([]int64, 0, len(res.Books))
	for _, b := range res.Books {
		ids = append(ids, b.ID)
	}
	writeJSON(w, 200, ids)
}

func (s *Server) bookFacetIndex(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	res, err := s.runBookBrowse(r, u, false)
	if err != nil {
		storeErr(w, err)
		return
	}
	q := parseBrowseQuery(r, u.ID, s)
	groups := make([]model.BrowseFacetGroup, 0, len(browseFacetKeys)+1)
	for _, key := range browseFacetKeys {
		has := facetHasItems(res.Books, key)
		groups = append(groups, model.BrowseFacetGroup{
			Metadata: model.BrowseFacetMetadata{Rel: "facet", Key: key, HasItems: boolPtr(has), Title: key},
			Links:    []model.BrowseFacetLink{},
		})
	}
	sortLinks := make([]model.BrowseFacetLink, 0, len(browseSortKeys)*2)
	for _, key := range browseSortKeys {
		sortLinks = append(sortLinks,
			model.BrowseFacetLink{Rel: "sort", Href: "", Type: browseJSONType, Title: key + " ascending", Value: key},
			model.BrowseFacetLink{Rel: "sort", Href: "", Type: browseJSONType, Title: key + " descending", Value: "-" + key},
		)
	}
	groups = append(groups, model.BrowseFacetGroup{
		Metadata: model.BrowseFacetMetadata{Rel: "sort", Key: "sort", Title: "Sort"},
		Links:    sortLinks,
	})
	self := booksFacetsPath
	if enc := preservedQuery(q.Raw); enc != "" {
		self += "?" + enc
	}
	writeJSON(w, 200, model.BrowseFacetResponse{
		Links:  []model.BrowseLink{{Rel: "self", Href: self, Type: browseJSONType}},
		Facets: groups,
	})
}

func (s *Server) bookFacetPage(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	key := pathParam(r, "key")
	if key == "" {
		writeErr(w, 400, "facet key is required")
		return
	}
	res, err := s.runBookBrowse(r, u, false)
	if err != nil {
		storeErr(w, err)
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 50)
	if size <= 0 {
		size = 50
	}
	if page < 0 {
		page = 0
	}

	counts := map[string]int{}
	var minV, maxV *float64
	for _, b := range res.Books {
		if rangeFacetKeys[key] {
			if n, ok := bookNumericFacet(b, key); ok {
				if minV == nil || n < *minV {
					v := n
					minV = &v
				}
				if maxV == nil || n > *maxV {
					v := n
					maxV = &v
				}
			}
		}
		for _, val := range bookFacetValues(b, key) {
			if search != "" && !strings.Contains(strings.ToLower(val), strings.ToLower(search)) {
				continue
			}
			counts[val]++
		}
	}
	values := make([]string, 0, len(counts))
	for v := range counts {
		values = append(values, v)
	}
	sort.Slice(values, func(i, j int) bool {
		return strings.ToLower(values[i]) < strings.ToLower(values[j])
	})
	total := len(values)
	start := page * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	pageVals := values[start:end]

	links := make([]model.BrowseFacetLink, 0, len(pageVals)+1)
	for _, val := range pageVals {
		n := counts[val]
		links = append(links, model.BrowseFacetLink{
			Rel: "facet", Href: "", Type: browseJSONType, Title: val, Value: val,
			Properties: &model.BrowseFacetProps{NumberOfItems: n},
		})
	}
	if rangeFacetKeys[key] && minV != nil && maxV != nil {
		links = append(links, model.BrowseFacetLink{
			Rel: "facet", Href: booksFacetsPath + "/" + url.PathEscape(key) + "{?min,max}",
			Type: browseJSONType, Templated: true, Title: key, Value: key,
			Properties: &model.BrowseFacetProps{Min: minV, Max: maxV},
		})
	}

	self := booksFacetsPath + "/" + url.PathEscape(key)
	nav := []model.BrowseLink{{Rel: "self", Href: self, Type: browseJSONType}}
	if end < total {
		q := r.URL.Query()
		q.Set("page", strconv.Itoa(page+1))
		q.Set("size", strconv.Itoa(size))
		nav = append(nav, model.BrowseLink{Rel: "next", Href: self + "?" + q.Encode(), Type: browseJSONType})
	}
	writeJSON(w, 200, model.BrowseFacetResponse{
		Links: nav,
		Facets: []model.BrowseFacetGroup{{
			Metadata: model.BrowseFacetMetadata{Rel: "facet", Key: key, HasItems: boolPtr(total > 0 || minV != nil)},
			Links:    links,
		}},
	})
}

func (s *Server) runBookBrowse(r *http.Request, u AuthUser, paginate bool) (browseResult, error) {
	q := parseBrowseQuery(r, u.ID, s)
	if q.LibraryID != nil && !s.userCanAccessLibrary(r.Context(), u, *q.LibraryID) {
		return browseResult{}, store.ErrNotFound
	}
	books, _, err := s.Store.ListBooks(r.Context(), u.ID, q.LibraryID, q.Query, 0, 0, "")
	if err != nil {
		return browseResult{}, err
	}
	if q.Query != "" && len(books) == 0 {
		// FTS can miss newly imported files; fall back to a substring match.
		all, _, err := s.Store.ListBooks(r.Context(), u.ID, q.LibraryID, "", 0, 0, "")
		if err != nil {
			return browseResult{}, err
		}
		books = filterBooksByQuery(all, q.Query)
	}
	if !u.Permissions.Admin && q.LibraryID == nil {
		books = s.filterBooksByLibrary(r.Context(), u, books)
	}
	if q.MagicFilter != "" {
		books = rules.Filter(books, q.MagicFilter)
	}
	books = filterBooksByFacets(books, q.Facets)
	var ferr error
	books, ferr = s.filterBooksForUser(r.Context(), u.ID, books)
	if ferr != nil {
		return browseResult{}, ferr
	}
	sortBooks(books, q.Sort, q.Seed)

	totalMembers := len(books)
	var members *int
	if q.CollapseSeries {
		books = collapseSeries(books)
		n := totalMembers
		members = &n
	}

	total := len(books)
	offset := q.Offset
	size := q.Size
	if offset < 0 {
		offset = 0
	}
	if !paginate {
		return browseResult{Books: books, Total: total, TotalMembers: members, Size: size, Offset: 0, Cursor: encodeCursor(browseCursor{Offset: 0, Seed: q.Seed})}, nil
	}
	if offset > total {
		offset = total
	}
	end := offset + size
	if end > total {
		end = total
	}
	page := books[offset:end]
	if page == nil {
		page = []model.Book{}
	}
	cur := encodeCursor(browseCursor{Offset: offset, Seed: q.Seed})
	links := browsePageLinks(q, offset, size, total, q.Seed)
	return browseResult{Books: page, Total: total, TotalMembers: members, Size: size, Offset: offset, Cursor: cur, Links: links}, nil
}

func parseBrowseQuery(r *http.Request, userID int64, s *Server) browseQuery {
	values := r.URL.Query()
	q := browseQuery{
		Query:          strings.TrimSpace(firstNonEmpty(values.Get("query"), values.Get("q"), values.Get("search"))),
		Size:           queryInt(r, "size", defaultBrowsePageSize),
		Sort:           parseSortTerms(values.Get("sort")),
		Facets:         parseFacetParams(values["facet"]),
		CollapseSeries: truthy(values.Get("collapse_series")) || truthy(values.Get("collapseSeries")),
		Raw:            values,
	}
	if q.Size <= 0 {
		q.Size = defaultBrowsePageSize
	}
	cur, ok := decodeCursor(values.Get("cursor"))
	if ok {
		q.Offset = cur.Offset
		q.Seed = cur.Seed
	} else {
		page := queryInt(r, "page", 0)
		if page > 0 {
			q.Offset = page * q.Size
		}
	}
	if q.Seed == 0 && hasRandomSort(q.Sort) {
		q.Seed = time.Now().UnixNano()
	}
	if id := singleLibraryFacet(q.Facets); id != nil {
		q.LibraryID = id
	} else if id := queryInt64(r, "libraryId"); id != nil {
		q.LibraryID = id
	}
	if s != nil {
		q.MagicFilter = s.magicFilter(r, userID)
	}
	return q
}

func parseSortTerms(token string) []sortTerm {
	token = strings.TrimSpace(token)
	if token == "" {
		return []sortTerm{{Key: "title", Descending: false}}
	}
	parts := strings.Split(token, ",")
	var terms []sortTerm
	seen := map[string]bool{}
	for i := 0; i < len(parts); i++ {
		raw := strings.TrimSpace(parts[i])
		if raw == "" {
			continue
		}
		lower := strings.ToLower(raw)
		if lower == "asc" || lower == "desc" {
			continue
		}
		desc := strings.HasPrefix(raw, "-")
		key := raw
		if desc {
			key = strings.TrimSpace(raw[1:])
		}
		if i+1 < len(parts) {
			next := strings.ToLower(strings.TrimSpace(parts[i+1]))
			if next == "desc" {
				desc = true
				i++
			} else if next == "asc" {
				desc = false
				i++
			}
		}
		canon := canonicalSortKey(key)
		if canon == "" || seen[canon] {
			continue
		}
		seen[canon] = true
		terms = append(terms, sortTerm{Key: canon, Descending: desc})
	}
	if len(terms) == 0 {
		return []sortTerm{{Key: "title", Descending: false}}
	}
	return terms
}

func canonicalSortKey(key string) string {
	compact := strings.ToLower(strings.ReplaceAll(key, "_", ""))
	for _, k := range browseSortKeys {
		if strings.ToLower(k) == compact {
			return k
		}
	}
	// aliases used by older list endpoints
	switch compact {
	case "addedon", "added_on":
		return "addedOn"
	case "lastreadtime":
		return "lastReadTime"
	case "datefinished":
		return "dateFinished"
	case "publisheddate":
		return "publishedDate"
	}
	return ""
}

func parseFacetParams(tokens []string) []facetSel {
	idx := map[string]int{}
	var out []facetSel
	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		mark := ""
		if strings.HasPrefix(token, "+") || strings.HasPrefix(token, "-") {
			mark = token[:1]
			token = token[1:]
		}
		sep := strings.IndexByte(token, ':')
		if sep <= 0 {
			continue
		}
		key := token[:sep]
		value := strings.TrimSpace(token[sep+1:])
		if key == "" || value == "" {
			continue
		}
		i, ok := idx[key]
		if !ok {
			out = append(out, facetSel{Key: key})
			i = len(out) - 1
			idx[key] = i
		}
		if mark == "-" {
			out[i].Exclude = append(out[i].Exclude, value)
		} else {
			out[i].Include = append(out[i].Include, value)
			if mark == "+" {
				out[i].MatchAll = true
			}
		}
	}
	return out
}

func singleLibraryFacet(facets []facetSel) *int64 {
	for _, f := range facets {
		if f.Key != "library" || len(f.Include) != 1 || len(f.Exclude) > 0 {
			continue
		}
		n, err := strconv.ParseInt(f.Include[0], 10, 64)
		if err == nil && n > 0 {
			return &n
		}
	}
	return nil
}

func filterBooksByFacets(books []model.Book, facets []facetSel) []model.Book {
	if len(facets) == 0 {
		if books == nil {
			return []model.Book{}
		}
		return books
	}
	out := make([]model.Book, 0, len(books))
	for _, b := range books {
		if bookMatchesFacets(b, facets) {
			out = append(out, b)
		}
	}
	return out
}

func bookMatchesFacets(b model.Book, facets []facetSel) bool {
	for _, f := range facets {
		if !matchFacet(bookFacetValues(b, f.Key), numericOrNil(b, f.Key), f) {
			return false
		}
	}
	return true
}

func matchFacet(values []string, num *float64, f facetSel) bool {
	lower := make([]string, len(values))
	for i, v := range values {
		lower[i] = strings.ToLower(v)
	}
	has := func(want string) bool {
		if n, ok := parseRangeOrNumber(want); ok && num != nil {
			return numberMatches(n, *num, want)
		}
		w := strings.ToLower(want)
		for _, v := range lower {
			if v == w {
				return true
			}
		}
		return false
	}
	for _, ex := range f.Exclude {
		if has(ex) {
			return false
		}
	}
	if len(f.Include) == 0 {
		return true
	}
	if f.MatchAll {
		for _, in := range f.Include {
			if !has(in) {
				return false
			}
		}
		return true
	}
	for _, in := range f.Include {
		if has(in) {
			return true
		}
	}
	return false
}

type numSpec struct {
	min, max *float64
	exact    *float64
}

func parseRangeOrNumber(raw string) (numSpec, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return numSpec{}, false
	}
	if strings.Contains(raw, "..") {
		parts := strings.SplitN(raw, "..", 2)
		s := numSpec{}
		if a, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64); err == nil {
			s.min = &a
		}
		if a, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil {
			s.max = &a
		}
		return s, s.min != nil || s.max != nil
	}
	if n, err := strconv.ParseFloat(raw, 64); err == nil {
		return numSpec{exact: &n}, true
	}
	return numSpec{}, false
}

func numberMatches(spec numSpec, value float64, raw string) bool {
	if spec.exact != nil {
		// Years and ratings: allow integer equality or exact float.
		if *spec.exact == value {
			return true
		}
		if math.Abs(*spec.exact-value) < 0.0001 {
			return true
		}
		// published_year sent as "2010" should match 2010.0
		return false
	}
	if spec.min != nil && value < *spec.min {
		return false
	}
	if spec.max != nil && value > *spec.max {
		return false
	}
	return spec.min != nil || spec.max != nil
}

func bookFacetValues(b model.Book, key string) []string {
	md := b.Metadata
	switch key {
	case "author":
		if md != nil {
			return md.Authors
		}
	case "genre":
		if md != nil {
			return md.Categories
		}
	case "tag":
		if md != nil {
			return md.Tags
		}
	case "mood":
		if md != nil {
			return md.Moods
		}
	case "series":
		if md != nil && strings.TrimSpace(md.SeriesName) != "" {
			return []string{md.SeriesName}
		}
	case "publisher":
		if md != nil && strings.TrimSpace(md.Publisher) != "" {
			return []string{md.Publisher}
		}
	case "language":
		if md != nil && strings.TrimSpace(md.Language) != "" {
			return []string{md.Language}
		}
	case "narrator":
		if md != nil && strings.TrimSpace(md.Narrator) != "" {
			return []string{md.Narrator}
		}
	case "file_type":
		var out []string
		if b.PrimaryFile != nil && b.PrimaryFile.BookType != "" {
			out = append(out, strings.ToUpper(b.PrimaryFile.BookType))
		}
		for _, f := range b.AlternativeFormats {
			if f.BookType != "" {
				out = append(out, strings.ToUpper(f.BookType))
			}
		}
		return out
	case "read_status":
		if b.ReadStatus != nil && *b.ReadStatus != "" {
			return []string{*b.ReadStatus}
		}
		return []string{"UNREAD"}
	case "library":
		return []string{strconv.FormatInt(b.LibraryID, 10)}
	case "shelf":
		out := make([]string, 0, len(b.Shelves))
		for _, sh := range b.Shelves {
			out = append(out, strconv.FormatInt(sh.ID, 10))
		}
		return out
	case "shelf_status":
		if len(b.Shelves) == 0 {
			return []string{"unshelved"}
		}
		return []string{"shelved"}
	case "content_rating":
		if b.Metadata != nil && b.Metadata.ContentRating != "" {
			return []string{b.Metadata.ContentRating}
		}
	case "personal_rating":
		if b.PersonalRating != nil {
			return []string{strconv.Itoa(*b.PersonalRating)}
		}
	case "published_year":
		if y, ok := publishedYear(b); ok {
			return []string{strconv.Itoa(y)}
		}
	}
	return nil
}

func numericOrNil(b model.Book, key string) *float64 {
	n, ok := bookNumericFacet(b, key)
	if !ok {
		return nil
	}
	return &n
}

func bookNumericFacet(b model.Book, key string) (float64, bool) {
	md := b.Metadata
	switch key {
	case "personal_rating":
		if b.PersonalRating != nil {
			return float64(*b.PersonalRating), true
		}
	case "age_rating":
		if md != nil && md.AgeRating != nil {
			return float64(*md.AgeRating), true
		}
	case "match_score":
		if b.MetadataMatchScore != nil {
			return *b.MetadataMatchScore, true
		}
	case "published_year":
		if y, ok := publishedYear(b); ok {
			return float64(y), true
		}
	case "page_count":
		if md != nil && md.PageCount != nil {
			return float64(*md.PageCount), true
		}
	case "file_size":
		if b.PrimaryFile != nil && b.PrimaryFile.FileSizeKb != nil {
			return float64(*b.PrimaryFile.FileSizeKb), true
		}
	case "amazon_rating":
		if md != nil && md.AmazonRating != nil {
			return *md.AmazonRating, true
		}
	case "goodreads_rating":
		if md != nil && md.GoodreadsRating != nil {
			return *md.GoodreadsRating, true
		}
	}
	return 0, false
}

func publishedYear(b model.Book) (int, bool) {
	if b.Metadata == nil || b.Metadata.PublishedDate == nil {
		return 0, false
	}
	s := strings.TrimSpace(*b.Metadata.PublishedDate)
	if len(s) >= 4 {
		if y, err := strconv.Atoi(s[:4]); err == nil && y > 0 {
			return y, true
		}
	}
	return 0, false
}

func facetHasItems(books []model.Book, key string) bool {
	for _, b := range books {
		if len(bookFacetValues(b, key)) > 0 {
			return true
		}
		if _, ok := bookNumericFacet(b, key); ok {
			return true
		}
	}
	return false
}

func filterBooksByQuery(books []model.Book, query string) []model.Book {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return books
	}
	out := make([]model.Book, 0)
	for _, b := range books {
		if bookMatchesQuery(b, q) {
			out = append(out, b)
		}
	}
	return out
}

func bookMatchesQuery(b model.Book, q string) bool {
	hay := []string{b.Title, b.LibraryName}
	if b.Metadata != nil {
		hay = append(hay, b.Metadata.Title, b.Metadata.Subtitle, b.Metadata.SeriesName, b.Metadata.Publisher, b.Metadata.Isbn13, b.Metadata.Isbn10, b.Metadata.Description)
		hay = append(hay, b.Metadata.Authors...)
	}
	if b.PrimaryFile != nil {
		hay = append(hay, b.PrimaryFile.FileName)
	}
	for _, h := range hay {
		if strings.Contains(strings.ToLower(h), q) {
			return true
		}
	}
	return false
}

func sortBooks(books []model.Book, terms []sortTerm, seed int64) {
	if len(books) < 2 {
		return
	}
	if hasRandomSort(terms) {
		rng := rand.New(rand.NewSource(seed))
		rng.Shuffle(len(books), func(i, j int) { books[i], books[j] = books[j], books[i] })
		return
	}
	if len(terms) == 0 {
		terms = []sortTerm{{Key: "title"}}
	}
	sort.SliceStable(books, func(i, j int) bool {
		a, b := books[i], books[j]
		for _, t := range terms {
			cmp := compareBooks(a, b, t.Key)
			if cmp == 0 {
				continue
			}
			if t.Descending {
				return cmp > 0
			}
			return cmp < 0
		}
		return a.ID < b.ID
	})
}

func hasRandomSort(terms []sortTerm) bool {
	for _, t := range terms {
		if t.Key == "random" {
			return true
		}
	}
	return false
}

func compareBooks(a, b model.Book, key string) int {
	// nil/empty values sort last in both directions by returning a dedicated
	// missing marker; callers already invert for descending, so we compare
	// present values only and treat missing as greater than present? No:
	// "nils last for desc lastReadTime" means when descending, books with
	// a value come first. compare returns <0 if a < b. For desc we invert.
	// If missing is "less than" a present value, desc inversion puts present first.
	as, aOK := bookSortString(a, key)
	bs, bOK := bookSortString(b, key)
	if aOK && bOK {
		if as < bs {
			return -1
		}
		if as > bs {
			return 1
		}
		return 0
	}
	an, aNum := bookSortNumber(a, key)
	bn, bNum := bookSortNumber(b, key)
	if aNum && bNum {
		if an < bn {
			return -1
		}
		if an > bn {
			return 1
		}
		return 0
	}
	// mixed or missing: missing sorts as less-than present so descending puts present first
	aPresent := aOK || aNum
	bPresent := bOK || bNum
	if aPresent && !bPresent {
		return 1
	}
	if !aPresent && bPresent {
		return -1
	}
	return 0
}

func bookSortString(b model.Book, key string) (string, bool) {
	md := b.Metadata
	val := ""
	switch key {
	case "title":
		val = b.Title
		if val == "" && md != nil {
			val = md.Title
		}
	case "subtitle":
		if md != nil {
			val = md.Subtitle
		}
	case "authorName", "authorSortName":
		if md != nil && len(md.Authors) > 0 {
			val = md.Authors[0]
		}
	case "seriesName":
		if md != nil {
			val = md.SeriesName
		}
	case "publisher":
		if md != nil {
			val = md.Publisher
		}
	case "narrator":
		if md != nil {
			val = md.Narrator
		}
	case "language":
		if md != nil {
			val = md.Language
		}
	case "readStatus":
		if b.ReadStatus != nil {
			val = *b.ReadStatus
		} else {
			val = "UNREAD"
		}
	case "addedOn":
		if b.AddedOn != nil {
			val = *b.AddedOn
		}
	case "lastReadTime":
		if b.LastReadTime != nil {
			val = *b.LastReadTime
		}
	case "dateFinished":
		if b.DateFinished != nil {
			val = *b.DateFinished
		}
	case "publishedDate":
		if md != nil && md.PublishedDate != nil {
			val = *md.PublishedDate
		}
	default:
		return "", false
	}
	val = strings.ToLower(strings.TrimSpace(val))
	return val, val != ""
}

func bookSortNumber(b model.Book, key string) (float64, bool) {
	md := b.Metadata
	switch key {
	case "personalRating":
		if b.PersonalRating != nil {
			return float64(*b.PersonalRating), true
		}
	case "seriesNumber":
		if md != nil && md.SeriesNumber != nil {
			return *md.SeriesNumber, true
		}
	case "pageCount":
		if md != nil && md.PageCount != nil {
			return float64(*md.PageCount), true
		}
	case "readingProgress":
		if p, ok := readingProgressPercent(b); ok {
			return p, true
		}
	case "amazonRating":
		if md != nil && md.AmazonRating != nil {
			return *md.AmazonRating, true
		}
	case "goodreadsRating":
		if md != nil && md.GoodreadsRating != nil {
			return *md.GoodreadsRating, true
		}
	case "goodreadsReviewCount":
		if md != nil && md.GoodreadsReviews != nil {
			return float64(*md.GoodreadsReviews), true
		}
	}
	return 0, false
}

func readingProgressPercent(b model.Book) (float64, bool) {
	for _, raw := range []any{b.EpubProgress, b.PdfProgress, b.CbxProgress, b.AudiobookProgress, b.KoreaderProgress, b.KoboProgress} {
		if raw == nil {
			continue
		}
		if m, ok := raw.(map[string]any); ok {
			for _, k := range []string{"percentage", "contentSourceProgressPercent"} {
				if v, ok := m[k]; ok {
					switch n := v.(type) {
					case float64:
						return n, true
					case int:
						return float64(n), true
					case json.Number:
						if f, err := n.Float64(); err == nil {
							return f, true
						}
					}
				}
			}
		}
	}
	return 0, false
}

func collapseSeries(books []model.Book) []model.Book {
	if len(books) == 0 {
		return []model.Book{}
	}
	seen := map[string]int{}
	out := make([]model.Book, 0, len(books))
	for _, b := range books {
		key := ""
		if b.Metadata != nil {
			key = strings.ToLower(strings.TrimSpace(b.Metadata.SeriesName))
		}
		if key == "" {
			cp := b
			if cp.SeriesBookIds == nil {
				cp.SeriesBookIds = []int64{b.ID}
			}
			out = append(out, cp)
			continue
		}
		if i, ok := seen[key]; ok {
			out[i].SeriesBookIds = append(out[i].SeriesBookIds, b.ID)
			continue
		}
		cp := b
		cp.SeriesBookIds = []int64{b.ID}
		seen[key] = len(out)
		out = append(out, cp)
	}
	return out
}

func browsePageLinks(q browseQuery, offset, size, total int, seed int64) []model.BrowseLink {
	preserved := preservedQuery(q.Raw)
	link := func(rel string, off int) model.BrowseLink {
		vals := url.Values{}
		if preserved != "" {
			// preserved already encoded; append cursor after
		}
		cur := encodeCursor(browseCursor{Offset: off, Seed: seed})
		href := booksPagePath + "?"
		if preserved != "" {
			href += preserved + "&"
		}
		vals.Set("cursor", cur)
		href += vals.Encode()
		return model.BrowseLink{Rel: rel, Href: href, Type: browseJSONType}
	}
	links := []model.BrowseLink{
		{Rel: "facet", Href: facetIndexHref(preserved), Type: browseJSONType},
		link("self", offset),
		link("first", 0),
	}
	if offset > 0 {
		prev := offset - size
		if prev < 0 {
			prev = 0
		}
		links = append(links, link("previous", prev))
	}
	if offset+size < total {
		links = append(links, link("next", offset+size))
	}
	return links
}

func facetIndexHref(preserved string) string {
	if preserved == "" {
		return booksFacetsPath
	}
	return booksFacetsPath + "?" + preserved
}

func preservedQuery(values url.Values) string {
	out := url.Values{}
	for k, vs := range values {
		if k == "cursor" || k == "page" {
			continue
		}
		for _, v := range vs {
			out.Add(k, v)
		}
	}
	return out.Encode()
}

func encodeCursor(c browseCursor) string {
	b, err := json.Marshal(c)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(raw string) (browseCursor, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return browseCursor{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		// accept the older std encoding too
		b, err = base64.URLEncoding.DecodeString(raw)
		if err != nil {
			// plain integer offset
			if n, err := strconv.Atoi(raw); err == nil {
				return browseCursor{Offset: n}, true
			}
			return browseCursor{}, false
		}
	}
	var c browseCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return browseCursor{}, false
	}
	return c, true
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func boolPtr(v bool) *bool { return &v }
