package pdf

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"tjekapi"
)

func TestCropRectangleMatchesPercentageCoordinates(t *testing.T) {
	got := cropRectangle(1000, 2000, 10, 20, 30, 45)

	if got.Min.X != 100 || got.Min.Y != 400 || got.Dx() != 200 || got.Dy() != 500 {
		t.Fatalf("cropRectangle = %+v, want left=100 top=400 width=200 height=500", got)
	}
}

func TestAddOCRUnitPriceUsesPackQuantityFromBlackAndWhiteImage(t *testing.T) {
	tempDir := t.TempDir()
	imagePath := filepath.Join(tempDir, "deal.png")
	if err := writeTestPNG(imagePath); err != nil {
		t.Fatalf("write test image: %v", err)
	}

	price := 95.0
	deal := tjekapi.Deal{
		CleanName: "Carlsberg",
		Price:     &price,
		ImagePath: imagePath,
	}
	processor := NewProcessor(WithOCRReader(fakeOCRReader{text: "\n18 x 33 cl\n"}))

	processor.addOCRUnitPrice(&deal)

	if deal.UnitPrice == nil {
		t.Fatal("UnitPrice = nil, want value")
	}
	if math.Abs(*deal.UnitPrice-(95.0/18.0)) > 0.001 {
		t.Fatalf("UnitPrice = %.3f, want %.3f", *deal.UnitPrice, 95.0/18.0)
	}
	if deal.PackQuantity != 18 {
		t.Fatalf("PackQuantity = %d, want 18", deal.PackQuantity)
	}
	if deal.PackVolumeCL != 33 {
		t.Fatalf("PackVolumeCL = %d, want 33", deal.PackVolumeCL)
	}
	if _, err := os.Stat(ocrImagePath(imagePath)); err != nil {
		t.Fatalf("OCR image was not created: %v", err)
	}
}

type fakeOCRReader struct {
	text string
}

func (reader fakeOCRReader) Text(string) (string, error) {
	return reader.text, nil
}

func writeTestPNG(path string) error {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.White)
	img.Set(1, 0, color.Black)
	img.Set(0, 1, color.RGBA{R: 200, G: 200, B: 200, A: 255})
	img.Set(1, 1, color.RGBA{R: 20, G: 20, B: 20, A: 255})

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
