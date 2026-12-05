package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/store"
)

func (s *Server) requireLibraryStats(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	u, ok := requireUser(w, r)
	if !ok {
		return AuthUser{}, false
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessLibraryStats {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return AuthUser{}, false
	}
	return u, true
}

func (s *Server) requireUserStats(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	u, ok := requireUser(w, r)
	if !ok {
		return AuthUser{}, false
	}
	if !u.Permissions.Admin && !u.Permissions.CanAccessUserStats {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return AuthUser{}, false
	}
	return u, true
}

func (s *Server) statsScope(r *http.Request, u AuthUser) store.StatsScope {
	scope := store.StatsScope{
		UserID: u.ID,
		Admin:  u.Permissions.Admin,
		Query:  strings.TrimSpace(r.URL.Query().Get("query")),
	}
	for _, raw := range r.URL.Query()["facet"] {
		token := strings.TrimSpace(raw)
		token = strings.TrimPrefix(token, "+")
		token = strings.TrimPrefix(token, "-")
		if strings.HasPrefix(token, "library:") {
			idStr := strings.TrimPrefix(token, "library:")
			if id, err := strconv.ParseInt(idStr, 10, 64); err == nil && id > 0 {
				if s.Store.UserCanAccessLibrary(r.Context(), u.ID, id, u.Permissions.Admin) {
					scope.LibraryID = &id
				}
			}
		}
	}
	return scope
}

func (s *Server) statsLibraryDistribution(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireLibraryStats(w, r)
	if !ok {
		return
	}
	dim := pathParam(r, "dimension")
	out, err := s.Store.StatsLibraryDistribution(r.Context(), s.statsScope(r, u), dim)
	if err != nil {
		if strings.Contains(err.Error(), "unknown dimension") {
			writeErr(w, 400, err.Error())
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsLibraryTop(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireLibraryStats(w, r)
	if !ok {
		return
	}
	kind := pathParam(r, "kind")
	by := r.URL.Query().Get("by")
	if by == "" {
		by = "books"
	}
	out, err := s.Store.StatsTop(r.Context(), s.statsScope(r, u), kind, by)
	if err != nil {
		if strings.Contains(err.Error(), "unknown kind") {
			writeErr(w, 400, err.Error())
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingDistribution(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	dim := pathParam(r, "dimension")
	out, err := s.Store.StatsReadingDistribution(r.Context(), s.statsScope(r, u), dim)
	if err != nil {
		if strings.Contains(err.Error(), "unknown dimension") {
			writeErr(w, 400, err.Error())
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingLength(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.StatsLength(r.Context(), s.statsScope(r, u))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingComparison(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.StatsComparison(r.Context(), s.statsScope(r, u))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingDecade(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.StatsDecade(r.Context(), s.statsScope(r, u))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingFlow(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.StatsBookFlow(r.Context(), s.statsScope(r, u))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingActivity(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.StatsActivity(r.Context(), s.statsScope(r, u))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingSlots(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	period := r.URL.Query().Get("period")
	if period == "" {
		period = "all"
	}
	out, err := s.Store.StatsSlots(r.Context(), s.statsScope(r, u), period)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingDays(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	year := r.URL.Query().Get("year")
	if year == "" {
		writeErr(w, 400, "year required")
		return
	}
	out, err := s.Store.StatsDays(r.Context(), s.statsScope(r, u), year)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingGenres(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.StatsGenres(r.Context(), s.statsScope(r, u))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingWeek(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	week := r.URL.Query().Get("week")
	if week == "" {
		writeErr(w, 400, "week required")
		return
	}
	out, err := s.Store.StatsWeek(r.Context(), s.statsScope(r, u), week)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingDaysToFinish(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	year := r.URL.Query().Get("year")
	if year == "" {
		writeErr(w, 400, "year required")
		return
	}
	out, err := s.Store.StatsDaysToFinish(r.Context(), s.statsScope(r, u), year)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingSeriesSummary(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.StatsSeriesSummary(r.Context(), s.statsScope(r, u))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingSeries(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	out, err := s.Store.StatsSeriesPage(r.Context(), s.statsScope(r, u),
		r.URL.Query().Get("search"), r.URL.Query().Get("state"), r.URL.Query().Get("sort"), page)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) statsReadingProfile(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.StatsProfile(r.Context(), s.statsScope(r, u))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}
