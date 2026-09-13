package tjekapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	stdhtml "html"

	nethtml "golang.org/x/net/html"
)

// DefaultPrejBaseURL is the consumer website. All scraping uses this host;
// no API key is required because product pages server-render prices and
// embed the 30-day price history in the PriceChart astro-island props.
const DefaultPrejBaseURL = "https://prej.dk"

// PrejProductURL builds the canonical product page URL from a slug and numeric ID.
func PrejProductURL(baseURL, slug string, id int) string {
	baseURL = strings.TrimSuffix(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultPrejBaseURL
	}
	slug = strings.Trim(slug, "/")
	if id > 0 && !strings.HasSuffix(slug, "-"+strconv.Itoa(id)) {
		slug = slug + "-" + strconv.Itoa(id)
	}
	return baseURL + "/produkt/" + slug
}

// PrejSearchURL builds a server-rendered search URL for a free-text query.
func PrejSearchURL(baseURL, query string) string {
	baseURL = strings.TrimSuffix(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultPrejBaseURL
	}
	return baseURL + "/produkter?q=" + url.QueryEscape(query)
}

// PrejChainPrice is one chain's current price scraped from a product page.
type PrejChainPrice struct {
	ChainSlug     string  `json:"chainSlug"`
	ChainName     string  `json:"chainName"`
	PriceDKK      float64 `json:"priceDKK"`
	PriceOre      int     `json:"priceOre"`
	QuantityText  string  `json:"quantityText,omitempty"`
	UnitPriceText string  `json:"unitPriceText,omitempty"`
	IsCheapest    bool    `json:"isCheapest"`
	IsOffer       bool    `json:"isOffer"`
	OfferEndsText string  `json:"offerEndsText,omitempty"`
	LastSeenText  string  `json:"lastSeenText,omitempty"`
}

// PrejHistoryPoint is one chain/day price in øre from the embedded chart data.
type PrejHistoryPoint struct {
	ChainSlug string  `json:"chainSlug"`
	ChainName string  `json:"chainName"`
	PriceOre  int     `json:"priceOre"`
	PriceDKK  float64 `json:"priceDKK"`
	UnitPrice *int    `json:"unitPrice,omitempty"`
	Date      string  `json:"date"`
}

// PrejProduct is a fully scraped prej.dk product page.
type PrejProduct struct {
	URL          string             `json:"url"`
	ID           int                `json:"id"`
	Slug         string             `json:"slug"`
	Name         string             `json:"name"`
	Brand        string             `json:"brand"`
	GTIN         string             `json:"gtin,omitempty"`
	QuantityText string             `json:"quantityText,omitempty"`
	Category     string             `json:"category,omitempty"`
	ImageURL     string             `json:"imageURL,omitempty"`
	Description  string             `json:"description,omitempty"`
	Prices       []PrejChainPrice   `json:"prices"`
	History      []PrejHistoryPoint `json:"history"`
}

// PrejSearchResult is one product card scraped from /produkter?q=....
type PrejSearchResult struct {
	URL         string  `json:"url"`
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	MinPriceDKK float64 `json:"minPriceDKK"`
	MaxPriceDKK float64 `json:"maxPriceDKK"`
	ChainCount  int     `json:"chainCount"`
	OnOffer     bool    `json:"onOffer"`
}

// PrejChainSummary aggregates one chain's history for comparison.
type PrejChainSummary struct {
	ChainSlug    string  `json:"chainSlug"`
	ChainName    string  `json:"chainName"`
	Points       int     `json:"points"`
	CurrentOre   int     `json:"currentOre"`
	CurrentDKK   float64 `json:"currentDKK"`
	MinOre       int     `json:"minOre"`
	MaxOre       int     `json:"maxOre"`
	AvgOre       int     `json:"avgOre"`
	FirstOre     int     `json:"firstOre"`
	DropPct      float64 `json:"dropPct"`
	IsCheapest   bool    `json:"isCheapest"`
	IsLowestEver bool    `json:"isLowestEver"`
}

// PrejOfferVerdict answers "is this Tjek/avisoffer actually cheap?"
// by comparing a candidate price against scraped history.
type PrejOfferVerdict struct {
	CandidateOre     int     `json:"candidateOre"`
	CandidateDKK     float64 `json:"candidateDKK"`
	CheapestOre      int     `json:"cheapestOre"`
	CheapestChain    string  `json:"cheapestChain"`
	MinHistoryOre    int     `json:"minHistoryOre"`
	PctAboveCheapest float64 `json:"pctAboveCheapest"`
	PctAboveLowest   float64 `json:"pctAboveLowest"`
	IsCheapestNow    bool    `json:"isCheapestNow"`
	IsLowestEver     bool    `json:"isLowestEver"`
	IsGoodDeal       bool    `json:"isGoodDeal"`
}

// FetchPrejSearch loads the server-rendered search page and extracts product cards.
func (c *Client) FetchPrejSearch(ctx context.Context, query string) ([]PrejSearchResult, error) {
	endpoint := PrejSearchURL(DefaultPrejBaseURL, query)
	body, err := c.executeText(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	return ParsePrejSearch(body)
}

// FetchPrejProduct loads a product page URL and extracts prices plus chart history.
func (c *Client) FetchPrejProduct(ctx context.Context, productURL string) (*PrejProduct, error) {
	body, err := c.executeText(ctx, productURL)
	if err != nil {
		return nil, err
	}
	return ParsePrejProductPage(body, productURL)
}

// FetchPrejProductByID loads a product page when only the numeric ID and slug are known.
func (c *Client) FetchPrejProductByID(ctx context.Context, slug string, id int) (*PrejProduct, error) {
	return c.FetchPrejProduct(ctx, PrejProductURL(DefaultPrejBaseURL, slug, id))
}

// ParsePrejSearch extracts /produkt/ cards from a /produkter?q=... document.
func ParsePrejSearch(document string) ([]PrejSearchResult, error) {
	root, err := nethtml.Parse(strings.NewReader(document))
	if err != nil {
		return nil, fmt.Errorf("parse prej search HTML: %w", err)
	}
	results := make([]PrejSearchResult, 0)
	var walk func(*nethtml.Node)
	walk = func(node *nethtml.Node) {
		if node.Type == nethtml.ElementNode && node.Data == "a" {
			href := attrValue(node, "href")
			if strings.HasPrefix(href, "/produkt/") {
				if result, ok := prejSearchCard(node, href); ok {
					results = append(results, result)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return dedupePrejSearch(results), nil
}

func prejSearchCard(anchor *nethtml.Node, href string) (PrejSearchResult, bool) {
	text := strings.Join(strings.Fields(nodeText(anchor)), " ")
	if text == "" {
		return PrejSearchResult{}, false
	}
	slug, id := splitPrejSlugID(strings.TrimPrefix(href, "/produkt/"))
	name := prejCardName(anchor, text)
	result := PrejSearchResult{
		URL:     DefaultPrejBaseURL + "/produkt/" + strings.TrimPrefix(href, "/produkt/"),
		ID:      id,
		Name:    name,
		OnOffer: prejCardOnOffer(anchor, text),
	}
	result.MinPriceDKK, result.MaxPriceDKK = prejCardPriceRange(anchor, text)
	result.ChainCount = prejCardChains(anchor, text)
	_ = slug
	if result.Name == "" {
		return PrejSearchResult{}, false
	}
	return result, true
}

func prejCardName(anchor *nethtml.Node, fallback string) string {
	if el := findPrejClass(anchor, "product-name"); el != nil {
		if text := strings.TrimSpace(nodeText(el)); text != "" {
			return text
		}
	}
	// Fallback: strip trailing price/store fragments like "4,00 kr– 8,95 kr 6 butikker".
	for _, marker := range []string{" kr", " butik"} {
		if index := strings.Index(fallback, marker); index > 0 {
			candidate := strings.TrimSpace(fallback[:index])
			if fields := strings.Fields(candidate); len(fields) > 0 {
				// Drop trailing price tokens (e.g. "4,00 – 8,95").
				for len(fields) > 0 && isPriceToken(fields[len(fields)-1]) {
					fields = fields[:len(fields)-1]
				}
				if len(fields) > 0 {
					return strings.Join(fields, " ")
				}
			}
		}
	}
	return fallback
}

func prejCardOnOffer(anchor *nethtml.Node, text string) bool {
	if findPrejClass(anchor, "offer-badge") != nil || findPrejClass(anchor, "drop-badge") != nil {
		return true
	}
	return containsFold(text, "tilbud")
}

// prejCardPriceRange prefers the structured price-min/price-max spans.
// Live cards render `<span class="price-min">30,00 kr</span>` and an
// optional `<span class="price-max">– 50,00 kr</span>`; free-text
// scanning is only a fallback because adjacent spans concatenate
// without whitespace ("kr–").
func prejCardPriceRange(anchor *nethtml.Node, text string) (float64, float64) {
	if el := findPrejClass(anchor, "price-min"); el != nil {
		if min, ok := parseDanishPrice(nodeText(el)); ok {
			max := min
			if maxEl := findPrejClass(anchor, "price-max"); maxEl != nil {
				if parsed, ok := parseDanishPrice(nodeText(maxEl)); ok {
					max = parsed
				}
			}
			if max < min {
				min, max = max, min
			}
			return min, max
		}
	}
	return prejCardPrices(text)
}

// prejCardChains counts chain-logo images plus the "+N" overflow badge.
// Live cards show at most a few logos followed by e.g. "+4"; older
// markup wrote "6 butikker" as text, kept as fallback.
func prejCardChains(anchor *nethtml.Node, text string) int {
	logos := collectNodes(anchor, func(node *nethtml.Node) bool {
		return node.Type == nethtml.ElementNode && node.Data == "img" && hasClass(node, "chain-logo")
	})
	extra := 0
	if el := findPrejClass(anchor, "chain-extra"); el != nil {
		fields := strings.Fields(strings.TrimSpace(nodeText(el)))
		for _, field := range fields {
			if count, err := strconv.Atoi(strings.Trim(field, "+")); err == nil {
				extra = count
				break
			}
		}
	}
	if len(logos) > 0 || extra > 0 {
		return len(logos) + extra
	}
	return prejCardChainCount(text)
}

func prejCardPrices(text string) (float64, float64) {
	prices := findDanishPrices(text)
	if len(prices) == 0 {
		return 0, 0
	}
	min, max := prices[0], prices[0]
	for _, price := range prices[1:] {
		if price < min {
			min = price
		}
		if price > max {
			max = price
		}
	}
	return min, max
}

func prejCardChainCount(text string) int {
	lower := strings.ToLower(text)
	for _, field := range strings.Fields(lower) {
		if count, err := strconv.Atoi(field); err == nil && strings.Contains(lower[strings.Index(lower, field):], "butik") {
			return count
		}
	}
	return 0
}

func dedupePrejSearch(results []PrejSearchResult) []PrejSearchResult {
	seen := make(map[string]bool, len(results))
	deduped := make([]PrejSearchResult, 0, len(results))
	for _, result := range results {
		key := result.URL
		if key == "" {
			key = result.Name
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, result)
	}
	return deduped
}

// ParsePrejProductPage extracts JSON-LD metadata, rendered price rows,
// and the PriceChart astro-island history from a /produkt/ document.
func ParsePrejProductPage(document, pageURL string) (*PrejProduct, error) {
	root, err := nethtml.Parse(strings.NewReader(document))
	if err != nil {
		return nil, fmt.Errorf("parse prej product HTML: %w", err)
	}
	product := &PrejProduct{URL: pageURL}
	product.Slug, product.ID = splitPrejSlugID(pageURL)
	fillPrejFromJSONLD(root, product)
	prices := prejPriceRows(root)
	if len(prices) > 0 {
		product.Prices = prices
	}
	if product.Name == "" {
		if el := findPrejClass(root, "product-title"); el != nil {
			product.Name = strings.TrimSpace(nodeText(el))
		}
	}
	history, historyErr := prejHistoryFromIslands(root)
	if historyErr != nil {
		return nil, historyErr
	}
	product.History = history
	if product.Name == "" {
		return nil, fmt.Errorf("prej product page has no recognizable product name")
	}
	return product, nil
}

func splitPrejSlugID(raw string) (string, int) {
	trimmed := strings.TrimSpace(raw)
	if index := strings.Index(trimmed, "?"); index >= 0 {
		trimmed = trimmed[:index]
	}
	if index := strings.Index(trimmed, "#"); index >= 0 {
		trimmed = trimmed[:index]
	}
	trimmed = strings.TrimSuffix(trimmed, "/")
	slug := trimmed
	if index := strings.LastIndex(trimmed, "/"); index >= 0 {
		slug = trimmed[index+1:]
	}
	id := 0
	if index := strings.LastIndex(slug, "-"); index >= 0 {
		if parsed, err := strconv.Atoi(slug[index+1:]); err == nil {
			id = parsed
		}
	}
	return slug, id
}

// fillPrejFromJSONLD reads the schema.org Product block for name/brand/gtin/prices.
func fillPrejFromJSONLD(root *nethtml.Node, product *PrejProduct) {
	scripts := collectNodes(root, func(node *nethtml.Node) bool {
		return node.Type == nethtml.ElementNode && node.Data == "script" &&
			strings.EqualFold(attrValue(node, "type"), "application/ld+json")
	})
	for _, script := range scripts {
		var payload struct {
			Graph []json.RawMessage `json:"@graph"`
		}
		document := strings.TrimSpace(nodeText(script))
		if document == "" {
			continue
		}
		// The block is {"@context":...,"@graph":[...]}; fall back to a single object.
		var graph []json.RawMessage
		if err := json.Unmarshal([]byte(document), &payload); err == nil && len(payload.Graph) > 0 {
			graph = payload.Graph
		} else {
			var single json.RawMessage
			if err := json.Unmarshal([]byte(document), &single); err != nil {
				continue
			}
			graph = []json.RawMessage{single}
		}
		for _, item := range graph {
			var typed struct {
				Type        string `json:"@type"`
				Name        string `json:"name"`
				Description string `json:"description"`
				Image       string `json:"image"`
				Brand       struct {
					Name string `json:"name"`
				} `json:"brand"`
				GTIN     string `json:"gtin"`
				Category string `json:"category"`
				Weight   struct {
					Value float64 `json:"value"`
					Unit  string  `json:"unitText"`
				} `json:"weight"`
				Offers struct {
					LowPrice  string `json:"lowPrice"`
					HighPrice string `json:"highPrice"`
					Offers    []struct {
						Seller struct {
							Name string `json:"name"`
						} `json:"seller"`
						Price string `json:"price"`
					} `json:"offers"`
				} `json:"offers"`
			}
			if err := json.Unmarshal(item, &typed); err != nil {
				continue
			}
			if typed.Type != "Product" {
				continue
			}
			if product.Name == "" {
				product.Name = typed.Name
			}
			if product.Description == "" {
				product.Description = typed.Description
			}
			if product.ImageURL == "" {
				product.ImageURL = typed.Image
			}
			if product.Brand == "" {
				product.Brand = typed.Brand.Name
			}
			if product.GTIN == "" {
				product.GTIN = typed.GTIN
			}
			if product.Category == "" {
				product.Category = typed.Category
			}
			if product.QuantityText == "" && typed.Weight.Value > 0 {
				product.QuantityText = strings.TrimSpace(strconv.FormatFloat(typed.Weight.Value, 'f', -1, 64) + " " + typed.Weight.Unit)
			}
			if len(product.Prices) == 0 && len(typed.Offers.Offers) > 0 {
				for _, offer := range typed.Offers.Offers {
					price, ok := parseDanishPrice(offer.Price)
					if !ok {
						continue
					}
					product.Prices = append(product.Prices, PrejChainPrice{
						ChainName: offer.Seller.Name,
						ChainSlug: slugifyChain(offer.Seller.Name),
						PriceDKK:  price,
						PriceOre:  dkkToOre(price),
					})
				}
			}
		}
	}
}

func prejPriceRows(root *nethtml.Node) []PrejChainPrice {
	items := collectNodes(root, func(node *nethtml.Node) bool {
		return node.Type == nethtml.ElementNode && node.Data == "li" && hasClass(node, "price-row")
	})
	prices := make([]PrejChainPrice, 0, len(items))
	for _, item := range items {
		price := PrejChainPrice{IsCheapest: hasClass(item, "cheapest")}
		if link := findPrejClass(item, "chain-name"); link != nil {
			price.ChainName = strings.TrimSpace(nodeText(link))
			if href := attrValue(link, "href"); strings.HasPrefix(href, "/butik/") {
				price.ChainSlug = strings.Trim(strings.TrimPrefix(href, "/butik/"), "/")
			}
		}
		if price.ChainSlug == "" {
			if logo := findNode(item, func(node *nethtml.Node) bool {
				return node.Type == nethtml.ElementNode && node.Data == "a" && strings.HasPrefix(attrValue(node, "href"), "/butik/")
			}); logo != nil {
				price.ChainSlug = strings.Trim(strings.TrimPrefix(attrValue(logo, "href"), "/butik/"), "/")
			}
		}
		if price.ChainName == "" {
			price.ChainName = price.ChainSlug
		}
		if el := findPrejClass(item, "row-price"); el != nil {
			if parsed, ok := parseDanishPrice(nodeText(el)); ok {
				price.PriceDKK = parsed
				price.PriceOre = dkkToOre(parsed)
			}
		}
		if el := findPrejClass(item, "row-unit-pill"); el != nil {
			price.QuantityText = strings.TrimSpace(nodeText(el))
		}
		if el := findPrejClass(item, "row-unit-price"); el != nil {
			price.UnitPriceText = strings.TrimSpace(nodeText(el))
		}
		if el := findPrejClass(item, "offer-ends-badge"); el != nil {
			if text := strings.TrimSpace(nodeText(el)); text != "" {
				price.IsOffer = true
				price.OfferEndsText = text
			}
		}
		if el := findPrejClass(item, "last-seen"); el != nil {
			price.LastSeenText = strings.TrimSpace(nodeText(el))
		}
		if price.ChainSlug == "" && price.ChainName == "" {
			continue
		}
		if price.PriceOre == 0 && price.PriceDKK == 0 {
			continue
		}
		prices = append(prices, price)
	}
	return prices
}

// prejHistoryFromIslands decodes the PriceChart astro-island props:
// props={"history":[1,[[0,{...}],...]],"chainLogos":...}.
func prejHistoryFromIslands(root *nethtml.Node) ([]PrejHistoryPoint, error) {
	islands := collectNodes(root, func(node *nethtml.Node) bool {
		if node.Type != nethtml.ElementNode || !strings.EqualFold(node.Data, "astro-island") {
			return false
		}
		return strings.Contains(attrValue(node, "component-url"), "PriceChart")
	})
	if len(islands) == 0 {
		return nil, nil
	}
	points := make([]PrejHistoryPoint, 0)
	for _, island := range islands {
		raw := stdhtml.UnescapeString(attrValue(island, "props"))
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var props map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &props); err != nil {
			return nil, fmt.Errorf("decode prej chart props: %w", err)
		}
		encoded, ok := props["history"]
		if !ok {
			continue
		}
		var tuple any
		if err := json.Unmarshal(encoded, &tuple); err != nil {
			return nil, fmt.Errorf("decode prej history tuple: %w", err)
		}
		revived := astroRevive(tuple)
		items, ok := revived.([]any)
		if !ok {
			return nil, fmt.Errorf("decode prej history: expected array, got %T", revived)
		}
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				continue
			}
			point := PrejHistoryPoint{
				ChainSlug: stringValue(object["chain_slug"]),
				ChainName: stringValue(object["chain_name"]),
				Date:      stringValue(object["date"]),
			}
			price, ok := numberValue(object["price"])
			if !ok {
				continue
			}
			point.PriceOre = int(price)
			point.PriceDKK = float64(point.PriceOre) / 100
			if unit, ok := numberValue(object["unit_price"]); ok {
				unitOre := int(unit)
				point.UnitPrice = &unitOre
			}
			if point.Date == "" {
				continue
			}
			points = append(points, point)
		}
	}
	sort.Slice(points, func(i, j int) bool {
		if points[i].Date == points[j].Date {
			return points[i].ChainSlug < points[j].ChainSlug
		}
		return points[i].Date < points[j].Date
	})
	return points, nil
}

// astroRevive decodes Astro's devalue-style [tag, payload] tuples:
// [0, primitive|{key: encoded}] and [1, [encoded...]].
func astroRevive(value any) any {
	tuple, ok := value.([]any)
	if !ok || len(tuple) != 2 {
		if object, ok := value.(map[string]any); ok {
			revived := make(map[string]any, len(object))
			for key, item := range object {
				revived[key] = astroRevive(item)
			}
			return revived
		}
		return value
	}
	tag, ok := tuple[0].(float64)
	if !ok {
		return tuple[1]
	}
	switch int(tag) {
	case 0:
		switch payload := tuple[1].(type) {
		case map[string]any:
			revived := make(map[string]any, len(payload))
			for key, item := range payload {
				revived[key] = astroRevive(item)
			}
			return revived
		default:
			return payload
		}
	case 1:
		items, ok := tuple[1].([]any)
		if !ok {
			return []any{}
		}
		revived := make([]any, len(items))
		for index, item := range items {
			revived[index] = astroRevive(item)
		}
		return revived
	default:
		return tuple[1]
	}
}

// GroupPrejHistoryByChain groups history points by chain slug, oldest first.
func GroupPrejHistoryByChain(history []PrejHistoryPoint) map[string][]PrejHistoryPoint {
	grouped := make(map[string][]PrejHistoryPoint)
	for _, point := range history {
		key := point.ChainSlug
		if key == "" {
			key = point.ChainName
		}
		grouped[key] = append(grouped[key], point)
	}
	for key := range grouped {
		sort.Slice(grouped[key], func(i, j int) bool {
			return grouped[key][i].Date < grouped[key][j].Date
		})
	}
	return grouped
}

// SummarizePrejHistory aggregates each chain's series for price comparison.
func SummarizePrejHistory(history []PrejHistoryPoint) []PrejChainSummary {
	grouped := GroupPrejHistoryByChain(history)
	summaries := make([]PrejChainSummary, 0, len(grouped))
	cheapest := 0
	first := true
	for _, points := range grouped {
		if len(points) == 0 {
			continue
		}
		summary := PrejChainSummary{
			ChainSlug: points[len(points)-1].ChainSlug,
			ChainName: points[len(points)-1].ChainName,
			Points:    len(points),
			FirstOre:  points[0].PriceOre,
			MinOre:    points[0].PriceOre,
			MaxOre:    points[0].PriceOre,
		}
		total := 0
		for _, point := range points {
			total += point.PriceOre
			if point.PriceOre < summary.MinOre {
				summary.MinOre = point.PriceOre
			}
			if point.PriceOre > summary.MaxOre {
				summary.MaxOre = point.PriceOre
			}
		}
		summary.CurrentOre = points[len(points)-1].PriceOre
		summary.CurrentDKK = float64(summary.CurrentOre) / 100
		summary.AvgOre = total / len(points)
		if summary.MaxOre > 0 {
			summary.DropPct = 100 * float64(summary.MaxOre-summary.CurrentOre) / float64(summary.MaxOre)
		}
		summary.IsLowestEver = summary.CurrentOre <= summary.MinOre
		summaries = append(summaries, summary)
		if first || summary.CurrentOre < cheapest {
			cheapest = summary.CurrentOre
			first = false
		}
	}
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].CurrentOre < summaries[j].CurrentOre
	})
	for index := range summaries {
		summaries[index].IsCheapest = summaries[index].CurrentOre == cheapest
	}
	return summaries
}

// ComparePrejOffer compares a candidate Tjek/avis price against scraped
// current prices and full history. candidateDKK is the price to evaluate.
func ComparePrejOffer(product *PrejProduct, candidateDKK float64) PrejOfferVerdict {
	verdict := PrejOfferVerdict{
		CandidateDKK: candidateDKK,
		CandidateOre: dkkToOre(candidateDKK),
	}
	cheapest := 0
	first := true
	consider := func(ore int, chain string) {
		if first || ore < cheapest {
			cheapest = ore
			verdict.CheapestChain = chain
			first = false
		}
	}
	for _, price := range product.Prices {
		consider(price.PriceOre, price.ChainName)
	}
	for _, point := range product.History {
		if verdict.MinHistoryOre == 0 || point.PriceOre < verdict.MinHistoryOre {
			verdict.MinHistoryOre = point.PriceOre
		}
	}
	// History extremes also compete for the cheapest reference.
	for _, summary := range SummarizePrejHistory(product.History) {
		consider(summary.CurrentOre, summary.ChainName)
		if verdict.MinHistoryOre == 0 || summary.MinOre < verdict.MinHistoryOre {
			verdict.MinHistoryOre = summary.MinOre
		}
	}
	verdict.CheapestOre = cheapest
	if cheapest > 0 {
		verdict.PctAboveCheapest = 100 * float64(verdict.CandidateOre-cheapest) / float64(cheapest)
		verdict.IsCheapestNow = verdict.CandidateOre <= cheapest
	}
	if verdict.MinHistoryOre > 0 {
		verdict.PctAboveLowest = 100 * float64(verdict.CandidateOre-verdict.MinHistoryOre) / float64(verdict.MinHistoryOre)
		verdict.IsLowestEver = verdict.CandidateOre <= verdict.MinHistoryOre
	}
	// Good deal: at most 5% above the cheapest current price, or matching history low.
	verdict.IsGoodDeal = verdict.PctAboveCheapest <= 5
	return verdict
}

// CheapestPrejPrice returns the lowest current chain price, if any.
func CheapestPrejPrice(product *PrejProduct) (PrejChainPrice, bool) {
	if product == nil || len(product.Prices) == 0 {
		return PrejChainPrice{}, false
	}
	cheapest := product.Prices[0]
	for _, price := range product.Prices[1:] {
		if price.PriceOre < cheapest.PriceOre {
			cheapest = price
		}
	}
	return cheapest, true
}

func parseDanishPrice(raw string) (float64, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, false
	}
	// Keep digits, comma, dot, minus; Danish format uses comma decimals.
	var builder strings.Builder
	for _, r := range text {
		switch {
		case r >= '0' && r <= '9':
			builder.WriteRune(r)
		case r == ',' || r == '.':
			builder.WriteRune(r)
		case r == '-':
			builder.WriteRune(r)
		}
	}
	cleaned := builder.String()
	if cleaned == "" {
		return 0, false
	}
	// "4,00" -> "4.00"; "1.299,95" -> "1299.95".
	if strings.Contains(cleaned, ",") {
		cleaned = strings.ReplaceAll(cleaned, ".", "")
		cleaned = strings.ReplaceAll(cleaned, ",", ".")
	}
	parsed, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func findDanishPrices(text string) []float64 {
	fields := strings.Fields(text)
	prices := make([]float64, 0)
	for index, field := range fields {
		if !strings.Contains(field, "kr") {
			continue
		}
		// Price number is this token ("4,00") or the previous one.
		candidates := []string{strings.TrimSuffix(field, "kr"), ""}
		if index > 0 {
			candidates[1] = fields[index-1]
		}
		for _, candidate := range candidates {
			if parsed, ok := parseDanishPrice(candidate); ok && parsed > 0 {
				prices = append(prices, parsed)
				break
			}
		}
	}
	return prices
}

func isPriceToken(token string) bool {
	trimmed := strings.Trim(token, ",.–-")
	if trimmed == "" {
		return true
	}
	for _, r := range trimmed {
		if (r < '0' || r > '9') && r != ',' && r != '.' {
			return false
		}
	}
	return true
}

func dkkToOre(price float64) int {
	return int(price*100 + 0.5)
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func numberValue(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case int:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func slugifyChain(name string) string {
	slug := strings.ToLower(strings.TrimSpace(name))
	slug = strings.ReplaceAll(slug, " ", "")
	slug = strings.ReplaceAll(slug, "-", "")
	slug = strings.ReplaceAll(slug, "_", "")
	return slug
}

func containsFold(text, substr string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(substr))
}

func hasClass(node *nethtml.Node, class string) bool {
	for _, attr := range node.Attr {
		if !strings.EqualFold(attr.Key, "class") {
			continue
		}
		for _, field := range strings.Fields(attr.Val) {
			if field == class {
				return true
			}
		}
	}
	return false
}

func findPrejClass(root *nethtml.Node, class string) *nethtml.Node {
	return findNode(root, func(node *nethtml.Node) bool {
		return node.Type == nethtml.ElementNode && hasClass(node, class)
	})
}

func findNode(root *nethtml.Node, match func(*nethtml.Node) bool) *nethtml.Node {
	var found *nethtml.Node
	var walk func(*nethtml.Node)
	walk = func(node *nethtml.Node) {
		if found != nil {
			return
		}
		if match(node) {
			found = node
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return found
}

func collectNodes(root *nethtml.Node, match func(*nethtml.Node) bool) []*nethtml.Node {
	var matches []*nethtml.Node
	var walk func(*nethtml.Node)
	walk = func(node *nethtml.Node) {
		if match(node) {
			matches = append(matches, node)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return matches
}
