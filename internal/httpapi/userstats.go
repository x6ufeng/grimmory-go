package httpapi

import (
	"net/http"
)

// User-stats endpoints (parity with upstream UserStatsController).
// All require the canAccessUserStats permission or admin.

func (s *Server) usReadingHeatmap(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	year := queryInt(r, "year", 0)
	if year <= 0 {
		writeErr(w, 400, "year is required")
		return
	}
	month := queryInt(r, "month", 0)
	out, err := s.Store.UserStatsHeatmap(r.Context(), u.ID, year, month, false)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usReadingDates(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsHeatmap(r.Context(), u.ID, 0, 0, true)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usReadingTimeline(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	year := queryInt(r, "year", 0)
	week := queryInt(r, "week", 0)
	if year <= 0 || week <= 0 {
		writeErr(w, 400, "year and week are required")
		return
	}
	out, err := s.Store.UserStatsTimelineWeek(r.Context(), u.ID, year, week)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usReadingSpeed(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	year := queryInt(r, "year", 0)
	if year <= 0 {
		writeErr(w, 400, "year is required")
		return
	}
	out, err := s.Store.UserStatsSpeed(r.Context(), u.ID, year)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usPeakHours(listening bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.requireUserStats(w, r)
		if !ok {
			return
		}
		year := queryInt(r, "year", 0)
		month := queryInt(r, "month", 0)
		out, err := s.Store.UserStatsPeakHours(r.Context(), u.ID, year, month, listening)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, out)
	}
}

func (s *Server) usFavoriteDays(listening bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.requireUserStats(w, r)
		if !ok {
			return
		}
		year := queryInt(r, "year", 0)
		month := queryInt(r, "month", 0)
		out, err := s.Store.UserStatsFavoriteDays(r.Context(), u.ID, year, month, listening)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, out)
	}
}

func (s *Server) usGenres(listening bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.requireUserStats(w, r)
		if !ok {
			return
		}
		out, err := s.Store.UserStatsGenres(r.Context(), u.ID, listening)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, out)
	}
}

func (s *Server) usCompletionTimeline(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	year := queryInt(r, "year", 0)
	if year <= 0 {
		writeErr(w, 400, "year is required")
		return
	}
	out, err := s.Store.UserStatsCompletionTimeline(r.Context(), u.ID, year)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usBookCompletionHeatmap(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsBookCompletionHeatmap(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usPageTurner(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsPageTurner(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usCompletionRace(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	year := queryInt(r, "year", 0)
	if year <= 0 {
		writeErr(w, 400, "year is required")
		return
	}
	out, err := s.Store.UserStatsCompletionRace(r.Context(), u.ID, year)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usBookDistributions(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsBookDistributions(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usSessionScatter(listening bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.requireUserStats(w, r)
		if !ok {
			return
		}
		year := queryInt(r, "year", 0)
		out, err := s.Store.UserStatsSessionScatter(r.Context(), u.ID, year, listening)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, 200, out)
	}
}

func (s *Server) usStreak(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsStreak(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usBookTimeline(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	year := queryInt(r, "year", 0)
	if year <= 0 {
		writeErr(w, 400, "year is required")
		return
	}
	out, err := s.Store.UserStatsBookTimeline(r.Context(), u.ID, year)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usListeningHeatmapMonthly(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	year := queryInt(r, "year", 0)
	month := queryInt(r, "month", 0)
	if year <= 0 || month <= 0 {
		writeErr(w, 400, "year and month are required")
		return
	}
	out, err := s.Store.UserStatsListeningHeatmapMonth(r.Context(), u.ID, year, month)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usWeeklyTrend(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsWeeklyTrend(r.Context(), u.ID, queryInt(r, "weeks", 26))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usListeningCompletion(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsListeningCompletion(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usMonthlyPace(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsMonthlyPace(r.Context(), u.ID, queryInt(r, "months", 12))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usFinishFunnel(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsFinishFunnel(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usListeningAuthors(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsListeningAuthors(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) usLongestBooks(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireUserStats(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UserStatsLongestBooks(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}
