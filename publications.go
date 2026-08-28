package tjekapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// FetchPublicationIDs returns publication IDs for every business currently in SSR data.
func (c *Client) FetchPublicationIDs(ctx context.Context) ([]BusinessPublicationIDs, error) {
	ssrData, err := c.FetchSSRData(ctx)
	if err != nil {
		return nil, err
	}
	return ssrData.PublicationIDs, nil
}

// PublicationIDsForBusiness returns publication IDs for a business name, slug, or public ID.
func (c *Client) PublicationIDsForBusiness(ctx context.Context, business string) ([]string, error) {
	index, err := c.FetchPublicationIDs(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range index {
		if businessMatches(item.Business, business) {
			return append([]string(nil), item.PublicationIDs...), nil
		}
	}
	return nil, fmt.Errorf("business %q not found in SSR data", business)
}

// CurrentPublicationID returns the first publication ID for a business.
func (c *Client) CurrentPublicationID(ctx context.Context, business string) (string, error) {
	ids, err := c.PublicationIDsForBusiness(ctx, business)
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", fmt.Errorf("business %q has no publications in SSR data", business)
	}
	return ids[0], nil
}

// PublicationsFromAppData extracts the groupedFronts publication index from app-data chunks.
func PublicationsFromAppData(chunks []AppDataChunk) ([]BusinessPublications, error) {
	chunk, ok := FindAppDataChunk(chunks, "groupedFronts")
	if !ok {
		return nil, ErrAppDataKeyNotFound
	}
	return PublicationsFromGroupedFronts(chunk.Data)
}

// FindAppDataChunk returns the first app-data chunk matching a decoded key name.
func FindAppDataChunk(chunks []AppDataChunk, keyName string) (AppDataChunk, bool) {
	for _, chunk := range chunks {
		if chunk.Key.Name == keyName {
			return chunk, true
		}
	}
	return AppDataChunk{}, false
}

// PublicationsFromGroupedFronts decodes the groupedFronts SSR payload.
func PublicationsFromGroupedFronts(raw json.RawMessage) ([]BusinessPublications, error) {
	var groups []json.RawMessage
	if err := json.Unmarshal(raw, &groups); err != nil {
		return nil, fmt.Errorf("parse groupedFronts: %w", err)
	}

	result := make([]BusinessPublications, 0)
	for index, groupRaw := range groups {
		var tuple []json.RawMessage
		if err := json.Unmarshal(groupRaw, &tuple); err != nil {
			return nil, fmt.Errorf("parse groupedFronts group %d: %w", index, err)
		}
		if len(tuple) != 2 {
			return nil, fmt.Errorf("parse groupedFronts group %d: expected [category, fronts]", index)
		}

		var category string
		if err := json.Unmarshal(tuple[0], &category); err != nil {
			return nil, fmt.Errorf("parse groupedFronts category %d: %w", index, err)
		}

		var fronts []BusinessPublications
		if err := json.Unmarshal(tuple[1], &fronts); err != nil {
			return nil, fmt.Errorf("parse groupedFronts fronts %q: %w", category, err)
		}
		for _, front := range fronts {
			if front.Category == "" {
				front.Category = category
			}
			result = append(result, front)
		}
	}
	return result, nil
}

// PublicationIDsByBusiness compacts publication metadata into ordered IDs by business.
func PublicationIDsByBusiness(fronts []BusinessPublications) []BusinessPublicationIDs {
	indexes := make(map[string]int, len(fronts))
	result := make([]BusinessPublicationIDs, 0, len(fronts))

	for _, front := range fronts {
		key := front.Business.PublicID
		if key == "" {
			key = strings.ToLower(front.Business.Name)
		}
		if key == "" {
			continue
		}

		resultIndex, ok := indexes[key]
		if !ok {
			indexes[key] = len(result)
			result = append(result, BusinessPublicationIDs{
				Business:       front.Business,
				Category:       front.Category,
				PublicationIDs: make([]string, 0, len(front.Publications)),
			})
			resultIndex = len(result) - 1
		}

		for _, publication := range front.Publications {
			appendUniqueString(&result[resultIndex].PublicationIDs, publication.ID)
		}
	}
	return result
}

// OfferReferencesFromAppData extracts compact offer references from app-data offers chunks.
func OfferReferencesFromAppData(chunks []AppDataChunk) ([]OfferReference, error) {
	chunk, ok := FindAppDataChunk(chunks, "offers")
	if !ok {
		return nil, ErrAppDataKeyNotFound
	}

	var payload struct {
		Data []OfferReference `json:"data"`
	}
	if err := json.Unmarshal(chunk.Data, &payload); err != nil {
		return nil, fmt.Errorf("parse offers app-data: %w", err)
	}
	return payload.Data, nil
}

func mergeOfferPublicationIDs(index []BusinessPublicationIDs, offers []OfferReference) []BusinessPublicationIDs {
	positions := make(map[string]int, len(index))
	for idx, item := range index {
		if item.Business.PublicID != "" {
			positions[item.Business.PublicID] = idx
		}
	}

	for _, offer := range offers {
		businessID := offer.Business.PublicID
		if businessID == "" {
			businessID = offer.BusinessPublicID
		}
		if businessID == "" || offer.PublicationPublicID == "" {
			continue
		}

		position, ok := positions[businessID]
		if !ok {
			business := offer.Business
			if business.PublicID == "" {
				business.PublicID = businessID
			}
			positions[businessID] = len(index)
			index = append(index, BusinessPublicationIDs{Business: business})
			position = len(index) - 1
		}
		appendUniqueString(&index[position].PublicationIDs, offer.PublicationPublicID)
	}
	return index
}

func businessMatches(business Business, query string) bool {
	query = normalizeBusinessKey(query)
	if query == "" {
		return false
	}
	if normalizeBusinessKey(business.PublicID) == query || normalizeBusinessKey(business.Name) == query {
		return true
	}
	for _, slug := range business.Slugs {
		if normalizeBusinessKey(slug) == query {
			return true
		}
	}
	return false
}

func normalizeBusinessKey(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.ReplaceAll(value, "-", "")
	value = strings.ReplaceAll(value, "_", "")
	value = strings.ReplaceAll(value, " ", "")
	return value
}

func appendUniqueString(values *[]string, value string) {
	if value == "" {
		return
	}
	for _, existing := range *values {
		if existing == value {
			return
		}
	}
	*values = append(*values, value)
}
