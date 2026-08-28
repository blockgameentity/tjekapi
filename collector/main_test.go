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

	if err := os.Remove(filepath.Join(imageDir, "offer.png")); err != nil {
		t.Fatal(err)
	}
	if publicationComplete(manifest, collectConfig{}, "pub-1") {
		t.Fatal("expected missing cropped image to make publication incomplete")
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
