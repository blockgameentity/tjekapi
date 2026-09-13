package tjekapi

import (
	"context"
	stdhtml "html"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseDanishPrice(t *testing.T) {
	tests := map[string]float64{
		"4,00 kr":    4.00,
		"12,12 kr/l": 12.12,
		"7.25":       7.25,
		"1.299,95":   1299.95,
		"8,95 kr":    8.95,
	}
	for raw, want := range tests {
		got, ok := parseDanishPrice(raw)
		if !ok {
			t.Fatalf("parseDanishPrice(%q) not ok", raw)
		}
		if got != want {
			t.Fatalf("parseDanishPrice(%q) = %v, want %v", raw, got, want)
		}
	}
	if _, ok := parseDanishPrice(""); ok {
		t.Fatal("parseDanishPrice(\"\") should fail")
	}
}

func TestAstroReviveDecodesHistoryTuple(t *testing.T) {
	tuple := []any{
		float64(1),
		[]any{
			[]any{float64(0), map[string]any{
				"chain_slug": []any{float64(0), "rema1000"},
				"price":      []any{float64(0), float64(400)},
				"date":       []any{float64(0), "2026-09-13"},
			}},
		},
	}
	revived, ok := astroRevive(tuple).([]any)
	if !ok || len(revived) != 1 {
		t.Fatalf("astroRevive() = %#v, want 1 item", astroRevive(tuple))
	}
	item, ok := revived[0].(map[string]any)
	if !ok || item["chain_slug"] != "rema1000" || item["price"] != float64(400) {
		t.Fatalf("revived item = %#v", revived[0])
	}
}

func TestParsePrejProductPageScrapesPricesAndHistory(t *testing.T) {
	props := `{"history":[1,[[0,{"chain_slug":[0,"rema1000"],"chain_name":[0,"Rema 1000"],"store_name":[0,null],"price":[0,400],"unit_price":[0,null],"date":[0,"2026-09-13"]}],[0,{"chain_slug":[0,"netto"],"chain_name":[0,"Netto"],"store_name":[0,null],"price":[0,725],"unit_price":[0,null],"date":[0,"2026-09-13"]}]]]}`

	document := `<html><head><script type="application/ld+json">` +
		`{"@context":"https://schema.org","@graph":[{"@type":"Product","name":"Tuborg Grøn",` +
		`"brand":{"@type":"Brand","name":"Tuborg"},"gtin":"5740600994365","category":"Drikkevarer"}]}` +
		`</script></head><body>` +
		`<h1 class="product-title">Tuborg Grøn</h1>` +
		`<ul class="price-list">` +
		`<li class="price-row cheapest"><a href="/butik/rema1000" class="chain-name">Rema 1000</a>` +
		`<span class="offer-ends-badge">Tilbud slutter d. 18. september</span>` +
		`<span class="row-price">4,00 kr</span>` +
		`<span class="row-unit-pill">330 ml</span><span class="last-seen">Sidst set i dag</span></li>` +
		`<li class="price-row"><a href="/butik/netto" class="chain-name">Netto</a>` +
		`<span class="row-price">7,25 kr</span></li>` +
		`</ul>` +
		`<astro-island component-url="/_astro/PriceChart.abc.js" props="` + stdhtml.EscapeString(props) + `"></astro-island>` +
		`</body></html>`

	product, err := ParsePrejProductPage(document, "https://prej.dk/produkt/tuborg-groen-305")
	if err != nil {
		t.Fatalf("ParsePrejProductPage() error = %v", err)
	}
	if product.Name != "Tuborg Grøn" {
		t.Fatalf("Name = %q", product.Name)
	}
	if product.ID != 305 {
		t.Fatalf("ID = %d, want 305", product.ID)
	}
	if product.GTIN != "5740600994365" {
		t.Fatalf("GTIN = %q", product.GTIN)
	}
	if len(product.Prices) != 2 {
		t.Fatalf("len(Prices) = %d, want 2", len(product.Prices))
	}
	if product.Prices[0].ChainSlug != "rema1000" || product.Prices[0].PriceOre != 400 {
		t.Fatalf("Prices[0] = %+v", product.Prices[0])
	}
	if !product.Prices[0].IsOffer || product.Prices[0].OfferEndsText == "" {
		t.Fatalf("Prices[0] offer not detected: %+v", product.Prices[0])
	}
	if len(product.History) != 2 {
		t.Fatalf("len(History) = %d, want 2", len(product.History))
	}
	foundRema := false
	for _, point := range product.History {
		if point.ChainSlug == "rema1000" && point.PriceDKK == 4.00 && point.Date == "2026-09-13" {
			foundRema = true
		}
	}
	if !foundRema {
		t.Fatalf("History missing rema1000 4.00 point: %+v", product.History)
	}
}

func TestParsePrejSearchExtractsProductCards(t *testing.T) {
	document := `<html><body><div class="product-grid">` +
		`<a href="/produkt/tuborg-groen-tuborg-pilsner-305" class="product-card">` +
		`<div class="chain-logos">` +
		`<img src="https://prej.dk/logos/rema1000.webp" alt="Rema 1000" class="chain-logo">` +
		`<img src="https://prej.dk/logos/netto.webp" alt="Netto" class="chain-logo">` +
		`<span class="chain-extra">+4</span></div>` +
		`<span class="offer-badge">Tilbud</span>` +
		`<span class="product-name">Tuborg Grøn Tuborg Pilsner</span>` +
		`<span class="price-min">4,00 kr</span><span class="price-max">– 8,95 kr</span></a>` +
		`<a href="/produkt/tuborg-groen-tuborg-pilsner-305">duplicate</a>` +
		`</div></body></html>`
	results, err := ParsePrejSearch(document)
	if err != nil {
		t.Fatalf("ParsePrejSearch() error = %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("len(results) = %d, want 1 deduplicated", len(results))
	}
	if results[0].ID != 305 || !results[0].OnOffer || results[0].ChainCount != 6 {
		t.Fatalf("result = %+v, want id 305, offer, 6 chains (2 logos +4)", results[0])
	}
	if results[0].MinPriceDKK != 4.00 || results[0].MaxPriceDKK != 8.95 {
		t.Fatalf("prices = %v/%v, want 4.00/8.95", results[0].MinPriceDKK, results[0].MaxPriceDKK)
	}
}

func TestSummarizeAndComparePrejHistory(t *testing.T) {
	product := &PrejProduct{
		Prices: []PrejChainPrice{
			{ChainSlug: "rema1000", ChainName: "Rema 1000", PriceOre: 400, PriceDKK: 4.00},
			{ChainSlug: "netto", ChainName: "Netto", PriceOre: 725, PriceDKK: 7.25},
		},
		History: []PrejHistoryPoint{
			{ChainSlug: "rema1000", ChainName: "Rema 1000", PriceOre: 725, PriceDKK: 7.25, Date: "2026-09-12"},
			{ChainSlug: "rema1000", ChainName: "Rema 1000", PriceOre: 400, PriceDKK: 4.00, Date: "2026-09-13"},
			{ChainSlug: "netto", ChainName: "Netto", PriceOre: 725, PriceDKK: 7.25, Date: "2026-09-13"},
		},
	}
	summaries := SummarizePrejHistory(product.History)
	if len(summaries) != 2 {
		t.Fatalf("len(summaries) = %d", len(summaries))
	}
	if summaries[0].ChainSlug != "rema1000" || !summaries[0].IsCheapest || !summaries[0].IsLowestEver {
		t.Fatalf("summaries[0] = %+v", summaries[0])
	}

	verdict := ComparePrejOffer(product, 4.00)
	if !verdict.IsCheapestNow || !verdict.IsLowestEver || !verdict.IsGoodDeal {
		t.Fatalf("verdict for 4.00 = %+v, want cheapest/lowest/good", verdict)
	}
	expensive := ComparePrejOffer(product, 8.95)
	if expensive.IsGoodDeal || expensive.IsCheapestNow {
		t.Fatalf("verdict for 8.95 = %+v, want not good", expensive)
	}
	if !strings.Contains(expensive.CheapestChain, "Rema") {
		t.Fatalf("cheapest chain = %q", expensive.CheapestChain)
	}
}

func TestPrejURLs(t *testing.T) {
	if got := PrejProductURL("", "tuborg-groen", 305); got != "https://prej.dk/produkt/tuborg-groen-305" {
		t.Fatalf("PrejProductURL() = %q", got)
	}
	if got := PrejSearchURL("", "tuborg pilsner"); !strings.Contains(got, "q=tuborg") {
		t.Fatalf("PrejSearchURL() = %q", got)
	}
}

// livePrejEnabled reports whether live prej.dk integration tests should run.
// Set PREJ_LIVE=1 to hit the real site; default `go test` stays offline.
func livePrejEnabled() bool {
	return os.Getenv("PREJ_LIVE") == "1"
}

func TestLivePrejSearch(t *testing.T) {
	if !livePrejEnabled() {
		t.Skip("set PREJ_LIVE=1 to run live prej.dk search test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	results, err := NewClient().FetchPrejSearch(ctx, "tuborg")
	if err != nil {
		t.Fatalf("FetchPrejSearch(live) error = %v", err)
	}
	if len(results) == 0 {
		t.Fatal("FetchPrejSearch(live) returned no results")
	}
	for i, r := range results[:min(3, len(results))] {
		t.Logf("result %d: id=%d name=%q min=%.2f max=%.2f chains=%d offer=%v url=%s",
			i, r.ID, r.Name, r.MinPriceDKK, r.MaxPriceDKK, r.ChainCount, r.OnOffer, r.URL)
		if r.URL == "" || r.Name == "" {
			t.Fatalf("result %d has empty URL/name: %+v", i, r)
		}
		if r.MinPriceDKK <= 0 || r.MaxPriceDKK < r.MinPriceDKK {
			t.Fatalf("result %d has bad price range: %+v", i, r)
		}
		if r.ChainCount <= 0 {
			t.Fatalf("result %d has no chain count (logo parsing broken?): %+v", i, r)
		}
	}
}

func TestLivePrejProduct(t *testing.T) {
	if !livePrejEnabled() {
		t.Skip("set PREJ_LIVE=1 to run live prej.dk product test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	const productURL = "https://prej.dk/produkt/tuborg-groen-tuborg-pilsner-305"
	product, err := NewClient().FetchPrejProduct(ctx, productURL)
	if err != nil {
		t.Fatalf("FetchPrejProduct(live) error = %v", err)
	}
	if product.Name == "" {
		t.Fatal("live product has empty name")
	}
	if len(product.Prices) == 0 {
		t.Fatal("live product has no current prices")
	}
	if len(product.History) == 0 {
		t.Fatal("live product has no price history (PriceChart island missing?)")
	}
	t.Logf("product: %q brand=%q gtin=%s prices=%d history=%d",
		product.Name, product.Brand, product.GTIN, len(product.Prices), len(product.History))
	for _, p := range product.Prices {
		t.Logf("price: %-12s %.2f kr (offer=%v %q)", p.ChainName, p.PriceDKK, p.IsOffer, p.OfferEndsText)
	}
	summaries := SummarizePrejHistory(product.History)
	if len(summaries) == 0 {
		t.Fatal("SummarizePrejHistory(live) returned nothing")
	}
	t.Logf("cheapest: %s at %.2f kr", summaries[0].ChainName, summaries[0].CurrentDKK)
	if cheapest, ok := CheapestPrejPrice(product); ok {
		verdict := ComparePrejOffer(product, cheapest.PriceDKK)
		t.Logf("verdict at %.2f kr: good=%v cheapestNow=%v lowestEver=%v aboveLowest=%.1f%%",
			cheapest.PriceDKK, verdict.IsGoodDeal, verdict.IsCheapestNow,
			verdict.IsLowestEver, verdict.PctAboveLowest)
		if !verdict.IsGoodDeal {
			t.Fatalf("cheapest current price should be a good deal: %+v", verdict)
		}
	}
}
