package httpapi

import (
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/x6ufeng/grimmory-go/internal/config"
	"github.com/x6ufeng/grimmory-go/internal/fswatch"
	"github.com/x6ufeng/grimmory-go/internal/storage"
	"github.com/x6ufeng/grimmory-go/internal/store"
	"github.com/x6ufeng/grimmory-go/internal/webui"
	"github.com/x6ufeng/grimmory-go/internal/ws"
)

// Server is the HTTP API and (optional) static frontend host.
type Server struct {
	Cfg    config.Config
	Store  *store.Store
	Layout storage.Layout
	Secret string

	Hub *ws.Hub

	Watcher *fswatch.Watcher

	scanMu sync.Mutex
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(s.cors())

	// Public
	r.Get("/api/v1/healthcheck", s.health)
	r.Get("/api/v1/version", s.version)
	r.Get("/api/v1/version/changelog", s.changelog)
	r.Get("/api/v1/public-settings", s.publicSettings)
	r.Get("/api/v1/setup/status", s.setupStatus)
	r.Post("/api/v1/setup", s.setup)
	r.Post("/api/v1/auth/login", s.login)
	r.Post("/api/v1/auth/refresh", s.refresh)
	r.Get("/api/v1/auth/remote", s.loginRemote)
	r.Get("/api/v1/auth/oidc/state", s.oidcState)
	r.Get("/api/v1/auth/oidc/redirect", s.oidcRedirect)
	r.Post("/api/v1/auth/oidc/callback", s.oidcCallback)
	r.Post("/api/v1/auth/oidc/mobile/callback", s.oidcMobileCallback)
	r.Post("/api/v1/auth/oidc/backchannel-logout", s.oidcBackchannelLogout)

	// STOMP-over-WebSocket (compatible subset for Angular rx-stomp).
	r.Get("/ws", s.serveWS)

	// OPDS (basic auth or JWT)
	r.Group(func(r chi.Router) {
		r.Use(s.opdsAuth)
		r.Get("/api/v1/opds", s.opdsRoot)
		r.Get("/api/v1/opds/search.opds", s.opdsSearchDesc)
		r.Get("/api/v2/opds", s.opdsRoot)
		r.Get("/api/v2/opds/search.opds", s.opdsSearchDesc)
		r.Get("/api/v1/opds/catalog", s.opdsCatalog)
		r.Get("/api/v2/opds/catalog", s.opdsCatalog)
		r.Get("/api/v1/opds/libraries", s.opdsLibraries)
		r.Get("/api/v2/opds/libraries", s.opdsLibraries)
		r.Get("/api/v1/opds/shelves", s.opdsShelves)
		r.Get("/api/v2/opds/shelves", s.opdsShelves)
		r.Get("/api/v1/opds/recent", s.opdsRecent)
		r.Get("/api/v2/opds/recent", s.opdsRecent)
		r.Get("/api/v1/opds/magic-shelves", s.opdsMagicShelves)
		r.Get("/api/v2/opds/magic-shelves", s.opdsMagicShelves)
		r.Get("/api/v1/opds/series", s.opdsSeries)
		r.Get("/api/v2/opds/series", s.opdsSeries)
		r.Get("/api/v1/opds/authors", s.opdsAuthorsNav)
		r.Get("/api/v2/opds/authors", s.opdsAuthorsNav)
		r.Get("/api/v1/opds/surprise", s.opdsSurprise)
		r.Get("/api/v2/opds/surprise", s.opdsSurprise)
		r.Get("/api/v1/opds/{bookId}/cover", s.opdsCover)
		r.Get("/api/v2/opds/{bookId}/cover", s.opdsCover)
		r.Get("/api/v1/opds/{bookId}/download", s.downloadBook)
		r.Get("/api/v2/opds/{bookId}/download", s.downloadBook)
		r.Get("/api/v1/opds/books/{bookId}/download", s.downloadBook)
		r.Get("/api/v2/opds/books/{bookId}/download", s.downloadBook)
	})

	// KOReader
	r.Group(func(r chi.Router) {
		r.Use(s.koreaderAuth)
		r.Get("/api/koreader/users/auth", s.koreaderAuthCheck)
		r.Put("/api/koreader/syncs/progress", s.koreaderPutProgress)
		r.Get("/api/koreader/syncs/progress/{bookHash}", s.koreaderGetProgress)
	})
	r.Post("/api/koreader/users/create", s.koreaderCreateUser)

	// Komga-compatible API (HTTP Basic against OPDS users)
	r.Route("/komga/api", func(r chi.Router) {
		r.Use(s.komgaAuth)
		r.Get("/v1/libraries", s.komgaLibraries)
		r.Get("/v1/libraries/{libraryId}", s.komgaLibrary)
		r.Get("/v1/series", s.komgaSeries)
		r.Get("/v1/series/{seriesId}", s.komgaSeriesDetail)
		r.Get("/v1/series/{seriesId}/books", s.komgaSeriesBooks)
		r.Get("/v1/series/{seriesId}/thumbnail", s.komgaSeriesThumbnail)
		r.Get("/v1/books", s.komgaBooks)
		r.Get("/v1/books/{bookId}", s.komgaBook)
		r.Get("/v1/books/{bookId}/pages", s.komgaBookPages)
		r.Get("/v1/books/{bookId}/pages/{pageNumber}", s.komgaBookPageImage)
		r.Get("/v1/books/{bookId}/file", s.komgaBookFile)
		r.Get("/v1/books/{bookId}/thumbnail", s.komgaBookThumbnail)
		r.Get("/v1/collections", s.komgaCollections)
		r.Get("/v2/users/me", s.komgaMe)
		r.Get("/v1/readlists", komgaNotImplemented)
		r.Post("/v1/readlists", komgaNotImplemented)
		r.Get("/v1/series/new", komgaNotImplemented)
		r.Get("/v1/series/updated", komgaNotImplemented)
		r.Post("/v1/series/list", komgaNotImplemented)
		r.Post("/v1/series/genres", komgaNotImplemented)
		r.Get("/v1/books/ondeck", komgaNotImplemented)
		r.Post("/v1/books/list", komgaNotImplemented)
		r.Post("/v1/books/{bookId}/readlists", komgaNotImplemented)
		r.Post("/v1/books/{bookId}/manifest", komgaNotImplemented)
		r.NotFound(komgaNotFound)
	})

	// Kobo
	r.Route("/api/kobo/{token}", func(r chi.Router) {
		r.Use(s.koboAuth)
		r.Get("/", s.koboInit)
		r.Get("/v1/initialization", s.koboInit)
		r.Get("/v1/library/sync", s.koboSync)
		r.Get("/v1/library/{bookId}/metadata", s.koboMetadata)
		r.Get("/v1/library/{bookId}/state", s.koboGetState)
		r.Put("/v1/library/{bookId}/state", s.koboPutState)
		r.Get("/v1/library/{bookId}/download", s.koboDownload)
		r.Get("/v1/books/{bookId}/download", s.koboDownload)
		r.Post("/v1/auth/device", s.koboDeviceAuth)
		r.Get("/v1/user/profile", s.koboProfile)
		r.Post("/v1/analytics/gettests", s.koboAnalyticsGetTests)
		r.Post("/v1/analytics/event", s.koboAnalyticsEvent)
		r.Get("/v1/deals", s.koboDeals)
		r.Delete("/v1/library/{bookId}", s.koboRemoveFromShelf)
		r.Post("/v1/products/{bookId}/nextread", s.koboNextRead)
		r.Post("/v1/products/{bookId}/rating/{rating}", s.koboRateBook)
		r.Get("/v1/books/{imageId}/{version}/thumbnail/{width}/{height}/{quality}/{isGreyscale}/image.jpg", s.koboThumbnail)
		r.Get("/v1/books/{imageId}/thumbnail/{width}/{height}/{quality}/{isGreyscale}/image.jpg", s.koboThumbnail)
		r.Get("/v1/books/{imageId}/{version}/thumbnail/{width}/{height}/image.jpg", s.koboThumbnail)
		r.Get("/v1/books/{imageId}/thumbnail/{width}/{height}/image.jpg", s.koboThumbnail)
		r.NotFound(s.koboFallback)
	})

	// Authenticated API
	r.Group(func(r chi.Router) {
		r.Use(s.jwtAuth)
		r.Post("/api/v1/auth/logout", s.logout)
		r.Post("/api/v1/auth/register", s.register)

		r.Get("/api/v1/users/me", s.usersMe)
		r.Get("/api/v1/app/users/me", s.usersMe)
		r.Get("/api/v1/users", s.listUsers)
		r.Get("/api/v1/users/{id}", s.getUser)
		r.Put("/api/v1/users/{id}", s.updateUser)
		r.Put("/api/v1/users/{id}/profile", s.updateProfile)
		r.Delete("/api/v1/users/{id}", s.deleteUser)
		r.Put("/api/v1/users/change-password", s.changePassword)
		r.Put("/api/v1/users/change-user-password", s.changeUserPassword)
		r.Put("/api/v1/users/{id}/settings", s.putUserSettings)

		r.Get("/api/v1/libraries", s.listLibraries)
		r.Get("/api/v1/path", s.listFolders)
		r.Post("/api/v1/libraries", s.createLibrary)
		r.Get("/api/v1/libraries/health", s.libraryHealth)
		r.Post("/api/v1/libraries/scan", s.scanAllLibraries)
		r.Get("/api/v1/libraries/{libraryId}", s.getLibrary)
		r.Put("/api/v1/libraries/{libraryId}", s.updateLibrary)
		r.Delete("/api/v1/libraries/{libraryId}", s.deleteLibrary)
		r.Get("/api/v1/libraries/{libraryId}/book", s.listLibraryBooks)
		r.Get("/api/v1/libraries/{libraryId}/book/{bookId}", s.getBook)
		r.Put("/api/v1/libraries/{libraryId}/refresh", s.rescanLibrary)
		r.Patch("/api/v1/libraries/{libraryId}/file-naming-pattern", s.setNamingPattern)
		r.Get("/api/v1/libraries/{libraryId}/format-counts", s.formatCounts)

		r.Get("/api/v1/books", s.listBooks)
		r.Get("/api/v1/books/page", s.pageBooks)
		r.Get("/api/v1/books/ids", s.bookIDs)
		r.Get("/api/v1/books/batch", s.batchBooks)
		r.Get("/api/v1/books/facets", s.bookFacetIndex)
		r.Get("/api/v1/books/facets/{key}", s.bookFacetPage)
		r.Get("/api/v1/books/{bookId}", s.getBook)
		r.Delete("/api/v1/books", s.deleteBooks)
		r.Post("/api/v1/books/physical", s.createPhysicalBook)
		r.Patch("/api/v1/books/{bookId}/physical", s.patchPhysical)
		r.Post("/api/v1/books/duplicates", s.findDuplicates)
		r.Post("/api/v1/books/{targetBookId}/attach-file", s.attachFile)
		r.Get("/api/v1/books/{bookId}/viewer-setting", s.getViewerSetting)
		r.Put("/api/v1/books/{bookId}/viewer-setting", s.putViewerSetting)
		r.Get("/api/v1/books/{bookId}/download-all", s.downloadAll)
		r.Get("/api/v1/books/{bookId}/cbx/metadata/comicinfo", s.comicInfo)
		r.Put("/api/v1/books/bulk-edit-metadata", s.bulkEditMetadata)
		r.Post("/api/v1/books/regenerate-covers", s.regenerateCovers)
		r.Post("/api/v1/books/bulk-regenerate-covers", s.bulkCoverOp("regenerate"))
		r.Post("/api/v1/books/bulk-generate-custom-covers", s.bulkCoverOp("custom"))
		r.Post("/api/v1/books/bulk-upload-cover", s.bulkUploadCover)
		r.Post("/api/v1/books/{bookId}/regenerate-cover", s.regenerateCover)
		r.Post("/api/v1/books/{bookId}/generate-custom-cover", s.regenerateCover)
		r.Post("/api/v1/books/{bookId}/regenerate-audiobook-cover", s.regenerateCover)
		r.Post("/api/v1/books/{bookId}/generate-custom-audiobook-cover", s.regenerateCover)
		r.Get("/api/v1/books/{bookId}/files", s.listBookFiles)
		r.Post("/api/v1/books/{bookId}/files", s.uploadAdditionalFile)
		r.Get("/api/v1/books/{bookId}/files/{fileId}/download", s.downloadBookFile)
		r.Delete("/api/v1/books/{bookId}/files/{fileId}", s.deleteBookFile)
		r.Post("/api/v1/books/{bookId}/files/{fileId}/detach", s.detachBookFile)
		r.Get("/api/v1/books/metadata/detail/{provider}/{providerItemId}", s.metadataProviderDetail)
		r.Get("/api/v1/books/{bookId}/download", s.downloadBook)
		r.Get("/api/v1/books/{bookId}/content", s.downloadBook)
		r.Post("/api/v1/books/progress", s.putProgress)
		r.Post("/api/v1/books/status", s.putReadStatus)
		r.Post("/api/v1/books/reset-progress", s.resetProgress)
		r.Put("/api/v1/books/personal-rating", s.putRating)
		r.Post("/api/v1/books/reset-personal-rating", s.resetRating)
		r.Post("/api/v1/books/shelves", s.assignShelves)

		r.Get("/api/v1/app/books", s.listBooks)
		r.Get("/api/v1/app/books/search", s.listBooks)
		r.Get("/api/v1/app/books/{bookId}", s.getBook)
		r.Get("/api/v1/app/books/{bookId}/progress", s.getProgress)
		r.Put("/api/v1/app/books/{bookId}/progress", s.putProgressForBook)
		r.Get("/api/v1/app/books/continue-reading", s.continueReading)
		r.Get("/api/v1/app/books/recently-added", s.recentlyAdded)
		r.Get("/api/v1/app/books/continue-listening", s.appBooksContinueListening)
		r.Get("/api/v1/app/books/ids", s.appBooksIDs)
		r.Get("/api/v1/app/books/random", s.appBooksRandom)
		r.Get("/api/v1/app/books/recently-scanned", s.appBooksRecentlyScanned)
		r.Get("/api/v1/app/authors", s.appAuthors)
		r.Get("/api/v1/app/authors/{authorId}", s.appAuthorDetail)
		r.Get("/api/v1/app/filter-options", s.appFilterOptions)
		r.Get("/api/v1/app/libraries", s.appLibraries)
		r.Get("/api/v1/app/series", s.appSeries)
		r.Get("/api/v1/app/series/{seriesName}/books", s.appSeriesBooks)
		r.Get("/api/v1/app/shelves", s.appShelves)
		r.Get("/api/v1/app/shelves/magic", s.appMagicShelves)
		r.Get("/api/v1/app/shelves/magic/{magicShelfId}/books", s.appMagicShelfBooks)
		r.Get("/api/v1/app/notebook/books", s.appNotebookBooks)
		r.Get("/api/v1/app/notebook/books/{bookId}/entries", s.appNotebookBookEntries)
		r.Put("/api/v1/app/notebook/entries/{entryId}", s.appNotebookUpdateEntry)
		r.Delete("/api/v1/app/notebook/entries/{entryId}", s.appNotebookDeleteEntry)
		r.Put("/api/v1/app/books/{bookId}/status", s.putReadStatusOne)
		r.Put("/api/v1/app/books/{bookId}/rating", s.putRatingOne)

		r.Get("/api/v1/media/book/{bookId}/cover", s.serveCover)
		r.Get("/api/v1/media/book/{bookId}/thumbnail", s.serveThumbnail)
		r.Post("/api/v1/books/{bookId}/metadata/cover/upload", s.uploadCover)
		r.Post("/api/v1/books/{bookId}/metadata/cover/from-url", s.coverFromURL)

		r.Get("/api/v1/shelves", s.listShelves)
		r.Post("/api/v1/shelves", s.createShelf)
		r.Get("/api/v1/shelves/{shelfId}", s.getShelf)
		r.Put("/api/v1/shelves/{shelfId}", s.updateShelf)
		r.Delete("/api/v1/shelves/{shelfId}", s.deleteShelf)
		r.Get("/api/v1/shelves/{shelfId}/books", s.shelfBooks)

		r.Get("/api/magic-shelves", s.listMagicShelves)
		r.Post("/api/magic-shelves", s.saveMagicShelf)
		r.Get("/api/magic-shelves/{id}", s.getMagicShelf)
		r.Delete("/api/magic-shelves/{id}", s.deleteMagicShelf)

		r.Get("/api/v1/authors", s.listAuthors)
		r.Get("/api/v1/authors/page", s.pageAuthors)
		r.Get("/api/v1/authors/facets", s.authorFacetIndex)
		r.Get("/api/v1/authors/facets/{facetName}", s.authorFacetPage)
		r.Get("/api/v1/authors/ids", s.authorIDs)
		r.Get("/api/v1/authors/{id}", s.getAuthor)
		r.Get("/api/v1/authors/{id}/photo", s.authorPhoto)
		r.Post("/api/v1/authors/{id}/photo/upload", s.uploadAuthorPhoto)
		r.Post("/api/v1/authors/{id}/photo/url", s.uploadAuthorPhotoURL)
		r.Put("/api/v1/authors/{id}", s.updateAuthor)
		r.Get("/api/v1/authors/{id}/search-metadata", s.searchAuthorMetadata)
		r.Post("/api/v1/authors/{id}/match", s.matchAuthor)
		r.Post("/api/v1/authors/{id}/quick-match", s.quickMatchAuthor)
		r.Get("/api/v1/authors/{id}/search-photos", s.searchAuthorPhotos)
		r.Post("/api/v1/authors/auto-match", s.autoMatchAuthors)
		r.Post("/api/v1/authors/unmatch", s.unmatchAuthors)
		r.Get("/api/authors/{id}/photo", s.authorPhoto)

		r.Get("/api/v1/books/{bookId}/recommendations", s.bookRecommendations)
		r.Get("/api/v1/books/{bookId}/sidecar", s.getSidecar)
		r.Get("/api/v1/books/{bookId}/sidecar/status", s.sidecarStatus)
		r.Post("/api/v1/books/{bookId}/sidecar/export", s.exportSidecar)
		r.Post("/api/v1/books/{bookId}/sidecar/import", s.importSidecar)
		r.Post("/api/v1/libraries/{libraryId}/sidecar/export-all", s.bulkExportSidecars)
		r.Post("/api/v1/libraries/{libraryId}/sidecar/import-all", s.bulkImportSidecars)

		r.Get("/api/v1/users/{userId}/content-restrictions", s.listContentRestrictions)
		r.Post("/api/v1/users/{userId}/content-restrictions", s.addContentRestriction)
		r.Put("/api/v1/users/{userId}/content-restrictions", s.replaceContentRestrictions)
		r.Delete("/api/v1/users/{userId}/content-restrictions/{restrictionId}", s.deleteContentRestriction)
		r.Delete("/api/v1/users/{userId}/content-restrictions", s.deleteAllContentRestrictions)

		r.Get("/api/v1/reviews", s.listReviews)
		r.Get("/api/v2/book-notes/book/{bookId}", s.listBookNotesV2)
		r.Post("/api/v2/book-notes", s.createBookNoteV2)
		r.Put("/api/v2/book-notes/{id}", s.updateBookNoteV2)
		r.Delete("/api/v2/book-notes/{id}", s.deleteBookNoteV2)

		r.Post("/api/v1/reading-sessions", s.createReadingSession)
		r.Get("/api/v1/reading-sessions", s.listReadingSessions)
		r.Get("/api/v1/bookmarks", s.listBookmarks)
		r.Post("/api/v1/bookmarks", s.createBookmark)
		r.Delete("/api/v1/bookmarks/{id}", s.deleteBookmark)

		r.Get("/api/v1/user-stats/heatmap", s.usReadingHeatmap)
		r.Get("/api/v1/user-stats/reading-dates", s.usReadingDates)
		r.Get("/api/v1/user-stats/reading/heatmap", s.usReadingHeatmap)
		r.Get("/api/v1/user-stats/reading/heatmap/monthly", s.usReadingHeatmap)
		r.Get("/api/v1/user-stats/reading/dates", s.usReadingDates)
		r.Get("/api/v1/user-stats/reading/timeline", s.usReadingTimeline)
		r.Get("/api/v1/user-stats/reading/speed", s.usReadingSpeed)
		r.Get("/api/v1/user-stats/reading/peak-hours", s.usPeakHours(false))
		r.Get("/api/v1/user-stats/reading/favorite-days", s.usFavoriteDays(false))
		r.Get("/api/v1/user-stats/reading/genres", s.usGenres(false))
		r.Get("/api/v1/user-stats/reading/completion-timeline", s.usCompletionTimeline)
		r.Get("/api/v1/user-stats/reading/book-completion-heatmap", s.usBookCompletionHeatmap)
		r.Get("/api/v1/user-stats/reading/page-turner-scores", s.usPageTurner)
		r.Get("/api/v1/user-stats/reading/completion-race", s.usCompletionRace)
		r.Get("/api/v1/user-stats/reading/book-distributions", s.usBookDistributions)
		r.Get("/api/v1/user-stats/reading/session-scatter", s.usSessionScatter(false))
		r.Get("/api/v1/user-stats/reading/streak", s.usStreak)
		r.Get("/api/v1/user-stats/reading/book-timeline", s.usBookTimeline)
		r.Get("/api/v1/user-stats/listening/heatmap/monthly", s.usListeningHeatmapMonthly)
		r.Get("/api/v1/user-stats/listening/weekly-trend", s.usWeeklyTrend)
		r.Get("/api/v1/user-stats/listening/completion", s.usListeningCompletion)
		r.Get("/api/v1/user-stats/listening/monthly-pace", s.usMonthlyPace)
		r.Get("/api/v1/user-stats/listening/finish-funnel", s.usFinishFunnel)
		r.Get("/api/v1/user-stats/listening/peak-hours", s.usPeakHours(true))
		r.Get("/api/v1/user-stats/listening/favorite-days", s.usFavoriteDays(true))
		r.Get("/api/v1/user-stats/listening/genres", s.usGenres(true))
		r.Get("/api/v1/user-stats/listening/authors", s.usListeningAuthors)
		r.Get("/api/v1/user-stats/listening/session-scatter", s.usSessionScatter(true))
		r.Get("/api/v1/user-stats/listening/longest-books", s.usLongestBooks)
		r.Get("/api/v1/stats/library/distribution/{dimension}", s.statsLibraryDistribution)
		r.Get("/api/v1/stats/library/top/{kind}", s.statsLibraryTop)
		r.Get("/api/v1/stats/reading/distribution/{dimension}", s.statsReadingDistribution)
		r.Get("/api/v1/stats/reading/length", s.statsReadingLength)
		r.Get("/api/v1/stats/reading/comparison", s.statsReadingComparison)
		r.Get("/api/v1/stats/reading/decade", s.statsReadingDecade)
		r.Get("/api/v1/stats/reading/flow", s.statsReadingFlow)
		r.Get("/api/v1/stats/reading/activity", s.statsReadingActivity)
		r.Get("/api/v1/stats/reading/slots", s.statsReadingSlots)
		r.Get("/api/v1/stats/reading/days", s.statsReadingDays)
		r.Get("/api/v1/stats/reading/genres", s.statsReadingGenres)
		r.Get("/api/v1/stats/reading/week", s.statsReadingWeek)
		r.Get("/api/v1/stats/reading/days-to-finish", s.statsReadingDaysToFinish)
		r.Get("/api/v1/stats/reading/series/summary", s.statsReadingSeriesSummary)
		r.Get("/api/v1/stats/reading/series", s.statsReadingSeries)
		r.Get("/api/v1/stats/reading/profile", s.statsReadingProfile)
		r.Post("/api/v1/auth/oidc/test", s.oidcTest)
		r.Get("/api/v1/series", s.listSeries)
		r.Get("/api/v1/tags", s.listTags)
		r.Get("/api/v1/categories", s.listCategories)

		r.Get("/api/v1/settings", s.getSettings)
		r.Put("/api/v1/settings", s.putSettings)

		r.Get("/api/v1/custom-fonts", s.listCustomFonts)
		r.Post("/api/v1/custom-fonts/upload", s.uploadCustomFont)
		r.Delete("/api/v1/custom-fonts/{fontId}", s.deleteCustomFont)
		r.Get("/api/v1/custom-fonts/{fontId}/file", s.serveCustomFont)

		r.Get("/api/v1/bookdrop/files", s.listBookdrop)
		r.Get("/api/v1/bookdrop/notification", s.bookdropNotify)
		r.Get("/api/v1/bookdrop/notifications", s.bookdropNotify) // legacy alias
		r.Post("/api/v1/bookdrop/imports/finalize", s.finalizeBookdrop)
		r.Post("/api/v1/bookdrop/finalize", s.finalizeBookdrop) // legacy alias
		r.Post("/api/v1/bookdrop/files/discard", s.discardBookdropFiles)
		r.Post("/api/v1/bookdrop/rescan", s.rescanBookdrop)
		r.Post("/api/v1/bookdrop/files/extract-pattern", s.extractBookdropPattern)
		r.Post("/api/v1/bookdrop/files/bulk-edit", s.bulkEditBookdrop)
		r.Delete("/api/v1/bookdrop/files/{id}", s.deleteBookdropFile)
		r.Get("/api/v1/media/bookdrop/{bookdropId}/cover", s.bookdropCover)

		r.Post("/api/v1/metadata/fetch", s.fetchMetadata)
		r.Post("/api/v1/books/{bookId}/metadata/prospective", s.prospectiveMetadata)
		r.Post("/api/v1/books/{bookId}/metadata/covers", s.prospectiveCovers)
		r.Post("/api/v1/books/metadata/isbn-lookup", s.isbnLookup)
		r.Get("/api/v1/books/{bookId}/file-metadata", s.fileMetadata)
		r.Put("/api/v1/books/{bookId}/metadata", s.updateMetadata)
		r.Post("/api/v1/metadata/refresh", s.refreshMetadata)
		r.Post("/api/v1/books/metadata/manage/consolidate", s.consolidateMetadata)
		r.Post("/api/v1/books/metadata/manage/delete", s.deleteMetadataValues)

		r.Get("/api/v1/annotations", s.listAnnotations)
		r.Post("/api/v1/annotations", s.createAnnotation)
		r.Put("/api/v1/annotations/{id}", s.updateAnnotation)
		r.Delete("/api/v1/annotations/{id}", s.deleteAnnotation)

		r.Get("/api/v1/tasks", s.listTasks)
		r.Get("/api/v1/tasks/last", s.lastTasks)
		r.Post("/api/v1/tasks/start", s.startTask)
		r.Delete("/api/v1/tasks/{taskId}/cancel", s.cancelTask)
		r.Patch("/api/v1/tasks/{taskType}/cron", s.updateTaskCron)
		r.Get("/api/v1/audit-logs", s.listAuditLogs)
		r.Get("/api/v1/audit-logs/usernames", s.auditUsernames)
		r.Get("/api/v1/admin/oidc-group-mappings", s.listOidcGroupMappings)
		r.Post("/api/v1/admin/oidc-group-mappings", s.createOidcGroupMapping)
		r.Put("/api/v1/admin/oidc-group-mappings/{id}", s.updateOidcGroupMapping)
		r.Delete("/api/v1/admin/oidc-group-mappings/{id}", s.deleteOidcGroupMapping)
		r.Get("/api/v2/opds-users", s.listOpdsUsersV2)
		r.Post("/api/v2/opds-users", s.createOpdsUserV2)
		r.Patch("/api/v2/opds-users/{id}", s.updateOpdsUserV2)
		r.Delete("/api/v2/opds-users/{id}", s.deleteOpdsUserV2)
		r.Get("/api/v1/icons", s.listIcons)
		r.Post("/api/v1/icons", s.createIcon)
		r.Post("/api/v1/icons/batch", s.createIconsBatch)
		r.Get("/api/v1/icons/all/content", s.getAllIconContents)
		r.Get("/api/v1/icons/{svgName}/content", s.getIconContent)
		r.Delete("/api/v1/icons/{svgName}", s.deleteIcon)
		r.Get("/api/v1/notebook", s.listNotebook)
		r.Get("/api/v1/notebook/export", s.exportNotebook)
		r.Get("/api/v1/notebook/books", s.notebookBooks)
		r.Get("/api/v1/hardcover-sync-settings", s.getHardcoverSyncSettings)
		r.Put("/api/v1/hardcover-sync-settings", s.putHardcoverSyncSettings)
		r.Get("/api/v1/pdf-annotations/book/{bookId}", s.getPdfAnnotations)
		r.Put("/api/v1/pdf-annotations/book/{bookId}", s.putPdfAnnotations)
		r.Delete("/api/v1/pdf-annotations/book/{bookId}", s.deletePdfAnnotations)
		r.Get("/api/v1/reviews/book/{bookId}", s.listBookReviews)
		r.Post("/api/v1/reviews/book/{bookId}/refresh", s.refreshBookReviews)
		r.Delete("/api/v1/reviews/book/{bookId}", s.deleteBookReviewsForBook)
		r.Delete("/api/v1/reviews/{id}", s.deleteBookReview)
		r.Get("/api/v1/book-notes/book/{bookId}", s.listBookNotes)
		r.Post("/api/v1/book-notes", s.upsertBookNote)
		r.Delete("/api/v1/book-notes/{noteId}", s.deleteBookNote)
		r.Get("/api/v2/book-notes/{id}", s.getBookNoteV2)
		r.Get("/api/v1/bookmarks/book/{bookId}", s.listBookmarksForBook)
		r.Get("/api/v1/bookmarks/{bookmarkId}", s.getBookmark)
		r.Put("/api/v1/bookmarks/{bookmarkId}", s.updateBookmark)
		r.Delete("/api/v1/authors", s.deleteAuthors)
		r.Get("/api/v1/authors/book/{bookId}", s.authorsForBook)
		r.Get("/api/v1/authors/by-name", s.authorByName)
		r.Get("/api/v1/email/providers/{id}", s.getEmailProvider)
		r.Patch("/api/v1/email/providers/{id}/set-default", s.setDefaultEmailProvider)
		r.Get("/api/v1/email/recipients/{id}", s.getEmailRecipient)
		r.Patch("/api/v1/email/recipients/{id}/set-default", s.setDefaultEmailRecipient)
		r.Get("/api/metadata/tasks/active", s.listActiveMetadataTasks)
		r.Get("/api/metadata/tasks/{taskId}", s.getMetadataTask)
		r.Delete("/api/metadata/tasks/{taskId}", s.deleteMetadataTask)
		r.Post("/api/metadata/tasks/{taskId}/proposals/{proposalId}/status", s.setMetadataProposalStatus)
		r.Get("/api/v1/media/author/{authorId}/photo", s.authorPhotoMedia)
		r.Get("/api/v1/media/author/{authorId}/thumbnail", s.authorPhotoMedia)
		r.Get("/api/v1/media/book/{bookId}/audiobook-cover", s.audiobookCoverMedia)
		r.Get("/api/v1/media/book/{bookId}/audiobook-thumbnail", s.audiobookCoverMedia)
		r.Get("/api/v1/annotations/book/{bookId}", s.listAnnotationsForBook)
		r.Get("/api/v1/annotations/{annotationId}", s.getAnnotation)
		r.Get("/api/v1/audiobooks/{bookId}/info", s.audiobookInfo)
		r.Get("/api/v1/audiobooks/{bookId}/stream", s.audiobookStream)
		r.Get("/api/v1/audiobooks/{bookId}/track/{trackIndex}/stream", s.audiobookTrackStream)
		r.Get("/api/v1/audiobooks/{bookId}/cover", s.audiobookCover)
		r.Post("/api/v1/books/{bookId}/metadata/audiobook-cover/from-url", s.audiobookCoverFromURL)
		r.Get("/api/v1/cbx/{bookId}/page-info", s.cbxPageInfo)
		r.Get("/api/v1/cbx/{bookId}/page-dimensions", s.cbxPageDimensions)
		r.Get("/api/v1/epub/{bookId}/info", s.epubInfo)
		r.Get("/api/v1/epub/{bookId}/file/{*filePath}", s.epubFileWildcard)
		r.Get("/api/v1/metadata/providers/{provider}/fetch/{providerItemId}", s.metadataProviderFetch)
		r.Get("/api/v1/pdf/{bookId}/info", s.pdfInfo)
		r.Get("/api/v1/pdf/{bookId}/pages", s.pdfPages)
		r.Get("/api/v1/reading-sessions/book/{bookId}", s.readingSessionsForBook)
		r.Get("/api/v1/koreader-users/me", s.koreaderMe)
		r.Put("/api/v1/koreader-users/me", s.koreaderUpdateMe)
		r.Patch("/api/v1/koreader-users/me/sync", s.koreaderSyncToggle)
		r.Post("/api/v1/auth/oidc", s.oidcPostAlias)
		r.Post("/api/v1/authors", s.createAuthor)
		r.Post("/api/v1/books", s.createBookAlias)
		r.Post("/api/v1/files", s.filesUploadAlias)
		r.Post("/api/v1/files/move", s.filesMove)
		r.Post("/api/v1/settings/oidc/test", s.oidcTestPost)
		r.Put("/api/v1/books/{bookId}/content", s.bookContentPut)
		r.Post("/api/v1/tasks", s.createTask)

		r.Get("/api/v1/kobo-settings", s.koboSettings)
		r.Put("/api/v1/kobo-settings/token", s.koboSettingsToken)
		r.Put("/api/v1/kobo-settings", s.updateKoboSettings)
		r.Get("/api/v1/kobo/settings", s.koboSettings) // legacy alias
		r.Get("/api/v1/koreader/user", s.koreaderUserInfo)
		r.Get("/api/v1/koreader-users/me", s.koreaderUserInfo)

		r.Get("/api/v1/email/providers", s.listEmailProviders)
		r.Post("/api/v1/email/providers", s.saveEmailProvider)
		r.Put("/api/v1/email/providers/{id}", s.saveEmailProvider)
		r.Delete("/api/v1/email/providers/{id}", s.deleteEmailProvider)
		r.Get("/api/v1/email/recipients", s.listEmailRecipients)
		r.Post("/api/v1/email/recipients", s.saveEmailRecipient)
		r.Put("/api/v1/email/recipients/{id}", s.saveEmailRecipient)
		r.Delete("/api/v1/email/recipients/{id}", s.deleteEmailRecipient)
		r.Post("/api/v1/email/send", s.sendBookEmail)
		r.Post("/api/v1/email/book", s.sendBookEmail)
		r.Post("/api/v1/email/book/{bookId}", s.sendBookEmail)

		r.Post("/api/v1/files/upload", s.uploadFiles)
		r.Post("/api/v1/files/upload/bookdrop", s.uploadBookdrop)

		r.Get("/api/v1/metadata/providers", s.listMetadataProviders)
		r.Put("/api/v1/books/metadata/toggle-all-lock", s.toggleAllMetadataLocks)
		r.Put("/api/v1/books/metadata/toggle-field-locks", s.toggleFieldLocks)
		r.Post("/api/v1/books/metadata/recalculate-match-scores", s.recalculateMatchScores)
		r.Post("/api/v1/books/{bookId}/metadata/audiobook-cover/upload", s.uploadAudiobookCover)

		// Reader streaming (JWT also accepted as ?token=)
		r.Get("/api/v1/epub/{bookId}/file", s.downloadBook)
		r.Get("/api/v1/epub/{bookId}/file/*", s.downloadBook)
		r.Get("/api/v1/pdf/{bookId}/file", s.downloadBook)
		r.Get("/api/v1/cbx/{bookId}/pages/{pageNumber}", s.cbxPage)
		r.Get("/api/v1/media/book/{bookId}/cbx/pages/{pageNumber}", s.cbxPage)
		r.Get("/api/v1/cbx/{bookId}/pages", s.cbxCount)
		r.Get("/api/v1/audiobooks/{bookId}/chapters", s.audiobookChapters)
		r.Get("/api/v1/media/book/{bookId}/audio", s.streamAudiobook)
		r.Get("/api/v1/audiobooks/{bookId}/file", s.streamAudiobook)
		r.Get("/api/v1/books/{bookId}/kepub", s.downloadKepub)
		r.Post("/api/v1/books/{bookId}/kepub", s.convertKepub)
		r.Get("/api/v1/epub/{bookId}/nav", s.epubNav)
		r.Get("/api/v1/epub/{bookId}/file", s.epubPart)
	})

	if s.Cfg.APIDocsEnabled {
		r.Get("/api/docs", s.apiDocs)
		r.Get("/api/openapi.json", s.openapi)
	}

	s.mountFrontend(r)
	return r
}

func (s *Server) cors() func(http.Handler) http.Handler {
	origins := s.Cfg.AllowedOrigins
	if len(origins) == 0 || (len(origins) == 1 && origins[0] == "*") {
		origins = []string{"*"}
	}
	return cors.Handler(cors.Options{
		AllowedOrigins:   origins,
		AllowedMethods:   []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Cache-Control", "Content-Type", "Range", "If-None-Match", "If-Modified-Since", "Origin", "X-Kobo-SyncToken", "x-kobo-synctoken", "x-auth-user", "x-auth-key"},
		ExposedHeaders:   []string{"Content-Disposition", "Accept-Ranges", "Content-Range", "Content-Length", "ETag", "Date", "Last-Modified", "X-Kobo-SyncToken"},
		AllowCredentials: true,
	})
}

func (s *Server) mountFrontend(r chi.Router) {
	webDir := s.Cfg.WebDir
	index := filepath.Join(webDir, "index.html")
	if _, err := os.Stat(index); err != nil {
		// Serve the embedded Chinese UI when no Angular build is present.
		r.Handle("/*", webui.Handler())
		return
	}
	root := http.Dir(webDir)
	fileServer := http.FileServer(root)
	r.Get("/*", func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") || strings.HasPrefix(req.URL.Path, "/komga/") {
			http.NotFound(w, req)
			return
		}
		p := strings.TrimPrefix(req.URL.Path, "/")
		if p != "" {
			if f, err := root.Open(p); err == nil {
				stat, _ := f.(fs.File).Stat()
				if stat != nil && !stat.IsDir() {
					f.Close()
					fileServer.ServeHTTP(w, req)
					return
				}
				if f != nil {
					if c, ok := f.(io.Closer); ok {
						c.Close()
					}
				}
			}
		}
		http.ServeFile(w, req, index)
	})
}

func (s *Server) placeholderIndex(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>Grimmory Go</title>
<style>body{font-family:system-ui,sans-serif;max-width:42rem;margin:4rem auto;padding:0 1.25rem;line-height:1.5;color:#1b1b1b}
code{background:#f3f3f3;padding:.1rem .3rem;border-radius:4px}</style></head>
<body>
<h1>Grimmory Go</h1>
<p>The Go library server is running. Point the original Angular frontend at this origin, or drop a production build into <code>web/dist</code> and restart.</p>
<ul>
<li><a href="/api/v1/healthcheck">Healthcheck</a></li>
<li>First-run setup: <code>POST /api/v1/setup</code></li>
<li>Sign in: <code>POST /api/v1/auth/login</code></li>
</ul>
</body></html>`)
}

func (s *Server) apiDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!DOCTYPE html><html><body><p>See <a href="/api/openapi.json">/api/openapi.json</a> for a brief description of this Go API.</p></body></html>`)
}

func (s *Server) openapi(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":   "Grimmory Go",
			"version": s.Cfg.Version,
			"description": "Go reimplementation of the Grimmory self-hosted library server. " +
				"Core routes under /api/v1 are shaped to work with the upstream Angular client where practical.",
		},
	})
}

func (s *Server) logErr(op string, err error) {
	if err != nil {
		slog.Error(op, "err", err)
	}
}
