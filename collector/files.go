package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"tjekapi"
)

func ensurePublicationDirs(dataDir, imageDir string) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	return os.MkdirAll(imageDir, 0o755)
}

func mergeBusiness(details, fallback tjekapi.Business) tjekapi.Business {
	if details.PublicID != "" || details.Name != "" {
		return details
	}
	return fallback
}

func fallbackName(name, fallback string) string {
	if strings.TrimSpace(name) != "" {
		return name
	}
	return fallback
}

func imageName(name, offerID string) string {
	name = fallbackName(name, "offer")
	if offerID == "" {
		return name
	}
	return name + "_" + offerID
}

func writePublicationManifest(dataDir string, result CollectedPublication) {
	if err := writeJSON(filepath.Join(dataDir, "manifest.json"), result); err != nil {
		log.Printf("write publication manifest: %v", err)
	}
}

func loadPublicationManifest(path string) (CollectedPublication, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CollectedPublication{}, false
	}
	var manifest CollectedPublication
	if err := json.Unmarshal(data, &manifest); err != nil {
		return CollectedPublication{}, false
	}
	return manifest, true
}

func publicationComplete(manifest CollectedPublication, config collectConfig, publicationID string) bool {
	if manifest.PublicationID != publicationID || manifest.Directory == "" || len(manifest.Errors) > 0 {
		return false
	}
	if config.EnableOCR && !config.SkipImages && manifest.OCRBackend != ocrBackendPaddleOCR {
		return false
	}

	dataDir := filepath.Join(manifest.Directory, "data")
	for _, path := range []string{
		filepath.Join(dataDir, "publication.json"),
		filepath.Join(dataDir, "hotspots.json"),
		filepath.Join(dataDir, "offer_details.json"),
		filepath.Join(dataDir, "offers.json"),
		filepath.Join(dataDir, "manifest.json"),
	} {
		if !fileExists(path) {
			return false
		}
	}

	if !config.SkipPDF && manifest.Source != sourceIncito && manifest.Source != sourcePaged && !fileExists(manifest.PDFPath) {
		return false
	}
	if manifest.Source == sourcePaged && len(manifest.PageImages) == 0 {
		return false
	}
	if manifest.Source == sourceIncito && !fileExists(filepath.Join(dataDir, "incito.json")) {
		return false
	}
	if config.SkipImages || manifest.OfferCount == 0 {
		return true
	}
	if manifest.OfferCount != len(manifest.Offers) {
		return false
	}
	for _, offer := range manifest.Offers {
		if manifest.Source == sourceIncito && offerImageURL(offer) == "" {
			continue
		}
		if !fileExists(offer.ImagePath) {
			return false
		}
	}
	return true
}

func writeJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data, 0o644)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tempPath := path + ".tmp"
	if err := os.WriteFile(tempPath, data, perm); err != nil {
		return err
	}
	if err := replaceFile(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	return nil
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

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

var unsafePathChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func safePath(value string) string {
	value = strings.TrimSpace(value)
	value = unsafePathChars.ReplaceAllString(value, "_")
	value = strings.Trim(value, "._-")
	if value == "" {
		return "unknown"
	}
	if len(value) > 120 {
		value = value[:120]
	}
	return value
}
