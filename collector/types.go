package main

import "tjekapi"

type CollectionManifest struct {
	GeneratedAt string              `json:"generatedAt"`
	OutputDir   string              `json:"outputDir"`
	Businesses  []CollectedBusiness `json:"businesses"`
	Errors      []string            `json:"errors,omitempty"`
}

type CollectedBusiness struct {
	Business     tjekapi.Business       `json:"business"`
	Category     string                 `json:"category"`
	Directory    string                 `json:"directory"`
	Publications []CollectedPublication `json:"publications"`
	Errors       []string               `json:"errors,omitempty"`
}

type CollectedPublication struct {
	PublicationID string              `json:"publicationId"`
	Publication   tjekapi.Publication `json:"publication"`
	Directory     string              `json:"directory"`
	PDFPath       string              `json:"pdfPath,omitempty"`
	PDFURL        string              `json:"pdfUrl,omitempty"`
	PageImages    []string            `json:"pageImages,omitempty"`
	Source        string              `json:"source,omitempty"`
	OCRBackend    string              `json:"ocrBackend,omitempty"`
	HotspotCount  int                 `json:"hotspotCount"`
	OfferCount    int                 `json:"offerCount"`
	Offers        []CollectedOffer    `json:"offers"`
	Errors        []string            `json:"errors,omitempty"`
}

type CollectedOffer struct {
	Hotspot      tjekapi.Hotspot         `json:"hotspot"`
	Parsed       tjekapi.ParsedOfferName `json:"parsed"`
	Details      *tjekapi.OfferDetails   `json:"details,omitempty"`
	ImagePath    string                  `json:"imagePath,omitempty"`
	UnitPrice    *float64                `json:"unitPrice,omitempty"`
	PackQuantity int                     `json:"packQuantity,omitempty"`
	PackVolumeCL int                     `json:"packVolumeCL,omitempty"`
}

type publicationTask struct {
	BusinessIndex    int
	PublicationIndex int
	Business         tjekapi.Business
	Publication      tjekapi.Publication
	BusinessDir      string
}
