package pdf

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"tjekapi"
)

func cropRectangle(width, height int, x1, y1, x2, y2 float64) image.Rectangle {
	left := clampInt(int(math.Round((x1/100)*float64(width))), 0, width-1)
	top := clampInt(int(math.Round((y1/100)*float64(height))), 0, height-1)
	right := clampInt(int(math.Round((x2/100)*float64(width))), left+1, width)
	bottom := clampInt(int(math.Round((y2/100)*float64(height))), top+1, height)
	return image.Rect(left, top, right, bottom)
}

func clampInt(value, minValue, maxValue int) int {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

func requireCoordinate(value *float64, name string, deal tjekapi.Deal) (float64, error) {
	if value == nil {
		return 0, fmt.Errorf("missing %s coordinate for %s", name, deal.CleanName)
	}
	return *value, nil
}

func safeImageName(name string) string {
	name = strings.TrimSpace(name)
	name = invalidImageNameChars.ReplaceAllString(name, "_")
	name = strings.Trim(name, "._-")
	if name == "" {
		return "offer"
	}
	if len(name) > 160 {
		name = name[:160]
	}
	return name
}

var invalidImageNameChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1F]+|\s+`)

func cachedImageExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func replaceFile(tempPath, outputPath string) error {
	if err := os.Rename(tempPath, outputPath); err == nil {
		return nil
	}
	if !pathExists(outputPath) {
		return os.Rename(tempPath, outputPath)
	}
	if err := os.Remove(outputPath); err != nil {
		return err
	}
	return os.Rename(tempPath, outputPath)
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func ocrImagePath(imagePath string) string {
	extension := filepath.Ext(imagePath)
	if extension == "" {
		return imagePath + ".ocr.png"
	}
	return strings.TrimSuffix(imagePath, extension) + ".ocr.png"
}

func saveBlackAndWhitePNG(inputPath, outputPath string) error {
	input, err := os.Open(inputPath)
	if err != nil {
		return err
	}
	defer input.Close()

	source, _, err := image.Decode(input)
	if err != nil {
		return err
	}

	bounds := source.Bounds()
	converted := image.NewRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			converted.Set(x, y, thresholdColor(source.At(x, y)))
		}
	}

	if dir := filepath.Dir(outputPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	tempPath := outputPath + ".tmp"
	output, err := os.Create(tempPath)
	if err != nil {
		return err
	}
	if err := png.Encode(output, converted); err != nil {
		output.Close()
		os.Remove(tempPath)
		return err
	}
	if err := output.Close(); err != nil {
		os.Remove(tempPath)
		return err
	}
	if err := replaceFile(tempPath, outputPath); err != nil {
		os.Remove(tempPath)
		return err
	}
	return nil
}

func thresholdColor(value color.Color) color.Color {
	r, g, b, a := value.RGBA()
	if a < 0x8000 {
		return color.White
	}

	luminance := (299*r + 587*g + 114*b) / 1000
	if luminance >= 0x8000 {
		return color.White
	}
	return color.Black
}

func validatePDF(path string) error {
	magic := make([]byte, 4)
	check, err := os.Open(path)
	if err != nil {
		return err
	}
	n, readErr := io.ReadFull(check, magic)
	closeErr := check.Close()
	if readErr != nil || closeErr != nil || n != 4 || string(magic) != "%PDF" {
		if readErr != nil {
			return fmt.Errorf("downloaded file is not a valid PDF: %w", readErr)
		}
		if closeErr != nil {
			return closeErr
		}
		return fmt.Errorf("downloaded file is not a valid PDF: magic bytes %v", magic)
	}
	return nil
}
