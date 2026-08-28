package tjekapi

import (
	"testing"
)

var testKeywords = []string{"chips", "pepsi", "fanta"}

func TestParseOfferNameExtractsCleanNamePriceAndAppFlag(t *testing.T) {
	parsed := ParseOfferName("Heineken, DKK 95, App-pris")

	if parsed.CleanName != "Heineken" {
		t.Fatalf("CleanName = %q, want %q", parsed.CleanName, "Heineken")
	}
	if parsed.Price == nil || *parsed.Price != 95 {
		t.Fatalf("Price = %v, want 95", parsed.Price)
	}
	if !parsed.IsAppPrice {
		t.Fatal("IsAppPrice = false, want true")
	}
}

func TestParseOfferNameHandlesMissingPrice(t *testing.T) {
	parsed := ParseOfferName("Mystery Product")

	if parsed.CleanName != "Mystery Product" {
		t.Fatalf("CleanName = %q, want %q", parsed.CleanName, "Mystery Product")
	}
	if parsed.Price != nil {
		t.Fatalf("Price = %v, want nil", *parsed.Price)
	}
	if parsed.IsAppPrice {
		t.Fatal("IsAppPrice = true, want false")
	}
}

func TestFilterHotspotsByKeywordsKeepsKeywordMatches(t *testing.T) {
	hotspots := []Hotspot{
		{OfferName: "Kims Chips, DKK 18", OfferID: "1", X1: ptr(1.0), Y1: ptr(2.0), X2: ptr(3.0), Y2: ptr(4.0)},
		{OfferName: "Rugbroed, DKK 12", OfferID: "2", X1: ptr(1.0), Y1: ptr(2.0), X2: ptr(3.0), Y2: ptr(4.0)},
	}

	deals := FilterHotspotsByKeywords(hotspots, testKeywords, discardLogger())

	if len(deals) != 1 {
		t.Fatalf("len(deals) = %d, want 1", len(deals))
	}
	if deals[0].CleanName != "Kims Chips" {
		t.Fatalf("CleanName = %q, want %q", deals[0].CleanName, "Kims Chips")
	}
	if deals[0].Price == nil || *deals[0].Price != 18 {
		t.Fatalf("Price = %v, want 18", deals[0].Price)
	}
}

func TestExtractPackSizeFromOCRTextFindsQuantityAndCentiliters(t *testing.T) {
	quantity, volumeCL, ok := ExtractPackSizeFromOCRText("\nCarlsberg\n18 x 33 cl\nPant\n")

	if !ok {
		t.Fatal("ExtractPackSizeFromOCRText() ok = false, want true")
	}
	if quantity != 18 {
		t.Fatalf("quantity = %d, want 18", quantity)
	}
	if volumeCL != 33 {
		t.Fatalf("volumeCL = %d, want 33", volumeCL)
	}
}

func TestExtractPackSizeFromOCRTextNormalizesCaseSpacesAndTimesSign(t *testing.T) {
	quantity, volumeCL, ok := ExtractPackSizeFromOCRText("  6 \u00d7 25 CL  ")

	if !ok {
		t.Fatal("ExtractPackSizeFromOCRText() ok = false, want true")
	}
	if quantity != 6 || volumeCL != 25 {
		t.Fatalf("pack size = %dx%dcl, want 6x25cl", quantity, volumeCL)
	}
}

func TestExtractPackSizeFromOCRTextIgnoresSingleItems(t *testing.T) {
	if _, _, ok := ExtractPackSizeFromOCRText("1 x 50 cl"); ok {
		t.Fatal("ExtractPackSizeFromOCRText() ok = true, want false")
	}
}

func TestGroupAndDeduplicateOffersPrefersGroupOffers(t *testing.T) {
	deals := []Deal{
		testDeal("Pepsi", "Pepsi, DKK 10"),
		testDeal("Pepsi", "Pepsi eller Fanta, DKK 10"),
	}

	deduped := GroupAndDeduplicateOffers(deals, discardLogger())

	if len(deduped) != 1 {
		t.Fatalf("len(deduped) = %d, want 1", len(deduped))
	}
	if deduped[0].OfferName != "Pepsi eller Fanta, DKK 10" {
		t.Fatalf("OfferName = %q, want group offer", deduped[0].OfferName)
	}
}

func testDeal(cleanName, offerName string) Deal {
	return Deal{
		OfferName:        offerName,
		CleanName:        cleanName,
		Price:            ptr(10.0),
		MatchingKeywords: []string{"pepsi"},
		OfferID:          "id",
		X1:               ptr(0.0),
		Y1:               ptr(0.0),
		X2:               ptr(10.0),
		Y2:               ptr(10.0),
	}
}

func ptr(value float64) *float64 {
	return &value
}
