package main

import "runtime"

const (
	defaultPublicationWorkers = 8
	defaultHotspotWorkers     = 8
	defaultOfferWorkers       = 8
	defaultImageWorkers       = 24
	imageUserAgent            = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	sourcePDF                 = "pdf"
	sourcePaged               = "paged"
	sourceIncito              = "incito"
	ocrBackendPaddleOCR       = "paddleocr"
)

type collectConfig struct {
	OutputDir          string
	LimitBusinesses    int
	LimitPublications  int
	SkipPDF            bool
	SkipImages         bool
	EnableOCR          bool
	PaddleOCRPython    string
	PaddleOCRLanguage  string
	PaddleOCREngine    string
	PaddleOCRDevice    string
	Force              bool
	PublicationWorkers int
	HotspotWorkers     int
	OfferWorkers       int
	PDFWorkers         int
	ImageWorkers       int
}

func normalizeConfig(config collectConfig) collectConfig {
	if config.OutputDir == "" {
		config.OutputDir = "collected"
	}
	if config.PublicationWorkers <= 0 {
		config.PublicationWorkers = defaultPublicationWorkers
	}
	if config.HotspotWorkers <= 0 {
		config.HotspotWorkers = defaultHotspotWorkers
	}
	if config.OfferWorkers <= 0 {
		config.OfferWorkers = defaultOfferWorkers
	}
	if config.PDFWorkers <= 0 {
		config.PDFWorkers = runtime.GOMAXPROCS(0)
	}
	if config.ImageWorkers <= 0 {
		config.ImageWorkers = defaultImageWorkers
	}
	if config.SkipPDF {
		config.SkipImages = true
	}
	return config
}
