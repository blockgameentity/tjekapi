package tjekapi

import "testing"

func TestParseIncitoPublicationExtractsOffers(t *testing.T) {
	input := []byte(`{
		"id":"incito-doc",
		"version":"1.0.0",
		"locale":"da_DK",
		"root_view":{
			"child_views":[{
				"tjek.offer.v1":{
					"title":"Clinique Body Lotion",
					"description":"400 ml 362,38/l",
					"products":[{
						"id":"909996",
						"title":"Deep Comfort Body Lotion",
						"description":"Jumbo Body Lotion 400 ml",
						"image":"https://example.com/image.jpg",
						"price":144.95,
						"link":"https://example.com/product"
					}],
					"labels":[],
					"link":"https://example.com/offer"
				}
			}]
		}
	}`)

	publication, err := ParseIncitoPublication(input)
	if err != nil {
		t.Fatalf("ParseIncitoPublication() error = %v", err)
	}
	if publication.ID != "incito-doc" {
		t.Fatalf("ID = %q, want incito-doc", publication.ID)
	}
	if len(publication.Offers) != 1 {
		t.Fatalf("len(Offers) = %d, want 1", len(publication.Offers))
	}

	hotspots := IncitoOffersToHotspots(publication.Offers)
	if len(hotspots) != 1 {
		t.Fatalf("len(hotspots) = %d, want 1", len(hotspots))
	}
	if hotspots[0].OfferID != "909996" {
		t.Fatalf("OfferID = %q, want 909996", hotspots[0].OfferID)
	}
	if hotspots[0].OfferName != "Deep Comfort Body Lotion, DKK 144.95" {
		t.Fatalf("OfferName = %q", hotspots[0].OfferName)
	}

	details := IncitoOffersToOfferDetails(
		publication.Offers,
		Business{PublicID: "a5aaT", Name: "Matas"},
		Publication{ID: "fNO3sQrs", Thumb: "cover.jpg"},
	)
	offer := details["909996"]
	if offer.Name != "Deep Comfort Body Lotion" {
		t.Fatalf("offer.Name = %q", offer.Name)
	}
	if offer.Price == nil || *offer.Price != 144.95 {
		t.Fatalf("offer.Price = %v, want 144.95", offer.Price)
	}
	if offer.UnitPrice == nil || *offer.UnitPrice != 362.38 {
		t.Fatalf("offer.UnitPrice = %v, want 362.38", offer.UnitPrice)
	}
	if offer.UnitSymbol != "l" {
		t.Fatalf("offer.UnitSymbol = %q, want l", offer.UnitSymbol)
	}
	if offer.Image == "" || offer.ImageLarge == "" {
		t.Fatal("expected image URLs")
	}
}

func TestParseIncitoPublicationExtractsSectionRequests(t *testing.T) {
	input := []byte(`{
		"id":"AEbshK0Y",
		"version":"1.0.0",
		"table_of_contents":[{"title":"Alanya","view_id":"94W9ITPo"}],
		"root_view":{
			"child_views":[{
				"view_name":"IncitoEmbedView",
				"src":"https://squid-api.tjek.com/v4/rpc/generate_incito_from_publication_section",
				"method":"post",
				"body":"{\"id\":\"AEbshK0Y\",\"section_id\":\"94W9ITPo\",\"page_number\":4,\"page_count\":16,\"design_id\":\"ghAk9vUd\",\"offer_ids\":[\"offer-blue-wave-hotel\",\"offer-sealine-hotel\"],\"a_offer_ids\":[],\"pixel_ratio\":1,\"scale\":0.6,\"modest_branding\":false}"
			}]
		}
	}`)

	publication, err := ParseIncitoPublication(input)
	if err != nil {
		t.Fatalf("ParseIncitoPublication() error = %v", err)
	}
	if len(publication.SectionRequests) != 1 {
		t.Fatalf("len(SectionRequests) = %d, want 1", len(publication.SectionRequests))
	}
	request := publication.SectionRequests[0]
	if request.SectionID != "94W9ITPo" || request.Title != "Alanya" || request.PageNumber != 4 {
		t.Fatalf("request = %+v", request)
	}
	if len(request.OfferIDs) != 2 || request.OfferIDs[0] != "offer-blue-wave-hotel" {
		t.Fatalf("OfferIDs = %v", request.OfferIDs)
	}
}

func TestParseIncitoSectionSynthesizesOffers(t *testing.T) {
	request := IncitoSectionRequest{
		SectionID:  "94W9ITPo",
		Title:      "Alanya",
		PageNumber: 4,
		PageCount:  16,
		DesignID:   "ghAk9vUd",
		OfferIDs:   []string{"offer-blue-wave-hotel"},
	}
	input := []byte(`{
		"view_name":"HTMLView",
		"layout_width":600,
		"layout_height":1000,
		"child_views":[{
			"view_name":"HTMLView",
			"layout_width":600,
			"layout_height":300,
			"background_image":"https://example.com/hotel.jpg"
		},{
			"view_name":"TextView",
			"text":"2 voksne + 2 børn fra 14 000 :-"
		}]
	}`)

	section, err := ParseIncitoSection(input, request)
	if err != nil {
		t.Fatalf("ParseIncitoSection() error = %v", err)
	}
	offers := IncitoSectionsToOffers([]IncitoSection{section})
	if len(offers) != 1 {
		t.Fatalf("len(offers) = %d, want 1", len(offers))
	}
	hotspots := IncitoOffersToHotspots(offers)
	if hotspots[0].OfferID != "offer-blue-wave-hotel" {
		t.Fatalf("OfferID = %q", hotspots[0].OfferID)
	}
	if hotspots[0].PageNumber != 3 {
		t.Fatalf("PageNumber = %d, want 3", hotspots[0].PageNumber)
	}
	details := IncitoOffersToOfferDetails(offers, Business{}, Publication{ID: "AEbshK0Y"})
	offer := details["offer-blue-wave-hotel"]
	if offer.Name != "Blue Wave Hotel" {
		t.Fatalf("offer.Name = %q, want Blue Wave Hotel", offer.Name)
	}
	if offer.Price == nil || *offer.Price != 14000 {
		t.Fatalf("offer.Price = %v, want 14000", offer.Price)
	}
	if offer.Image != "https://example.com/hotel.jpg" {
		t.Fatalf("offer.Image = %q", offer.Image)
	}
}
