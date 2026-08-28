package tjekapi

import (
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	appPriceRegex   = regexp.MustCompile(`(?i),\s*app-pris`)
	priceRegex      = regexp.MustCompile(`(?i)DKK\s+(\d+(?:\.\d+)?)`)
	cleanPriceRegex = regexp.MustCompile(`(?i),\s*DKK\s+\d+(?:\.\d+)?`)
	packSizeRegex   = regexp.MustCompile(`(\d+)x(\d+)cl`)
)

// ParseOfferName extracts a clean display name, price, and app-price flag.
func ParseOfferName(offerName string) ParsedOfferName {
	lower := strings.ToLower(offerName)
	isAppPrice := strings.Contains(lower, "app-pris")
	withoutAppPrice := appPriceRegex.ReplaceAllString(offerName, "")

	var price *float64
	if match := priceRegex.FindStringSubmatch(withoutAppPrice); len(match) > 1 {
		if parsed, ok := parseFloat(match[1]); ok {
			price = &parsed
		}
	}

	cleanName := strings.TrimSpace(cleanPriceRegex.ReplaceAllString(withoutAppPrice, ""))
	return ParsedOfferName{CleanName: cleanName, Price: price, IsAppPrice: isAppPrice}
}

// FilterHotspotsByKeywords keeps hotspots whose clean offer names contain any keyword.
func FilterHotspotsByKeywords(hotspots []Hotspot, keywords []string, logger *slog.Logger) []Deal {
	if logger == nil {
		logger = slog.Default()
	}
	logger.Info("filtering hotspots by keywords", slog.Int("count", len(hotspots)))

	deals := make([]Deal, 0)
	for _, hotspot := range hotspots {
		parsed := ParseOfferName(hotspot.OfferName)
		matching := matchingKeywords(parsed.CleanName, keywords)
		if len(matching) == 0 {
			continue
		}

		deal := Deal{
			OfferName:        hotspot.OfferName,
			CleanName:        parsed.CleanName,
			Price:            parsed.Price,
			IsAppPrice:       parsed.IsAppPrice,
			MatchingKeywords: matching,
			OfferID:          hotspot.OfferID,
			X1:               hotspot.X1,
			Y1:               hotspot.Y1,
			X2:               hotspot.X2,
			Y2:               hotspot.Y2,
			PageNumber:       hotspot.PageNumber,
		}
		deals = append(deals, deal)

		logger.Info(
			"match found",
			slog.String("name", parsed.CleanName),
			slog.Any("price", parsed.Price),
			slog.Bool("app_price", parsed.IsAppPrice),
			slog.Any("keywords", matching),
		)
	}

	logger.Info("matching hotspots found", slog.Int("count", len(deals)))
	return deals
}

// ExtractPriceFromOfferName returns the DKK price embedded in a hotspot name.
func ExtractPriceFromOfferName(offerName string) *float64 {
	return ParseOfferName(offerName).Price
}

// ExtractPackSizeFromOCRText detects strings like "18 x 33 cl".
func ExtractPackSizeFromOCRText(text string) (quantity int, volumeCL int, ok bool) {
	for _, line := range strings.FieldsFunc(text, isLineBreak) {
		normalized := normalizeOCRPackLine(line)
		if normalized == "" {
			continue
		}

		match := packSizeRegex.FindStringSubmatch(normalized)
		if len(match) != 3 {
			continue
		}

		parsedQuantity, quantityOK := parseInt(match[1])
		parsedVolume, volumeOK := parseInt(match[2])
		if quantityOK && volumeOK && parsedQuantity > 1 && parsedVolume > 0 {
			return parsedQuantity, parsedVolume, true
		}
	}
	return 0, 0, false
}

// GroupAndDeduplicateOffers prefers combined "eller" offers over duplicates.
func GroupAndDeduplicateOffers(deals []Deal, logger *slog.Logger) []Deal {
	if logger == nil {
		logger = slog.Default()
	}
	logger.Info("grouping and deduplicating offers", slog.Int("count", len(deals)))

	grouped := map[string][]Deal{}
	order := make([]string, 0)
	for _, deal := range deals {
		if _, ok := grouped[deal.CleanName]; !ok {
			order = append(order, deal.CleanName)
		}
		grouped[deal.CleanName] = append(grouped[deal.CleanName], deal)
	}

	selected := make([]Deal, 0, len(grouped))
	for _, cleanName := range order {
		items := grouped[cleanName]
		chosen := items[0]
		for _, item := range items {
			if strings.Contains(strings.ToLower(item.OfferName), "eller") {
				chosen = item
				break
			}
		}
		selected = append(selected, chosen)
	}

	final := make([]Deal, 0, len(selected))
	for _, item := range selected {
		coveredByGroup := false
		for _, other := range selected {
			if other.CleanName == item.CleanName {
				continue
			}
			if strings.Contains(strings.ToLower(other.OfferName), "eller") &&
				strings.Contains(other.OfferName, item.CleanName) {
				coveredByGroup = true
				break
			}
		}
		if !coveredByGroup {
			final = append(final, item)
		}
	}

	logger.Info("offers after deduplication", slog.Int("count", len(final)))
	return final
}

func matchingKeywords(cleanName string, keywords []string) []string {
	lowerName := strings.ToLower(cleanName)
	matching := make([]string, 0)
	for _, keyword := range keywords {
		keyword = strings.TrimSpace(keyword)
		if keyword != "" && strings.Contains(lowerName, strings.ToLower(keyword)) {
			matching = append(matching, keyword)
		}
	}
	return matching
}

func parseFloat(value string) (float64, bool) {
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func parseInt(value string) (int, bool) {
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func normalizeOCRPackLine(value string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsSpace(r) {
			continue
		}
		if r == '\u00d7' {
			r = 'x'
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

func isLineBreak(r rune) bool {
	return r == '\n' || r == '\r'
}
