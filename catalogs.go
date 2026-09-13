package tjekapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

// ErrPDFNotAvailable is returned when a catalog exists but has no downloadable
// PDF. This happens for paged-only publications such as the current føtex
// catalog (kac7DDUo): the /download endpoint answers 404
// {"message":"PDF not found"} and the catalog metadata carries "pdf_url":null
// while /pages still serves per-page images.
var ErrPDFNotAvailable = errors.New("catalog has no downloadable PDF")

// IsPDFNotAvailable reports whether err means "no PDF for this catalog".
func IsPDFNotAvailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrPDFNotAvailable) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "pdf not found") ||
		strings.Contains(message, "no pdf url")
}

// Catalog is the subset of v2/catalogs metadata the collector needs.
type Catalog struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	PageCount  int      `json:"page_count"`
	OfferCount int      `json:"offer_count"`
	Types      []string `json:"types"`
	PDFURL     *string  `json:"pdf_url"`
}

// HasPDF reports whether the catalog advertises a downloadable PDF.
func (c *Catalog) HasPDF() bool {
	return c != nil && c.PDFURL != nil && strings.TrimSpace(*c.PDFURL) != ""
}

// CatalogPage holds the rendition URLs for one catalog page.
type CatalogPage struct {
	Thumb string `json:"thumb"`
	View  string `json:"view"`
	Zoom  string `json:"zoom"`
}

// BestURL prefers the highest-resolution rendition available.
func (p CatalogPage) BestURL() string {
	if p.Zoom != "" {
		return p.Zoom
	}
	if p.View != "" {
		return p.View
	}
	return p.Thumb
}

// FetchCatalog returns v2/catalogs metadata for a publication ID.
func (c *Client) FetchCatalog(ctx context.Context, publicationID string) (*Catalog, error) {
	if strings.TrimSpace(publicationID) == "" {
		return nil, fmt.Errorf("publication ID is required")
	}
	endpoint := fmt.Sprintf("https://squid-api.tjek.com/v2/catalogs/%s", publicationID)
	var catalog Catalog
	if err := c.executeJSON(ctx, endpoint, &catalog); err != nil {
		return nil, err
	}
	if catalog.ID == "" {
		return nil, fmt.Errorf("no catalog found for publication %s", publicationID)
	}
	return &catalog, nil
}

// FetchCatalogPages returns the per-page image URLs for a catalog.
func (c *Client) FetchCatalogPages(ctx context.Context, publicationID string) ([]CatalogPage, error) {
	if strings.TrimSpace(publicationID) == "" {
		return nil, fmt.Errorf("publication ID is required")
	}
	endpoint := fmt.Sprintf("https://squid-api.tjek.com/v2/catalogs/%s/pages", publicationID)
	var pages []CatalogPage
	if err := c.executeJSON(ctx, endpoint, &pages); err != nil {
		return nil, err
	}
	return pages, nil
}

// CatalogPageImageURLs maps FetchCatalogPages to best-rendition URLs,
// skipping pages without any rendition.
func (c *Client) CatalogPageImageURLs(ctx context.Context, publicationID string) ([]string, error) {
	pages, err := c.FetchCatalogPages(ctx, publicationID)
	if err != nil {
		return nil, err
	}
	urls := make([]string, 0, len(pages))
	for _, page := range pages {
		if url := page.BestURL(); url != "" {
			urls = append(urls, url)
		}
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("no page images found for publication %s", publicationID)
	}
	return urls, nil
}

// PDFURLFromPublication returns the direct PDF URL for a publication ID.
//
// Paged-only catalogs (e.g. føtex kac7DDUo) have no PDF: the download
// endpoint answers HTTP 404 "PDF not found" and the catalog metadata has
// pdf_url null. Those cases return ErrPDFNotAvailable (wrapping the
// underlying HTTP error) so callers can fall back to
// CatalogPageImageURLs instead of treating it as a transient failure.
func (c *Client) PDFURLFromPublication(ctx context.Context, publicationID string) (string, error) {
	endpoint := fmt.Sprintf("https://squid-api.tjek.com/v2/catalogs/%s/download", publicationID)

	var response struct {
		PDFURL *string `json:"pdf_url"`
	}
	if err := c.executeJSON(ctx, endpoint, &response); err != nil {
		if isNotFoundError(err) {
			return "", fmt.Errorf("%w for publication %s: %v", ErrPDFNotAvailable, publicationID, err)
		}
		return "", err
	}
	if response.PDFURL == nil || strings.TrimSpace(*response.PDFURL) == "" {
		return "", fmt.Errorf("%w for publication %s", ErrPDFNotAvailable, publicationID)
	}

	url := strings.TrimSpace(*response.PDFURL)
	c.logger.Info("found PDF URL", slog.String("url", url))
	return url, nil
}

func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "http 404") ||
		strings.Contains(message, "not found") ||
		strings.Contains(message, "pdf not found")
}
