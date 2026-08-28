package tjekapi

import "encoding/json"

// Hotspot is one clickable offer region from the paged publication viewer.
type Hotspot struct {
	OfferName  string
	OfferID    string
	X1         *float64
	Y1         *float64
	X2         *float64
	Y2         *float64
	PageNumber int
}

// ParsedOfferName contains the normalized parts of a Tjek hotspot offer name.
type ParsedOfferName struct {
	CleanName  string
	Price      *float64
	IsAppPrice bool
}

// Deal is a filtered offer with optional image and OCR enrichment.
type Deal struct {
	OfferName        string
	CleanName        string
	Price            *float64
	UnitPrice        *float64
	PackQuantity     int
	PackVolumeCL     int
	IsAppPrice       bool
	MatchingKeywords []string
	OfferID          string
	X1               *float64
	Y1               *float64
	X2               *float64
	Y2               *float64
	PageNumber       int
	ImagePath        string
}

// Business describes a company found in Tjek SSR data.
type Business struct {
	PublicID          string   `json:"publicId"`
	Name              string   `json:"name"`
	Slugs             []string `json:"slugs"`
	CountryCode       string   `json:"countryCode"`
	PrimaryCategoryID string   `json:"primaryCategoryId"`
	PrimaryColor      string   `json:"primaryColor"`
	Website           string   `json:"website"`
	IsEnabled         bool     `json:"isEnabled"`
	IsStatic          bool     `json:"isStatic"`
	IsWebstore        bool     `json:"isWebstore"`
}

// Publication describes an etilbudsavis/Tjek publication owned by a business.
type Publication struct {
	ID                string `json:"id"`
	Label             string `json:"label"`
	Thumb             string `json:"thumb"`
	ValidFrom         string `json:"validFrom"`
	ValidUntil        string `json:"validUntil"`
	DisplayValidUntil bool   `json:"displayValidUntil"`
	Publish           string `json:"publish"`
}

// BusinessPublications is the publication set for a single business.
type BusinessPublications struct {
	Category     string        `json:"category"`
	Business     Business      `json:"business"`
	Publications []Publication `json:"publications"`
}

// BusinessPublicationIDs is a compact index of publication IDs by business.
type BusinessPublicationIDs struct {
	Business       Business
	Category       string
	PublicationIDs []string
}

// AppDataKey is the decoded data-key from an <app-data> SSR cache entry.
type AppDataKey struct {
	Name   string
	Params json.RawMessage
	Raw    json.RawMessage
}

// AppDataChunk is one decoded <app-data> SSR cache entry.
type AppDataChunk struct {
	Key        AppDataKey
	EncodedKey string
	Status     string
	Size       int
	Data       json.RawMessage
}

// SSRData is the parsed data fetched from the etilbudsavis.dk SSR app cache.
type SSRData struct {
	Chunks          []AppDataChunk
	Publications    []BusinessPublications
	PublicationIDs  []BusinessPublicationIDs
	OfferReferences []OfferReference
}

// OfferReference is a compact offer item from SSR offer data.
type OfferReference struct {
	PublicID            string   `json:"publicId"`
	Name                string   `json:"name"`
	Business            Business `json:"business"`
	BusinessPublicID    string   `json:"businessPublicId"`
	PublicationPublicID string   `json:"publicationPublicId"`
}

// OfferDetails is the full offer payload returned by the etilbudsavis app cache.
type OfferDetails struct {
	PublicID                  string            `json:"publicId"`
	Name                      string            `json:"name"`
	Description               string            `json:"description"`
	CurrencyCode              string            `json:"currencyCode"`
	UnitPrice                 *float64          `json:"unitPrice"`
	BaseUnit                  string            `json:"baseUnit"`
	Price                     *float64          `json:"price"`
	Savings                   *float64          `json:"savings"`
	FromPrice                 *float64          `json:"fromPrice"`
	MembershipPrice           *float64          `json:"membershipPrice"`
	AppPrice                  *float64          `json:"appPrice"`
	RelativeSavings           *float64          `json:"relativeSavings"`
	MembershipRelativeSavings *float64          `json:"membershipRelativeSavings"`
	PieceCountGet             *int              `json:"pieceCountGet"`
	PieceCountGetFor          *int              `json:"pieceCountGetFor"`
	WebshopLink               *string           `json:"webshopLink"`
	Image                     string            `json:"image"`
	ImageLarge                string            `json:"imageLarge"`
	ValidFrom                 string            `json:"validFrom"`
	ValidUntil                string            `json:"validUntil"`
	VisibleFrom               string            `json:"visibleFrom"`
	DisplayValidUntil         bool              `json:"displayValidUntil"`
	Business                  Business          `json:"business"`
	BusinessPublicID          string            `json:"businessPublicId"`
	PublicationPublicID       string            `json:"publicationPublicId"`
	PublicationCoverImage     string            `json:"publicationCoverImage"`
	UnitSymbol                string            `json:"unitSymbol"`
	PieceCountFrom            *int              `json:"pieceCountFrom"`
	PieceCountTo              *int              `json:"pieceCountTo"`
	PieceCountMin             *int              `json:"pieceCountMin"`
	PieceCountMax             *int              `json:"pieceCountMax"`
	UnitSizeFrom              *float64          `json:"unitSizeFrom"`
	UnitSizeTo                *float64          `json:"unitSizeTo"`
	DepartmentSlug            string            `json:"departmentSlug"`
	Products                  []json.RawMessage `json:"products,omitempty"`
}
