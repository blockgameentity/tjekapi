package tjekapi

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
)

const maxEmptyHotspotLookahead = 5

type hotspotPageResponse struct {
	Hotspots []hotspotItem `json:"hotspots"`
}

type hotspotItem struct {
	Offer struct {
		Name string `json:"name"`
		ID   string `json:"id"`
	} `json:"offer"`
	X1 *float64 `json:"x1"`
	Y1 *float64 `json:"y1"`
	X2 *float64 `json:"x2"`
	Y2 *float64 `json:"y2"`
}

type fetchedHotspotPage struct {
	Page     int
	Response hotspotPageResponse
	Err      error
}

// FetchAllHotspots fetches all hotspot pages for a publication.
func (c *Client) FetchAllHotspots(ctx context.Context, publicationID string) ([]Hotspot, error) {
	c.logger.Info("starting hotspot fetch", slog.String("publication_id", publicationID))

	hotspots := make([]Hotspot, 0)
	emptyPages := 0
	for page := 1; ; page++ {
		response, err := c.fetchHotspotPage(ctx, publicationID, page)
		if err != nil {
			return nil, err
		}

		if len(response.Hotspots) == 0 {
			emptyPages++
			if emptyPages > maxEmptyHotspotLookahead {
				c.logger.Info(
					"no more hotspots found",
					slog.Int("page", page),
					slog.Int("lookahead_pages", maxEmptyHotspotLookahead),
				)
				break
			}

			lookaheadCount := maxEmptyHotspotLookahead - emptyPages + 1
			c.logger.Info(
				"hotspot page empty, checking next pages concurrently",
				slog.Int("page", page),
				slog.Int("empty_pages", emptyPages),
				slog.Int("lookahead_count", lookaheadCount),
				slog.Int("lookahead_pages", maxEmptyHotspotLookahead),
			)

			for _, result := range c.fetchHotspotPagesConcurrently(ctx, publicationID, page+1, lookaheadCount) {
				if result.Err != nil {
					return nil, result.Err
				}
				page = result.Page
				if len(result.Response.Hotspots) == 0 {
					emptyPages++
					if emptyPages > maxEmptyHotspotLookahead {
						c.logger.Info(
							"no more hotspots found",
							slog.Int("page", page),
							slog.Int("lookahead_pages", maxEmptyHotspotLookahead),
						)
						break
					}
					continue
				}

				if emptyPages > 0 {
					c.logger.Info(
						"hotspots found after empty pages",
						slog.Int("page", page),
						slog.Int("empty_pages", emptyPages),
						slog.Int("page_hotspots", len(result.Response.Hotspots)),
					)
					emptyPages = 0
				}

				hotspots = appendHotspots(hotspots, result.Page, result.Response.Hotspots)
				c.logger.Info("hotspots collected", slog.Int("count", len(hotspots)))
			}
			if emptyPages > maxEmptyHotspotLookahead {
				break
			}
			continue
		}

		if emptyPages > 0 {
			c.logger.Info(
				"hotspots found after empty pages",
				slog.Int("page", page),
				slog.Int("empty_pages", emptyPages),
				slog.Int("page_hotspots", len(response.Hotspots)),
			)
			emptyPages = 0
		}

		hotspots = appendHotspots(hotspots, page, response.Hotspots)
		c.logger.Info("hotspots collected", slog.Int("count", len(hotspots)))
	}

	return hotspots, nil
}

// FetchAllHotspotsWithWorkers fetches hotspot pages in concurrent batches.
func (c *Client) FetchAllHotspotsWithWorkers(ctx context.Context, publicationID string, workers int) ([]Hotspot, error) {
	if workers <= 1 {
		return c.FetchAllHotspots(ctx, publicationID)
	}

	c.logger.Info(
		"starting concurrent hotspot fetch",
		slog.String("publication_id", publicationID),
		slog.Int("workers", workers),
	)

	hotspots := make([]Hotspot, 0)
	emptyPages := 0
	for page := 1; ; page += workers {
		results := c.fetchHotspotPagesConcurrently(ctx, publicationID, page, workers)
		stop := false

		for _, result := range results {
			if result.Err != nil {
				return nil, result.Err
			}
			if len(result.Response.Hotspots) == 0 {
				emptyPages++
				if emptyPages > maxEmptyHotspotLookahead {
					c.logger.Info(
						"no more hotspots found",
						slog.Int("page", result.Page),
						slog.Int("lookahead_pages", maxEmptyHotspotLookahead),
					)
					stop = true
					break
				}
				continue
			}

			if emptyPages > 0 {
				c.logger.Info(
					"hotspots found after empty pages",
					slog.Int("page", result.Page),
					slog.Int("empty_pages", emptyPages),
					slog.Int("page_hotspots", len(result.Response.Hotspots)),
				)
				emptyPages = 0
			}
			hotspots = appendHotspots(hotspots, result.Page, result.Response.Hotspots)
		}

		c.logger.Info("hotspots collected", slog.Int("count", len(hotspots)))
		if stop {
			break
		}
	}

	return hotspots, nil
}

func appendHotspots(hotspots []Hotspot, page int, items []hotspotItem) []Hotspot {
	for _, item := range items {
		hotspots = append(hotspots, Hotspot{
			OfferName:  item.Offer.Name,
			OfferID:    item.Offer.ID,
			X1:         item.X1,
			Y1:         item.Y1,
			X2:         item.X2,
			Y2:         item.Y2,
			PageNumber: page - 1,
		})
	}
	return hotspots
}

func (c *Client) fetchHotspotPage(ctx context.Context, publicationID string, page int) (hotspotPageResponse, error) {
	endpoint := fmt.Sprintf("https://publication-viewer.tjek.com/api/paged-publications/%s/%d", publicationID, page)
	c.logger.Info("fetching hotspot page", slog.Int("page", page), slog.String("url", endpoint))

	var response hotspotPageResponse
	if err := c.executeJSON(ctx, endpoint, &response); err != nil {
		return hotspotPageResponse{}, err
	}
	return response, nil
}

func (c *Client) fetchHotspotPagesConcurrently(ctx context.Context, publicationID string, startPage, count int) []fetchedHotspotPage {
	results := make([]fetchedHotspotPage, count)
	var wg sync.WaitGroup

	for index := range results {
		page := startPage + index
		results[index].Page = page
		wg.Add(1)
		go func(index, page int) {
			defer wg.Done()
			response, err := c.fetchHotspotPage(ctx, publicationID, page)
			results[index] = fetchedHotspotPage{
				Page:     page,
				Response: response,
				Err:      err,
			}
		}(index, page)
	}

	wg.Wait()
	return results
}

// PDFURLFromPublication returns the direct PDF URL for a publication ID.
func (c *Client) PDFURLFromPublication(ctx context.Context, publicationID string) (string, error) {
	endpoint := fmt.Sprintf("https://squid-api.tjek.com/v2/catalogs/%s/download", publicationID)

	var response struct {
		PDFURL string `json:"pdf_url"`
	}
	if err := c.executeJSON(ctx, endpoint, &response); err != nil {
		return "", err
	}
	if response.PDFURL == "" {
		return "", fmt.Errorf("no PDF URL found for publication %s", publicationID)
	}

	c.logger.Info("found PDF URL", slog.String("url", response.PDFURL))
	return response.PDFURL, nil
}

// GetPDFURLFromPublication preserves the old method name.
func (c *Client) GetPDFURLFromPublication(ctx context.Context, publicationID string) (string, error) {
	return c.PDFURLFromPublication(ctx, publicationID)
}
