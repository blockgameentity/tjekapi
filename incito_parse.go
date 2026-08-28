package tjekapi

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ParseIncitoPublication extracts tjek.offer.v1 blocks from an Incito response.
func ParseIncitoPublication(data []byte) (*IncitoPublication, error) {
	var header struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Locale  string `json:"locale"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return nil, fmt.Errorf("parse incito publication: %w", err)
	}

	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse incito tree: %w", err)
	}

	publication := &IncitoPublication{
		ID:      header.ID,
		Version: header.Version,
		Locale:  header.Locale,
		Raw:     append(json.RawMessage(nil), data...),
		Offers:  extractIncitoOffers(root),
	}
	publication.SectionRequests = extractIncitoSectionRequests(root)
	return publication, nil
}

// ParseIncitoSection extracts text and image assets from one rendered Incito section.
func ParseIncitoSection(data []byte, request IncitoSectionRequest) (IncitoSection, error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return IncitoSection{}, fmt.Errorf("parse incito section: %w", err)
	}
	texts, images := extractIncitoSectionContent(root)
	return IncitoSection{
		ID:         request.SectionID,
		Title:      request.Title,
		PageNumber: request.PageNumber,
		PageCount:  request.PageCount,
		DesignID:   request.DesignID,
		OfferIDs:   append([]string(nil), request.OfferIDs...),
		Texts:      texts,
		Images:     images,
		Raw:        append(json.RawMessage(nil), data...),
		Layout:     append(json.RawMessage(nil), data...),
	}, nil
}

func extractIncitoOffers(root any) []IncitoOffer {
	offers := make([]IncitoOffer, 0)
	var walk func(any, []string)
	walk = func(value any, path []string) {
		switch node := value.(type) {
		case []any:
			for index, item := range node {
				walk(item, append(path, strconv.Itoa(index)))
			}
		case map[string]any:
			if rawOffer, ok := node["tjek.offer.v1"]; ok {
				if offer, ok := parseIncitoOffer(rawOffer, path); ok {
					offers = append(offers, offer)
				}
			}
			for key, item := range node {
				walk(item, append(path, key))
			}
		}
	}
	walk(root, nil)
	return offers
}

func extractIncitoSectionRequests(root any) []IncitoSectionRequest {
	titles := incitoSectionTitles(root)
	requests := make([]IncitoSectionRequest, 0)
	seen := map[string]bool{}

	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, item := range node {
				walk(item)
			}
		case map[string]any:
			if body, ok := node["body"].(string); ok {
				var request IncitoSectionRequest
				if err := json.Unmarshal([]byte(body), &request); err == nil && request.SectionID != "" {
					key := request.SectionID + ":" + request.DesignID
					if !seen[key] {
						request.Title = titles[request.SectionID]
						requests = append(requests, request)
						seen[key] = true
					}
				}
			}
			for _, item := range node {
				walk(item)
			}
		}
	}
	walk(root)
	return requests
}

func incitoSectionTitles(root any) map[string]string {
	titles := map[string]string{}
	node, ok := root.(map[string]any)
	if !ok {
		return titles
	}
	items, ok := node["table_of_contents"].([]any)
	if !ok {
		return titles
	}
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		viewID, _ := entry["view_id"].(string)
		title, _ := entry["title"].(string)
		if viewID != "" && title != "" {
			titles[viewID] = title
		}
	}
	return titles
}

func parseIncitoOffer(value any, path []string) (IncitoOffer, bool) {
	raw, err := json.Marshal(value)
	if err != nil {
		return IncitoOffer{}, false
	}
	var offer IncitoOffer
	if err := json.Unmarshal(raw, &offer); err != nil {
		return IncitoOffer{}, false
	}
	offer.Raw = raw
	offer.SourcePath = append([]string(nil), path...)
	for index := range offer.Products {
		productRaw, _ := json.Marshal(offer.Products[index])
		offer.Products[index].Raw = productRaw
	}
	if strings.TrimSpace(offer.Title) == "" && len(offer.Products) == 0 {
		return IncitoOffer{}, false
	}
	return offer, true
}

type incitoImageCandidate struct {
	URL  string
	Area float64
}

func extractIncitoSectionContent(root any) ([]string, []string) {
	texts := make([]string, 0)
	textSeen := map[string]bool{}
	images := make([]incitoImageCandidate, 0)
	imageSeen := map[string]bool{}

	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, item := range node {
				walk(item)
			}
		case map[string]any:
			if text, ok := node["text"].(string); ok {
				text = strings.TrimSpace(text)
				if text != "" && !textSeen[text] {
					texts = append(texts, text)
					textSeen[text] = true
				}
			}
			if image, ok := node["background_image"].(string); ok && image != "" && !imageSeen[image] {
				images = append(images, incitoImageCandidate{URL: image, Area: incitoLayoutArea(node)})
				imageSeen[image] = true
			}
			if image, ok := node["image"].(string); ok && image != "" && !imageSeen[image] {
				images = append(images, incitoImageCandidate{URL: image, Area: incitoLayoutArea(node)})
				imageSeen[image] = true
			}
			for _, item := range node {
				walk(item)
			}
		}
	}
	walk(root)

	slicesSortImages(images)
	resultImages := make([]string, 0, len(images))
	for _, image := range images {
		resultImages = append(resultImages, image.URL)
	}
	return texts, resultImages
}

func incitoLayoutArea(node map[string]any) float64 {
	width, widthOK := numericAny(node["layout_width"])
	height, heightOK := numericAny(node["layout_height"])
	if !widthOK || !heightOK {
		return 0
	}
	return width * height
}

func numericAny(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func slicesSortImages(images []incitoImageCandidate) {
	for i := 1; i < len(images); i++ {
		current := images[i]
		j := i - 1
		for j >= 0 && images[j].Area < current.Area {
			images[j+1] = images[j]
			j--
		}
		images[j+1] = current
	}
}
