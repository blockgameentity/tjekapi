package main

import (
	"os"
	"path/filepath"
	"testing"

	"tjekapi"
)

func TestPublicationCompleteRequiresDataPDFAndCroppedPNGs(t *testing.T) {
	publicationDir := t.TempDir()
	dataDir := filepath.Join(publicationDir, "data")
	imageDir := filepath.Join(publicationDir, "images")

	for _, path := range []string{
		filepath.Join(dataDir, "publication.json"),
		filepath.Join(dataDir, "hotspots.json"),
		filepath.Join(dataDir, "offer_details.json"),
		filepath.Join(dataDir, "offers.json"),
		filepath.Join(dataDir, "manifest.json"),
		filepath.Join(imageDir, "offer.png"),
		filepath.Join(publicationDir, "catalog.pdf"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	manifest := CollectedPublication{
		PublicationID: "pub-1",
		Directory:     publicationDir,
		PDFPath:       filepath.Join(publicationDir, "catalog.pdf"),
		OfferCount:    1,
		Offers: []CollectedOffer{
			{ImagePath: filepath.Join(imageDir, "offer.png")},
		},
	}

	if !publicationComplete(manifest, collectConfig{}, "pub-1") {
		t.Fatal("expected complete publication to be reusable")
	}
	if publicationComplete(manifest, collectConfig{EnableOCR: true}, "pub-1") {
		t.Fatal("expected an OCR-enabled run to refresh a manifest produced without OCR")
	}
	manifest.OCRBackend = ocrBackendPaddleOCR
	if !publicationComplete(manifest, collectConfig{EnableOCR: true}, "pub-1") {
		t.Fatal("expected PaddleOCR manifest to be reusable")
	}

	if err := os.Remove(filepath.Join(imageDir, "offer.png")); err != nil {
		t.Fatal(err)
	}
	if publicationComplete(manifest, collectConfig{}, "pub-1") {
		t.Fatal("expected missing cropped image to make publication incomplete")
	}
}

func TestCollectedOffersPreservePaddleOCREnrichment(t *testing.T) {
	unitPrice := 95.0 / 18.0
	hotspots := []tjekapi.Hotspot{{
		OfferID:   "offer-1",
		OfferName: "Carlsberg DKK 95",
	}}
	deals := []tjekapi.Deal{{
		ImagePath:    "offer.png",
		UnitPrice:    &unitPrice,
		PackQuantity: 18,
		PackVolumeCL: 33,
	}}

	offers := collectedOffers(hotspots, nil, deals, tjekapi.Business{}, false)
	if len(offers) != 1 {
		t.Fatalf("collected offers = %d, want 1", len(offers))
	}
	if offers[0].UnitPrice == nil || *offers[0].UnitPrice != unitPrice {
		t.Fatalf("UnitPrice = %v, want %.6f", offers[0].UnitPrice, unitPrice)
	}
	if offers[0].PackQuantity != 18 {
		t.Fatalf("PackQuantity = %d, want 18", offers[0].PackQuantity)
	}
	if offers[0].PackVolumeCL != 33 {
		t.Fatalf("PackVolumeCL = %d, want 33", offers[0].PackVolumeCL)
	}
}

func TestPublicationCompleteCanSkipLargeArtifacts(t *testing.T) {
	publicationDir := t.TempDir()
	dataDir := filepath.Join(publicationDir, "data")
	for _, name := range []string{"publication.json", "hotspots.json", "offer_details.json", "offers.json", "manifest.json"} {
		path := filepath.Join(dataDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	manifest := CollectedPublication{
		PublicationID: "pub-1",
		Directory:     publicationDir,
		OfferCount:    1,
		Offers:        []CollectedOffer{{ImagePath: filepath.Join(publicationDir, "images", "missing.png")}},
	}

	config := collectConfig{SkipPDF: true, SkipImages: true}
	if !publicationComplete(manifest, config, "pub-1") {
		t.Fatal("expected data-only collection to be complete without PDF or images")
	}
}

func TestPublicationCompleteAcceptsPagedWithoutPDF(t *testing.T) {
	publicationDir := t.TempDir()
	dataDir := filepath.Join(publicationDir, "data")
	imageDir := filepath.Join(publicationDir, "images")
	pagesDir := filepath.Join(publicationDir, "pages")
	for _, path := range []string{
		filepath.Join(dataDir, "publication.json"),
		filepath.Join(dataDir, "hotspots.json"),
		filepath.Join(dataDir, "offer_details.json"),
		filepath.Join(dataDir, "offers.json"),
		filepath.Join(dataDir, "manifest.json"),
		filepath.Join(dataDir, "pages.json"),
		filepath.Join(pagesDir, "page-001.webp"),
		filepath.Join(imageDir, "offer.png"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	manifest := CollectedPublication{
		PublicationID: "kac7DDUo",
		Directory:     publicationDir,
		Source:        sourcePaged,
		PageImages:    []string{filepath.Join(pagesDir, "page-001.webp")},
		OfferCount:    1,
		Offers: []CollectedOffer{
			{ImagePath: filepath.Join(imageDir, "offer.png")},
		},
	}

	if !publicationComplete(manifest, collectConfig{}, "kac7DDUo") {
		t.Fatal("expected paged publication to be complete without a PDF")
	}

	manifest.PageImages = nil
	if publicationComplete(manifest, collectConfig{}, "kac7DDUo") {
		t.Fatal("expected paged publication without page images to be incomplete")
	}
}

func TestPublicationCompleteAcceptsIncitoWithoutPDF(t *testing.T) {
	publicationDir := t.TempDir()
	dataDir := filepath.Join(publicationDir, "data")
	imageDir := filepath.Join(publicationDir, "images")
	for _, path := range []string{
		filepath.Join(dataDir, "publication.json"),
		filepath.Join(dataDir, "hotspots.json"),
		filepath.Join(dataDir, "offer_details.json"),
		filepath.Join(dataDir, "offers.json"),
		filepath.Join(dataDir, "manifest.json"),
		filepath.Join(dataDir, "incito.json"),
		filepath.Join(imageDir, "offer.jpg"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	manifest := CollectedPublication{
		PublicationID: "pub-1",
		Directory:     publicationDir,
		Source:        sourceIncito,
		OfferCount:    1,
		Offers: []CollectedOffer{
			{
				Details:   &tjekapi.OfferDetails{Image: "https://example.com/image.jpg"},
				ImagePath: filepath.Join(imageDir, "offer.jpg"),
			},
		},
	}

	if !publicationComplete(manifest, collectConfig{}, "pub-1") {
		t.Fatal("expected incito publication to be complete without a PDF")
	}
}
