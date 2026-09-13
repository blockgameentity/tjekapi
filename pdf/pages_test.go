package pdf

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"tjekapi"
)

func TestProcessDealImagesFromPagesCropsPercentageBox(t *testing.T) {
	tempDir := t.TempDir()
	pagePath := filepath.Join(tempDir, "page-001.png")
	if err := writeSolidPNG(pagePath, 100, 100); err != nil {
		t.Fatalf("write page image: %v", err)
	}

	x1, y1, x2, y2 := 10.0, 10.0, 60.0, 60.0
	price := 12.0
	deals := []tjekapi.Deal{{
		OfferName:  "Test offer",
		CleanName:  "test_offer",
		Price:      &price,
		OfferID:    "offer-1",
		X1:         &x1,
		Y1:         &y1,
		X2:         &x2,
		Y2:         &y2,
		PageNumber: 0,
	}}

	processor := NewProcessor()
	got := processor.ProcessDealImagesFromPages([]string{pagePath}, deals, filepath.Join(tempDir, "cropped"))
	if len(got) != 1 {
		t.Fatalf("len(deals) = %d, want 1", len(got))
	}
	if got[0].ImagePath == "" {
		t.Fatal("ImagePath = empty, want cropped PNG path")
	}
	cropped, err := decodeImageFile(got[0].ImagePath)
	if err != nil {
		t.Fatalf("decode cropped image: %v", err)
	}
	if cropped.Bounds().Dx() != 50 || cropped.Bounds().Dy() != 50 {
		t.Fatalf("cropped size = %dx%d, want 50x50", cropped.Bounds().Dx(), cropped.Bounds().Dy())
	}
}

func TestProcessDealImagesFromPagesSkipsMissingPage(t *testing.T) {
	processor := NewProcessor()
	price := 9.0
	x1, y1, x2, y2 := 0.0, 0.0, 10.0, 10.0
	deals := []tjekapi.Deal{{
		OfferName:  "Missing page",
		CleanName:  "missing",
		Price:      &price,
		X1:         &x1,
		Y1:         &y1,
		X2:         &x2,
		Y2:         &y2,
		PageNumber: 3,
	}}

	got := processor.ProcessDealImagesFromPages([]string{"only-page-0.png"}, deals, t.TempDir())
	if got[0].ImagePath != "" {
		t.Fatalf("ImagePath = %q, want empty for missing page", got[0].ImagePath)
	}
}

func TestPageImageExtensionPrefersContentType(t *testing.T) {
	if got := pageImageExtension("https://example.com/p-1.webp?w=700", "image/webp"); got != ".webp" {
		t.Fatalf("extension = %q, want .webp", got)
	}
	if got := pageImageExtension("https://example.com/image", "image/png"); got != ".png" {
		t.Fatalf("extension = %q, want .png", got)
	}
}

func writeSolidPNG(path string, width, height int) error {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 50, B: 50, A: 255})
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(file, img); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
