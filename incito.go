package tjekapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

const incitoEndpoint = "https://squid-api.tjek.com/v4/rpc/generate_incito_from_publication"
const incitoSectionEndpoint = "https://squid-api.tjek.com/v4/rpc/generate_incito_from_publication_section"
const defaultIncitoSectionWorkers = 8

// FetchIncitoPublication generates and parses an Incito publication layout.
func (c *Client) FetchIncitoPublication(ctx context.Context, publicationID string) (*IncitoPublication, error) {
	if strings.TrimSpace(publicationID) == "" {
		return nil, fmt.Errorf("publication ID is required")
	}

	payload := incitoRequest{
		ID:                publicationID,
		DeviceCategory:    "desktop",
		Pointer:           "fine",
		Orientation:       "horizontal",
		PixelRatio:        1,
		MaxWidth:          1612,
		ViewportWidth:     1612,
		ViewportHeight:    140,
		VersionsSupported: []string{"1.0.0"},
		LocaleCode:        "en-US",
		Time:              time.Now().UTC().Format(time.RFC3339Nano),
		FeatureLabels:     []string{},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	response, err := c.executePostText(ctx, incitoEndpoint, "application/json", body, func(headers map[string]string) {
		headers["Accept"] = "*/*"
		headers["Origin"] = "https://etilbudsavis.dk"
		headers["Referer"] = "https://etilbudsavis.dk/"
		headers["x-api-key"] = appCacheAPIKey
	})
	if err != nil {
		return nil, err
	}
	publication, err := ParseIncitoPublication([]byte(response))
	if err != nil {
		return nil, err
	}
	if len(publication.SectionRequests) > 0 {
		sections, err := c.fetchIncitoPublicationSections(ctx, publication.SectionRequests, defaultIncitoSectionWorkers)
		if err != nil {
			return nil, err
		}
		publication.Sections = sections
	}
	if len(publication.Offers) == 0 && len(publication.Sections) > 0 {
		publication.Offers = IncitoSectionsToOffers(publication.Sections)
	}
	return publication, nil
}

func (c *Client) fetchIncitoPublicationSections(ctx context.Context, requests []IncitoSectionRequest, workers int) ([]IncitoSection, error) {
	if len(requests) == 0 {
		return nil, nil
	}
	if workers <= 0 {
		workers = defaultIncitoSectionWorkers
	}
	if workers > len(requests) {
		workers = len(requests)
	}

	type sectionJob struct {
		Index   int
		Request IncitoSectionRequest
	}
	type sectionResult struct {
		Index   int
		Section IncitoSection
		Err     error
	}

	jobs := make(chan sectionJob)
	results := make(chan sectionResult)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				section, err := c.FetchIncitoPublicationSection(ctx, job.Request)
				results <- sectionResult{Index: job.Index, Section: section, Err: err}
			}
		}()
	}

	go func() {
		for index, request := range requests {
			jobs <- sectionJob{Index: index, Request: request}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	sections := make([]IncitoSection, len(requests))
	for result := range results {
		if result.Err != nil {
			return nil, result.Err
		}
		sections[result.Index] = result.Section
	}
	return sections, nil
}

// FetchIncitoPublicationSection renders and parses one embedded Incito section.
func (c *Client) FetchIncitoPublicationSection(ctx context.Context, request IncitoSectionRequest) (IncitoSection, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return IncitoSection{}, err
	}
	response, err := c.executePostText(ctx, incitoSectionEndpoint, "application/json", body, func(headers map[string]string) {
		headers["Accept"] = "*/*"
		headers["Origin"] = "https://etilbudsavis.dk"
		headers["Referer"] = "https://etilbudsavis.dk/"
		headers["x-api-key"] = appCacheAPIKey
	})
	if err != nil {
		return IncitoSection{}, err
	}
	return ParseIncitoSection([]byte(response), request)
}
