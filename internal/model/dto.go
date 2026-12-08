// Package model holds JSON request/response types that mirror upstream
// Grimmory API shapes so the Angular client can talk to this server.
package model

import (
	"encoding/json"
	"time"
)

// SuccessResponse is the wrapper used by setup, healthcheck, and a
// number of other endpoints: {status, message, data, timestamp}.
type SuccessResponse[T any] struct {
	Status    int    `json:"status"`
	Message   string `json:"message"`
	Data      T      `json:"data,omitempty"`
	Timestamp string `json:"timestamp"`
}

func OK[T any](message string, data T) SuccessResponse[T] {
	return SuccessResponse[T]{
		Status:    200,
		Message:   message,
		Data:      data,
		Timestamp: LocalNow(),
	}
}

func OKMsg(message string) SuccessResponse[any] {
	return SuccessResponse[any]{
		Status:    200,
		Message:   message,
		Timestamp: LocalNow(),
	}
}

// ErrorResponse is the upstream error body.
type ErrorResponse struct {
	Status    int      `json:"status"`
	Message   string   `json:"message"`
	Timestamp string   `json:"timestamp"`
	Details   []string `json:"details,omitempty"`
}

func NewError(status int, message string, details ...string) ErrorResponse {
	e := ErrorResponse{Status: status, Message: message, Timestamp: LocalNow()}
	if len(details) > 0 {
		e.Details = details
	}
	return e
}

func LocalNow() string {
	return time.Now().Format("2006-01-02T15:04:05")
}

func InstantPtr(t *time.Time) *string {
	if t == nil || t.IsZero() {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

func Instant(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// HealthcheckResponse is wrapped in SuccessResponse by GET /api/v1/healthcheck.
type HealthcheckResponse struct {
	Status    string `json:"status"`
	Message   string `json:"message"`
	Timestamp string `json:"timestamp"`
	Version   string `json:"version"`
}

type VersionInfo struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
}

type ReleaseNote struct {
	Version string `json:"version,omitempty"`
	Notes   string `json:"notes,omitempty"`
}

type PublicAppSetting struct {
	OidcEnabled         bool           `json:"oidcEnabled"`
	RemoteAuthEnabled   bool           `json:"remoteAuthEnabled"`
	OidcProviderDetails map[string]any `json:"oidcProviderDetails,omitempty"`
	OidcForceOnlyMode   bool           `json:"oidcForceOnlyMode"`
}

type AccessTokenDto struct {
	AccessToken       string `json:"accessToken"`
	RefreshToken      string `json:"refreshToken,omitempty"`
	Expires           int64  `json:"expires"`
	IsDefaultPassword *bool  `json:"isDefaultPassword,omitempty"`
}

type UserLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type RefreshTokenRequest struct {
	RefreshToken string `json:"refreshToken"`
}

type LogoutRequest struct {
	RefreshToken string `json:"refreshToken"`
}

type LogoutResponse struct {
	LogoutURL *string `json:"logoutUrl"`
}

type InitialUserRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

type UserCreateRequest struct {
	Username    string          `json:"username"`
	Password    string          `json:"password"`
	Name        string          `json:"name"`
	Email       string          `json:"email"`
	Libraries   []int64         `json:"selectedLibraries"`
	Permissions map[string]bool `json:"-"`
	// Flattened permission flags from upstream UserCreateRequest:
	PermissionUpload                        bool `json:"permissionUpload"`
	PermissionDownload                      bool `json:"permissionDownload"`
	PermissionEditMetadata                  bool `json:"permissionEditMetadata"`
	PermissionManageLibrary                 bool `json:"permissionManageLibrary"`
	PermissionEmailBook                     bool `json:"permissionEmailBook"`
	PermissionDeleteBook                    bool `json:"permissionDeleteBook"`
	PermissionAccessOpds                    bool `json:"permissionAccessOpds"`
	PermissionSyncKoreader                  bool `json:"permissionSyncKoreader"`
	PermissionSyncKobo                      bool `json:"permissionSyncKobo"`
	PermissionAdmin                         bool `json:"permissionAdmin"`
	PermissionManageMetadataConfig          bool `json:"permissionManageMetadataConfig"`
	PermissionAccessBookdrop                bool `json:"permissionAccessBookdrop"`
	PermissionAccessLibraryStats            bool `json:"permissionAccessLibraryStats"`
	PermissionAccessUserStats               bool `json:"permissionAccessUserStats"`
	PermissionAccessTaskManager             bool `json:"permissionAccessTaskManager"`
	PermissionManageGlobalPreferences       bool `json:"permissionManageGlobalPreferences"`
	PermissionManageIcons                   bool `json:"permissionManageIcons"`
	PermissionManageFonts                   bool `json:"permissionManageFonts"`
	PermissionBulkAutoFetchMetadata         bool `json:"permissionBulkAutoFetchMetadata"`
	PermissionBulkCustomFetchMetadata       bool `json:"permissionBulkCustomFetchMetadata"`
	PermissionBulkEditMetadata              bool `json:"permissionBulkEditMetadata"`
	PermissionBulkRegenerateCover           bool `json:"permissionBulkRegenerateCover"`
	PermissionMoveOrganizeFiles             bool `json:"permissionMoveOrganizeFiles"`
	PermissionBulkLockUnlockMetadata        bool `json:"permissionBulkLockUnlockMetadata"`
	PermissionBulkResetBookloreReadProgress bool `json:"permissionBulkResetBookloreReadProgress"`
	PermissionBulkResetKoReaderReadProgress bool `json:"permissionBulkResetKoReaderReadProgress"`
	PermissionBulkResetBookReadStatus       bool `json:"permissionBulkResetBookReadStatus"`
}

type Permissions struct {
	Admin                            bool `json:"admin"`
	CanUpload                        bool `json:"canUpload"`
	CanDownload                      bool `json:"canDownload"`
	CanEmailBook                     bool `json:"canEmailBook"`
	CanDeleteBook                    bool `json:"canDeleteBook"`
	CanEditMetadata                  bool `json:"canEditMetadata"`
	CanManageLibrary                 bool `json:"canManageLibrary"`
	CanManageMetadataConfig          bool `json:"canManageMetadataConfig"`
	CanSyncKoReader                  bool `json:"canSyncKoReader"`
	CanSyncKobo                      bool `json:"canSyncKobo"`
	CanAccessOpds                    bool `json:"canAccessOpds"`
	CanAccessBookdrop                bool `json:"canAccessBookdrop"`
	CanAccessLibraryStats            bool `json:"canAccessLibraryStats"`
	CanAccessUserStats               bool `json:"canAccessUserStats"`
	CanAccessTaskManager             bool `json:"canAccessTaskManager"`
	CanManageGlobalPreferences       bool `json:"canManageGlobalPreferences"`
	CanManageIcons                   bool `json:"canManageIcons"`
	CanManageFonts                   bool `json:"canManageFonts"`
	DemoUser                         bool `json:"demoUser"`
	CanBulkAutoFetchMetadata         bool `json:"canBulkAutoFetchMetadata"`
	CanBulkCustomFetchMetadata       bool `json:"canBulkCustomFetchMetadata"`
	CanBulkEditMetadata              bool `json:"canBulkEditMetadata"`
	CanBulkRegenerateCover           bool `json:"canBulkRegenerateCover"`
	CanMoveOrganizeFiles             bool `json:"canMoveOrganizeFiles"`
	CanBulkLockUnlockMetadata        bool `json:"canBulkLockUnlockMetadata"`
	CanBulkResetGrimmoryReadProgress bool `json:"canBulkResetGrimmoryReadProgress"`
	CanBulkResetBookloreReadProgress bool `json:"canBulkResetBookloreReadProgress"`
	CanBulkResetKoReaderReadProgress bool `json:"canBulkResetKoReaderReadProgress"`
	CanBulkResetBookReadStatus       bool `json:"canBulkResetBookReadStatus"`
}

func AdminPermissions() Permissions {
	p := Permissions{
		Admin: true, CanUpload: true, CanDownload: true, CanEmailBook: true,
		CanDeleteBook: true, CanEditMetadata: true, CanManageLibrary: true,
		CanManageMetadataConfig: true, CanSyncKoReader: true, CanSyncKobo: true,
		CanAccessOpds: true, CanAccessBookdrop: true, CanAccessLibraryStats: true,
		CanAccessUserStats: true, CanAccessTaskManager: true,
		CanManageGlobalPreferences: true, CanManageIcons: true, CanManageFonts: true,
		CanBulkAutoFetchMetadata: true, CanBulkCustomFetchMetadata: true,
		CanBulkEditMetadata: true, CanBulkRegenerateCover: true,
		CanMoveOrganizeFiles: true, CanBulkLockUnlockMetadata: true,
		CanBulkResetGrimmoryReadProgress: true, CanBulkResetBookloreReadProgress: true,
		CanBulkResetKoReaderReadProgress: true, CanBulkResetBookReadStatus: true,
	}
	return p
}

type User struct {
	ID                 int64          `json:"id"`
	Username           string         `json:"username"`
	IsDefaultPassword  bool           `json:"isDefaultPassword"`
	Name               string         `json:"name"`
	Email              string         `json:"email"`
	Locale             string         `json:"locale"`
	Theme              string         `json:"theme"`
	ThemeAccent        *string        `json:"themeAccent"`
	ThemeSyncEnabled   bool           `json:"themeSyncEnabled"`
	UIFont             string         `json:"uiFont"`
	ProvisioningMethod string         `json:"provisioningMethod"`
	AssignedLibraries  []Library      `json:"assignedLibraries"`
	Permissions        Permissions    `json:"permissions"`
	UserSettings       map[string]any `json:"userSettings"`
}

type LibraryPath struct {
	ID        int64  `json:"id"`
	LibraryID int64  `json:"libraryId"`
	Path      string `json:"path"`
}

type Library struct {
	ID                int64         `json:"id"`
	Name              string        `json:"name"`
	Sort              any           `json:"sort,omitempty"`
	Icon              string        `json:"icon,omitempty"`
	IconType          string        `json:"iconType,omitempty"`
	FileNamingPattern string        `json:"fileNamingPattern,omitempty"`
	Watch             bool          `json:"watch"`
	Paths             []LibraryPath `json:"paths"`
	FormatPriority    []string      `json:"formatPriority,omitempty"`
	AllowedFormats    []string      `json:"allowedFormats,omitempty"`
	OrganizationMode  string        `json:"organizationMode,omitempty"`
	MetadataSource    string        `json:"metadataSource,omitempty"`
}

type CreateLibraryRequest struct {
	Name             string        `json:"name"`
	Icon             string        `json:"icon"`
	IconType         string        `json:"iconType"`
	Paths            []LibraryPath `json:"paths"`
	Watch            bool          `json:"watch"`
	FormatPriority   []string      `json:"formatPriority"`
	AllowedFormats   []string      `json:"allowedFormats"`
	MetadataSource   string        `json:"metadataSource"`
	OrganizationMode string        `json:"organizationMode"`
}

type BookFile struct {
	ID          int64   `json:"id"`
	BookID      int64   `json:"bookId"`
	FileName    string  `json:"fileName"`
	FilePath    string  `json:"filePath,omitempty"`
	FileSubPath string  `json:"fileSubPath,omitempty"`
	IsBook      bool    `json:"book"`
	FolderBased bool    `json:"folderBased"`
	BookType    string  `json:"bookType,omitempty"`
	ArchiveType string  `json:"archiveType,omitempty"`
	FileSizeKb  *int64  `json:"fileSizeKb,omitempty"`
	Extension   string  `json:"extension,omitempty"`
	Description string  `json:"description,omitempty"`
	AddedOn     *string `json:"addedOn,omitempty"`
}

// Book is the list/detail payload expected by the Angular client.
type Book struct {
	ID                 int64         `json:"id"`
	LibraryID          int64         `json:"libraryId"`
	LibraryName        string        `json:"libraryName,omitempty"`
	PrimaryFile        *BookFile     `json:"primaryFile,omitempty"`
	Title              string        `json:"title"`
	LastReadTime       *string       `json:"lastReadTime,omitempty"`
	AddedOn            *string       `json:"addedOn,omitempty"`
	ScannedOn          *string       `json:"scannedOn,omitempty"`
	Metadata           *BookMetadata `json:"metadata,omitempty"`
	MetadataMatchScore *float64      `json:"metadataMatchScore,omitempty"`
	PdfProgress        any           `json:"pdfProgress,omitempty"`
	EpubProgress       any           `json:"epubProgress,omitempty"`
	CbxProgress        any           `json:"cbxProgress,omitempty"`
	AudiobookProgress  any           `json:"audiobookProgress,omitempty"`
	KoreaderProgress   any           `json:"koreaderProgress,omitempty"`
	KoboProgress       any           `json:"koboProgress,omitempty"`
	PersonalRating     *int          `json:"personalRating,omitempty"`
	Shelves            []Shelf       `json:"shelves,omitempty"`
	ReadStatus         *string       `json:"readStatus,omitempty"`
	DateFinished       *string       `json:"dateFinished,omitempty"`
	LibraryPath        *LibraryPath  `json:"libraryPath,omitempty"`
	AlternativeFormats []BookFile    `json:"alternativeFormats,omitempty"`
	SupplementaryFiles []BookFile    `json:"supplementaryFiles,omitempty"`
	IsPhysical         *bool         `json:"isPhysical,omitempty"`
	SeriesBookIds      []int64       `json:"seriesBookIds,omitempty"`
}

type BookMetadata struct {
	BookID           int64    `json:"bookId"`
	Title            string   `json:"title,omitempty"`
	Subtitle         string   `json:"subtitle,omitempty"`
	Publisher        string   `json:"publisher,omitempty"`
	PublishedDate    *string  `json:"publishedDate,omitempty"`
	Description      string   `json:"description,omitempty"`
	SeriesName       string   `json:"seriesName,omitempty"`
	SeriesNumber     *float64 `json:"seriesNumber,omitempty"`
	SeriesTotal      *int     `json:"seriesTotal,omitempty"`
	Isbn13           string   `json:"isbn13,omitempty"`
	Isbn10           string   `json:"isbn10,omitempty"`
	PageCount        *int     `json:"pageCount,omitempty"`
	Language         string   `json:"language,omitempty"`
	Narrator         string   `json:"narrator,omitempty"`
	Abridged         *bool    `json:"abridged,omitempty"`
	OpenlibraryID    string   `json:"openlibraryId,omitempty"`
	Asin             string   `json:"asin,omitempty"`
	AmazonRating     *float64 `json:"amazonRating,omitempty"`
	AmazonReviews    *int     `json:"amazonReviewCount,omitempty"`
	GoodreadsID      string   `json:"goodreadsId,omitempty"`
	ComicvineID      string   `json:"comicvineId,omitempty"`
	GoodreadsRating  *float64 `json:"goodreadsRating,omitempty"`
	GoodreadsReviews *int     `json:"goodreadsReviewCount,omitempty"`
	GoogleID         string   `json:"googleId,omitempty"`
	HardcoverID      string   `json:"hardcoverId,omitempty"`
	HardcoverBookID  string   `json:"hardcoverBookId,omitempty"`
	HardcoverRating  *float64 `json:"hardcoverRating,omitempty"`
	HardcoverReviews *int     `json:"hardcoverReviewCount,omitempty"`
	DoubanID         string   `json:"doubanId,omitempty"`
	DoubanRating     *float64 `json:"doubanRating,omitempty"`
	DoubanReviews    *int     `json:"doubanReviewCount,omitempty"`
	LubimyczytacID   string   `json:"lubimyczytacId,omitempty"`
	LubimyczytacRate *float64 `json:"lubimyczytacRating,omitempty"`
	RanobedbID       string   `json:"ranobedbId,omitempty"`
	RanobedbRating   *float64 `json:"ranobedbRating,omitempty"`
	AudibleID        string   `json:"audibleId,omitempty"`
	AudibleRating    *float64 `json:"audibleRating,omitempty"`
	AudibleReviews   *int     `json:"audibleReviewCount,omitempty"`
	ApplebooksID     string   `json:"applebooksId,omitempty"`
	ApplebooksRating *float64 `json:"applebooksRating,omitempty"`
	ApplebooksRvw    *int     `json:"applebooksReviewCount,omitempty"`
	ExternalURL      string   `json:"externalUrl,omitempty"`
	CoverUpdatedOn   *string  `json:"coverUpdatedOn,omitempty"`
	AudioCoverUpdOn  *string  `json:"audiobookCoverUpdatedOn,omitempty"`
	Authors          []string `json:"authors,omitempty"`
	Categories       []string `json:"categories,omitempty"`
	Moods            []string `json:"moods,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	AgeRating        *int     `json:"ageRating,omitempty"`
	ContentRating    string   `json:"contentRating,omitempty"`
	Provider         string   `json:"provider,omitempty"`
	ThumbnailURL     string   `json:"thumbnailUrl,omitempty"`
	BookReviews      []any    `json:"bookReviews,omitempty"`
	Rating           *float64 `json:"rating,omitempty"`
	IsFixedLayout    *bool    `json:"isFixedLayout,omitempty"`
	AudiobookMeta    any      `json:"audiobookMetadata,omitempty"`
	ComicMeta        any      `json:"comicMetadata,omitempty"`

	AllMetadataLocked        *bool `json:"allMetadataLocked,omitempty"`
	TitleLocked              *bool `json:"titleLocked,omitempty"`
	SubtitleLocked           *bool `json:"subtitleLocked,omitempty"`
	PublisherLocked          *bool `json:"publisherLocked,omitempty"`
	PublishedDateLocked      *bool `json:"publishedDateLocked,omitempty"`
	DescriptionLocked        *bool `json:"descriptionLocked,omitempty"`
	SeriesNameLocked         *bool `json:"seriesNameLocked,omitempty"`
	SeriesNumberLocked       *bool `json:"seriesNumberLocked,omitempty"`
	SeriesTotalLocked        *bool `json:"seriesTotalLocked,omitempty"`
	Isbn13Locked             *bool `json:"isbn13Locked,omitempty"`
	Isbn10Locked             *bool `json:"isbn10Locked,omitempty"`
	OpenlibraryIDLocked      *bool `json:"openlibraryIdLocked,omitempty"`
	AsinLocked               *bool `json:"asinLocked,omitempty"`
	GoodreadsIDLocked        *bool `json:"goodreadsIdLocked,omitempty"`
	ComicvineIDLocked        *bool `json:"comicvineIdLocked,omitempty"`
	HardcoverIDLocked        *bool `json:"hardcoverIdLocked,omitempty"`
	HardcoverBookIDLocked    *bool `json:"hardcoverBookIdLocked,omitempty"`
	DoubanIDLocked           *bool `json:"doubanIdLocked,omitempty"`
	GoogleIDLocked           *bool `json:"googleIdLocked,omitempty"`
	PageCountLocked          *bool `json:"pageCountLocked,omitempty"`
	LanguageLocked           *bool `json:"languageLocked,omitempty"`
	AmazonRatingLocked       *bool `json:"amazonRatingLocked,omitempty"`
	AmazonReviewsLocked      *bool `json:"amazonReviewCountLocked,omitempty"`
	GoodreadsRatingLocked    *bool `json:"goodreadsRatingLocked,omitempty"`
	GoodreadsReviewsLocked   *bool `json:"goodreadsReviewCountLocked,omitempty"`
	HardcoverRatingLocked    *bool `json:"hardcoverRatingLocked,omitempty"`
	HardcoverReviewsLocked   *bool `json:"hardcoverReviewCountLocked,omitempty"`
	DoubanRatingLocked       *bool `json:"doubanRatingLocked,omitempty"`
	DoubanReviewsLocked      *bool `json:"doubanReviewCountLocked,omitempty"`
	LubimyczytacIDLocked     *bool `json:"lubimyczytacIdLocked,omitempty"`
	LubimyczytacRateLocked   *bool `json:"lubimyczytacRatingLocked,omitempty"`
	RanobedbIDLocked         *bool `json:"ranobedbIdLocked,omitempty"`
	RanobedbRatingLocked     *bool `json:"ranobedbRatingLocked,omitempty"`
	AudibleIDLocked          *bool `json:"audibleIdLocked,omitempty"`
	AudibleRatingLocked      *bool `json:"audibleRatingLocked,omitempty"`
	AudibleReviewsLocked     *bool `json:"audibleReviewCountLocked,omitempty"`
	ApplebooksIDLocked       *bool `json:"applebooksIdLocked,omitempty"`
	ApplebooksRatingLocked   *bool `json:"applebooksRatingLocked,omitempty"`
	ApplebooksRvwLocked      *bool `json:"applebooksReviewCountLocked,omitempty"`
	ExternalURLLocked        *bool `json:"externalUrlLocked,omitempty"`
	CoverLocked              *bool `json:"coverLocked,omitempty"`
	AudiobookCoverLocked     *bool `json:"audiobookCoverLocked,omitempty"`
	AuthorsLocked            *bool `json:"authorsLocked,omitempty"`
	CategoriesLocked         *bool `json:"categoriesLocked,omitempty"`
	MoodsLocked              *bool `json:"moodsLocked,omitempty"`
	TagsLocked               *bool `json:"tagsLocked,omitempty"`
	ReviewsLocked            *bool `json:"reviewsLocked,omitempty"`
	NarratorLocked           *bool `json:"narratorLocked,omitempty"`
	AbridgedLocked           *bool `json:"abridgedLocked,omitempty"`
	AgeRatingLocked          *bool `json:"ageRatingLocked,omitempty"`
	ContentRatingLocked      *bool `json:"contentRatingLocked,omitempty"`
}

type Shelf struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Icon        string `json:"icon,omitempty"`
	IconType    string `json:"iconType,omitempty"`
	UserID      int64  `json:"userId,omitempty"`
	Sort        any    `json:"sort,omitempty"`
	PublicShelf bool   `json:"publicShelf"`
	BookCount   *int   `json:"bookCount,omitempty"`
}

// FilterJSON stores a magic-shelf GroupRule tree. The Angular client sends and
// expects a JSON string (not a nested object).
type FilterJSON string

func (f *FilterJSON) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || string(b) == "null" {
		*f = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = FilterJSON(s)
		return nil
	}
	*f = FilterJSON(b)
	return nil
}

func (f FilterJSON) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(f))
}

type MagicShelf struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Icon       string     `json:"icon,omitempty"`
	IconType   string     `json:"iconType,omitempty"`
	FilterJson FilterJSON `json:"filterJson"`
	Public     bool       `json:"isPublic"`
}

type ReadProgressRequest struct {
	BookID            int64          `json:"bookId"`
	FileProgress      map[string]any `json:"fileProgress"`
	EpubProgress      map[string]any `json:"epubProgress"`
	PdfProgress       map[string]any `json:"pdfProgress"`
	CbxProgress       map[string]any `json:"cbxProgress"`
	AudiobookProgress map[string]any `json:"audiobookProgress"`
	DateFinished      *string        `json:"dateFinished"`
}

type Author struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	SortName          string `json:"sortName,omitempty"`
	Description       string `json:"description,omitempty"`
	Asin              string `json:"asin,omitempty"`
	BookCount         int    `json:"bookCount,omitempty"`
	NameLocked        bool   `json:"nameLocked,omitempty"`
	DescriptionLocked bool   `json:"descriptionLocked,omitempty"`
	AsinLocked        bool   `json:"asinLocked,omitempty"`
	PhotoLocked       bool   `json:"photoLocked,omitempty"`
}

type BookdropFile struct {
	ID               int64  `json:"id"`
	FileName         string `json:"fileName"`
	FilePath         string `json:"filePath"`
	FileSize         *int64 `json:"fileSize,omitempty"`
	Extension        string `json:"extension,omitempty"`
	Status           string `json:"status"`
	OriginalMetadata any    `json:"originalMetadata,omitempty"`
	FetchedMetadata  any    `json:"fetchedMetadata,omitempty"`
	CreatedAt        string `json:"createdAt,omitempty"`
	UpdatedAt        string `json:"updatedAt,omitempty"`
}

// NestedPage is Spring Data VIA_DTO page JSON used by BookDrop and similar UIs.
type NestedPage[T any] struct {
	Content []T            `json:"content"`
	Page    NestedPageMeta `json:"page"`
}

type NestedPageMeta struct {
	Number        int `json:"number"`
	Size          int `json:"size"`
	TotalElements int `json:"totalElements"`
	TotalPages    int `json:"totalPages"`
}

func NewNestedPage[T any](items []T, total, page, size int) NestedPage[T] {
	if size <= 0 {
		size = 50
	}
	if page < 0 {
		page = 0
	}
	pages := 0
	if size > 0 {
		pages = (total + size - 1) / size
	}
	if items == nil {
		items = []T{}
	}
	return NestedPage[T]{
		Content: items,
		Page: NestedPageMeta{
			Number: page, Size: size, TotalElements: total, TotalPages: pages,
		},
	}
}

type Annotation struct {
	ID           int64  `json:"id"`
	UserID       int64  `json:"userId,omitempty"`
	BookID       int64  `json:"bookId"`
	CFI          string `json:"cfi"`
	Text         string `json:"text"`
	Color        string `json:"color,omitempty"`
	Style        string `json:"style,omitempty"`
	Note         string `json:"note,omitempty"`
	ChapterTitle string `json:"chapterTitle,omitempty"`
	Version      int64  `json:"version"`
	CreatedAt    string `json:"createdAt,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

type BookMark struct {
	ID        int64  `json:"id"`
	BookID    int64  `json:"bookId"`
	Title     string `json:"title,omitempty"`
	CFI       string `json:"cfi,omitempty"`
	Page      *int   `json:"page,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

type BookNote struct {
	ID        int64  `json:"id"`
	BookID    int64  `json:"bookId"`
	Title     string `json:"title,omitempty"`
	Body      string `json:"body,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type TaskInfo struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Status    string `json:"status"`
	Message   string `json:"message,omitempty"`
	Progress  *int   `json:"progress,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type OpdsUser struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	SortOrder string `json:"sortOrder,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

type EmailProvider struct {
	ID              int64  `json:"id"`
	UserID          int64  `json:"userId"`
	Name            string `json:"name"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username,omitempty"`
	FromAddress     string `json:"fromAddress,omitempty"`
	Auth            bool   `json:"auth"`
	StartTLS        bool   `json:"startTls"`
	Shared          bool   `json:"shared"`
	DefaultProvider bool   `json:"defaultProvider"`
}

type EmailRecipient struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	Email            string `json:"email"`
	DefaultRecipient bool   `json:"defaultRecipient"`
}

type KoreaderUserDTO struct {
	ID                       int64  `json:"id"`
	Username                 string `json:"username"`
	SyncEnabled              bool   `json:"syncEnabled"`
	SyncProgressWithGrimmory bool   `json:"syncProgressWithGrimmory"`
}

type KoboSyncSettings struct {
	Token                            string   `json:"token,omitempty"`
	SyncEnabled                      bool     `json:"syncEnabled"`
	ShelfID                          *int64   `json:"shelfId,omitempty"`
	ProgressMarkAsReadingThreshold   *float64 `json:"progressMarkAsReadingThreshold,omitempty"`
	ProgressMarkAsFinishedThreshold  *float64 `json:"progressMarkAsFinishedThreshold,omitempty"`
	AutoAddToShelf                   bool     `json:"autoAddToShelf"`
	HardcoverApiKey                  string   `json:"hardcoverApiKey,omitempty"`
	HardcoverSyncEnabled             bool     `json:"hardcoverSyncEnabled,omitempty"`
}

// Page is a Spring Data compatible page wrapper used by /api/v1/books/page.
type Page[T any] struct {
	Content          []T  `json:"content"`
	TotalElements    int  `json:"totalElements"`
	TotalPages       int  `json:"totalPages"`
	Size             int  `json:"size"`
	Number           int  `json:"number"`
	NumberOfElements int  `json:"numberOfElements"`
	First            bool `json:"first"`
	Last             bool `json:"last"`
	Empty            bool `json:"empty"`
}

func NewPage[T any](items []T, total, page, size int) Page[T] {
	if size <= 0 {
		size = 50
	}
	if page < 0 {
		page = 0
	}
	pages := 0
	if size > 0 {
		pages = (total + size - 1) / size
	}
	return Page[T]{
		Content:          items,
		TotalElements:    total,
		TotalPages:       pages,
		Size:             size,
		Number:           page,
		NumberOfElements: len(items),
		First:            page == 0,
		Last:             page+1 >= pages || pages == 0,
		Empty:            len(items) == 0,
	}
}

// BrowsePage is the Angular browse-page payload used by GET /api/v1/books/page.
// This is not a Spring Data Page: the frontend maps response.links and response.page.
type BrowsePage[T any] struct {
	Content []T            `json:"content"`
	Page    BrowsePageMeta `json:"page"`
	Links   []BrowseLink   `json:"links"`
}

// BrowsePageMeta is the page window the Angular client reads from response.page.
type BrowsePageMeta struct {
	Number        int    `json:"number"`
	Size          int    `json:"size"`
	TotalElements int    `json:"totalElements"`
	TotalPages    int    `json:"totalPages"`
	Cursor        string `json:"cursor"`
	TotalMembers  *int   `json:"totalMembers,omitempty"`
}

// BrowseLink is a HAL-style link. Rel may be a string or an array of strings.
type BrowseLink struct {
	Rel  any    `json:"rel"`
	Href string `json:"href"`
	Type string `json:"type,omitempty"`
}

// BrowseFacetResponse is the payload for /api/v1/books/facets and /facets/{key}.
type BrowseFacetResponse struct {
	Links  []BrowseLink       `json:"links"`
	Facets []BrowseFacetGroup `json:"facets"`
}

// BrowseFacetGroup is one facet or sort group in a facet index/page response.
type BrowseFacetGroup struct {
	Metadata BrowseFacetMetadata `json:"metadata"`
	Links    []BrowseFacetLink   `json:"links"`
}

// BrowseFacetMetadata describes a facet or sort group.
type BrowseFacetMetadata struct {
	Rel      string `json:"rel"`
	Key      string `json:"key"`
	HasItems *bool  `json:"hasItems,omitempty"`
	Title    string `json:"title,omitempty"`
}

// BrowseFacetLink is a facet value or a templated range link.
type BrowseFacetLink struct {
	Rel        any               `json:"rel"`
	Href       string            `json:"href"`
	Type       string            `json:"type,omitempty"`
	Templated  bool              `json:"templated,omitempty"`
	Title      string            `json:"title,omitempty"`
	Value      string            `json:"value,omitempty"`
	Properties *BrowseFacetProps `json:"properties,omitempty"`
}

// BrowseFacetProps carries value counts or a numeric range.
type BrowseFacetProps struct {
	NumberOfItems int      `json:"numberOfItems,omitempty"`
	Min           *float64 `json:"min,omitempty"`
	Max           *float64 `json:"max,omitempty"`
}

// NewBrowsePage builds a browse-page payload the Angular mapper can parse.
func NewBrowsePage[T any](items []T, total, offset, size int, cursor string, links []BrowseLink, totalMembers *int) BrowsePage[T] {
	if items == nil {
		items = []T{}
	}
	if links == nil {
		links = []BrowseLink{}
	}
	if size <= 0 {
		size = 60
	}
	if offset < 0 {
		offset = 0
	}
	number := 0
	if size > 0 {
		number = offset / size
	}
	pages := 0
	if size > 0 && total > 0 {
		pages = (total + size - 1) / size
	}
	return BrowsePage[T]{
		Content: items,
		Page: BrowsePageMeta{
			Number:        number,
			Size:          size,
			TotalElements: total,
			TotalPages:    pages,
			Cursor:        cursor,
			TotalMembers:  totalMembers,
		},
		Links: links,
	}
}

// CustomFont is the Angular CustomFont payload for /api/v1/custom-fonts.
type CustomFont struct {
	ID               int64  `json:"id"`
	FontName         string `json:"fontName"`
	OriginalFileName string `json:"originalFileName"`
	Format           string `json:"format"`
	FileSize         int64  `json:"fileSize"`
	UploadedAt       string `json:"uploadedAt"`
}
