package tjekapi

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// IncitoOffersToHotspots flattens Incito products into Hotspot-compatible offers.
func IncitoOffersToHotspots(offers []IncitoOffer) []Hotspot {
	hotspots := make([]Hotspot, 0)
	for offerIndex, offer := range offers {
		products := usableIncitoProducts(offer)
		for productIndex, product := range products {
			offerID := incitoProductID(offerIndex, productIndex, product)
			pageNumber := offerIndex
			if offer.PageIndex != nil {
				pageNumber = *offer.PageIndex
			}
			hotspots = append(hotspots, Hotspot{
				OfferID:    offerID,
				OfferName:  incitoOfferName(offer, product),
				PageNumber: pageNumber,
			})
		}
	}
	return hotspots
}

// IncitoOffersToOfferDetails flattens Incito products into OfferDetails by generated offer ID.
func IncitoOffersToOfferDetails(offers []IncitoOffer, business Business, publication Publication) map[string]OfferDetails {
	details := make(map[string]OfferDetails)
	for offerIndex, offer := range offers {
		unitPrice, unitSymbol := parseIncitoUnitPrice(offer.Description)
		products := usableIncitoProducts(offer)
		for productIndex, product := range products {
			offerID := incitoProductID(offerIndex, productIndex, product)
			link := firstNonEmpty(product.Link, offer.Link)
			image := ""
			if product.Image != nil {
				image = *product.Image
			}

			rawProduct, _ := json.Marshal(product)
			details[offerID] = OfferDetails{
				PublicID:              offerID,
				Name:                  firstNonEmpty(product.Title, offer.Title),
				Description:           strings.TrimSpace(strings.Join(nonEmptyStrings(offer.Description, product.Description), "\n")),
				CurrencyCode:          "DKK",
				UnitPrice:             unitPrice,
				BaseUnit:              unitSymbol,
				Price:                 product.Price,
				WebshopLink:           stringPtrOrNil(link),
				Image:                 image,
				ImageLarge:            image,
				Business:              business,
				BusinessPublicID:      business.PublicID,
				PublicationPublicID:   publication.ID,
				PublicationCoverImage: publication.Thumb,
				UnitSymbol:            unitSymbol,
				Products:              []json.RawMessage{rawProduct},
			}
		}
	}
	return details
}

// IncitoSectionsToOffers synthesizes offer records for section-only Incito publications.
func IncitoSectionsToOffers(sections []IncitoSection) []IncitoOffer {
	offers := make([]IncitoOffer, 0)
	for _, section := range sections {
		if len(section.OfferIDs) == 0 {
			continue
		}
		description := strings.Join(section.Texts, "\n")
		price := parseIncitoSectionPrice(section.Texts)
		image := ""
		if len(section.Images) > 0 {
			image = section.Images[0]
		}
		pageIndex := 0
		if section.PageNumber > 0 {
			pageIndex = section.PageNumber - 1
		}
		for _, offerID := range section.OfferIDs {
			title := titleFromIncitoOfferID(offerID)
			if title == "" {
				title = firstNonEmpty(section.Title, "Incito section offer")
			}
			product := IncitoProduct{
				ID:          offerID,
				Title:       title,
				Description: description,
				Price:       price,
			}
			if image != "" {
				product.Image = &image
			}
			offers = append(offers, IncitoOffer{
				IDs:         []string{offerID},
				Title:       title,
				Description: description,
				Products:    []IncitoProduct{product},
				PageIndex:   &pageIndex,
				Meta: map[string]string{
					"sectionId": section.ID,
					"section":   section.Title,
				},
			})
		}
	}
	return offers
}

func usableIncitoProducts(offer IncitoOffer) []IncitoProduct {
	products := make([]IncitoProduct, 0, len(offer.Products))
	for _, product := range offer.Products {
		if strings.TrimSpace(product.ID) == "" &&
			strings.TrimSpace(product.Title) == "" &&
			strings.TrimSpace(product.Description) == "" &&
			product.Price != nil && *product.Price == 0 {
			continue
		}
		if strings.TrimSpace(product.ID) == "" &&
			strings.TrimSpace(product.Title) == "" &&
			strings.TrimSpace(product.Description) == "" &&
			product.Price == nil {
			continue
		}
		products = append(products, product)
	}
	if len(products) > 0 {
		return products
	}
	if strings.TrimSpace(offer.Title) == "" {
		return nil
	}
	return []IncitoProduct{{Title: offer.Title, Description: offer.Description, Link: offer.Link}}
}

func incitoProductID(offerIndex, productIndex int, product IncitoProduct) string {
	if strings.TrimSpace(product.ID) != "" {
		return product.ID
	}
	for _, id := range product.IDs {
		if strings.TrimSpace(id) != "" {
			return id
		}
	}
	return fmt.Sprintf("incito-%d-%d", offerIndex+1, productIndex+1)
}

func incitoOfferName(offer IncitoOffer, product IncitoProduct) string {
	name := firstNonEmpty(product.Title, offer.Title, "Incito offer")
	if product.Price == nil || *product.Price <= 0 {
		return name
	}
	return fmt.Sprintf("%s, DKK %.2f", name, *product.Price)
}

func titleFromIncitoOfferID(offerID string) string {
	offerID = strings.TrimPrefix(strings.TrimSpace(offerID), "offer-")
	offerID = strings.ReplaceAll(offerID, "-", " ")
	if offerID == "" {
		return ""
	}
	words := strings.Fields(offerID)
	for index, word := range words {
		if len(word) == 0 {
			continue
		}
		words[index] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}

var incitoUnitPriceRegex = regexp.MustCompile(`(?i)([0-9][0-9.,]*)\s*/\s*([[:alpha:].]+)`)
var incitoSectionPriceRegex = regexp.MustCompile(`(?i)(?:fra\s*)?([0-9][0-9\s.]*(?:,[0-9]+)?)\s*(?::-|kr\.?|dkk)`)

func parseIncitoUnitPrice(value string) (*float64, string) {
	matches := incitoUnitPriceRegex.FindAllStringSubmatch(value, -1)
	if len(matches) == 0 {
		return nil, ""
	}
	match := matches[len(matches)-1]
	parsed, ok := parseDanishFloat(match[1])
	if !ok {
		return nil, ""
	}
	return &parsed, strings.Trim(match[2], ".")
}

func parseIncitoSectionPrice(texts []string) *float64 {
	for i := len(texts) - 1; i >= 0; i-- {
		matches := incitoSectionPriceRegex.FindAllStringSubmatch(texts[i], -1)
		if len(matches) == 0 {
			continue
		}
		match := matches[len(matches)-1]
		parsed, ok := parseDanishFloat(strings.ReplaceAll(match[1], " ", ""))
		if ok && parsed > 0 {
			return &parsed
		}
	}
	return nil
}

func parseDanishFloat(value string) (float64, bool) {
	value = strings.TrimSpace(value)
	if strings.Contains(value, ",") {
		value = strings.ReplaceAll(value, ".", "")
		value = strings.ReplaceAll(value, ",", ".")
	}
	parsed, err := strconv.ParseFloat(value, 64)
	return parsed, err == nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func nonEmptyStrings(values ...string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, strings.TrimSpace(value))
		}
	}
	return result
}

func stringPtrOrNil(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}
