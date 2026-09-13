package main

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"sync"

	"tjekapi"
	"tjekapi/pdf"
)

func collectPublication(ctx context.Context, client *tjekapi.Client, pdfProcessor *pdf.Processor, rateLimiter *tjekapi.RateLimiter, config collectConfig, business tjekapi.Business, publication tjekapi.Publication, businessDir string) CollectedPublication {
	publicationDir := filepath.Join(businessDir, safePath(publication.ID))
	dataDir := filepath.Join(publicationDir, "data")
	imageDir := filepath.Join(publicationDir, "images")
	result := CollectedPublication{
		PublicationID: publication.ID,
		Publication:   publication,
		Directory:     publicationDir,
	}
	if config.EnableOCR && !config.SkipImages {
		result.OCRBackend = ocrBackendPaddleOCR
	}

	if !config.Force {
		if existing, ok := loadPublicationManifest(filepath.Join(dataDir, "manifest.json")); ok && publicationComplete(existing, config, publication.ID) {
			log.Printf("skipping complete %s / %s", business.Name, publication.ID)
			return existing
		}
	}
	if err := ensurePublicationDirs(dataDir, imageDir); err != nil {
		result.Errors = append(result.Errors, err.Error())
		return result
	}
	if err := writeJSON(filepath.Join(dataDir, "publication.json"), publication); err != nil {
		result.Errors = append(result.Errors, err.Error())
	}

	hotspots, err := client.FetchAllHotspotsWithWorkers(ctx, publication.ID, config.HotspotWorkers)
	if err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("fetch hotspots %s: %v", publication.ID, err))
		writePublicationManifest(dataDir, result)
		return result
	}
	result.HotspotCount = len(hotspots)
	if err := writeJSON(filepath.Join(dataDir, "hotspots.json"), hotspots); err != nil {
		result.Errors = append(result.Errors, err.Error())
	}

	pdfPath, offerDetails, detailErr, pdfErr := fetchPublicationData(ctx, client, pdfProcessor, config, publication, publicationDir, &result, hotspots)
	pageImages, pagedUsed := usePagedFallback(ctx, client, pdfProcessor, config, publication, publicationDir, dataDir, pdfPath, pdfErr, &result)
	incitoUsed := false
	if !pagedUsed {
		incitoUsed = useIncitoFallback(ctx, client, business, publication, dataDir, len(hotspots), pdfErr, &hotspots, &offerDetails, &result, &pdfPath)
	}
	if !incitoUsed && !pagedUsed && pdfPath != "" {
		result.Source = sourcePDF
	}

	if detailErr != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("fetch offer details %s: %v", publication.ID, detailErr))
		offerDetails = map[string]tjekapi.OfferDetails{}
	}
	if offerDetails == nil {
		offerDetails = map[string]tjekapi.OfferDetails{}
	}
	if err := writeJSON(filepath.Join(dataDir, "offer_details.json"), offerDetails); err != nil {
		result.Errors = append(result.Errors, err.Error())
	}
	recordPDFError(publication.ID, pdfErr, pagedUsed, &result)

	deals := dealsFromHotspots(hotspots)
	if !config.SkipImages {
		switch {
		case pagedUsed:
			deals = pdfProcessor.ProcessDealImagesFromPages(pageImages, deals, imageDir)
		case pdfPath != "":
			deals = pdfProcessor.ProcessDealImages(pdfPath, deals, imageDir)
		}
	}
	offers := collectedOffers(hotspots, offerDetails, deals, business, config.SkipImages)
	if incitoUsed && !config.SkipImages {
		for _, imageErr := range downloadOfferImagesFromDetails(ctx, rateLimiter, imageDir, offers, config.ImageWorkers) {
			result.Errors = append(result.Errors, imageErr.Error())
		}
	}
	result.OfferCount = len(offers)
	result.Offers = offers

	if err := writeJSON(filepath.Join(dataDir, "offers.json"), offers); err != nil {
		result.Errors = append(result.Errors, err.Error())
	}
	writePublicationManifest(dataDir, result)
	return result
}

func fetchPublicationData(ctx context.Context, client *tjekapi.Client, pdfProcessor *pdf.Processor, config collectConfig, publication tjekapi.Publication, publicationDir string, result *CollectedPublication, hotspots []tjekapi.Hotspot) (string, map[string]tjekapi.OfferDetails, error, error) {
	var pdfPath string
	var offerDetails map[string]tjekapi.OfferDetails
	var detailErr error
	var pdfErr error

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		offerDetails, detailErr = client.FetchOfferDetailsBatchWithWorkers(ctx, uniqueOfferIDs(hotspots), config.OfferWorkers)
	}()
	if !config.SkipPDF {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var pdfURL string
			pdfURL, pdfErr = client.PDFURLFromPublication(ctx, publication.ID)
			if pdfErr != nil {
				return
			}
			result.PDFURL = pdfURL
			pdfPath = filepath.Join(publicationDir, "catalog.pdf")
			result.PDFPath = pdfPath
			pdfErr = pdfProcessor.DownloadPDF(ctx, pdfURL, pdfPath)
			if pdfErr != nil {
				pdfPath = ""
				result.PDFPath = ""
			}
		}()
	}
	wg.Wait()
	return pdfPath, offerDetails, detailErr, pdfErr
}

func useIncitoFallback(ctx context.Context, client *tjekapi.Client, business tjekapi.Business, publication tjekapi.Publication, dataDir string, hotspotCount int, pdfErr error, hotspots *[]tjekapi.Hotspot, offerDetails *map[string]tjekapi.OfferDetails, result *CollectedPublication, pdfPath *string) bool {
	if hotspotCount > 0 && pdfErr == nil {
		return false
	}
	incito, incitoErr := client.FetchIncitoPublication(ctx, publication.ID)
	if incitoErr != nil || len(incito.Offers) == 0 {
		if hotspotCount == 0 {
			result.Errors = append(result.Errors, fmt.Sprintf("fetch incito %s: %v", publication.ID, incitoErr))
		}
		return false
	}

	result.Source = sourceIncito
	result.PDFPath = ""
	*pdfPath = ""
	*hotspots = tjekapi.IncitoOffersToHotspots(incito.Offers)
	*offerDetails = tjekapi.IncitoOffersToOfferDetails(incito.Offers, business, publication)
	result.HotspotCount = len(*hotspots)
	if err := writeJSON(filepath.Join(dataDir, "incito.json"), incito); err != nil {
		result.Errors = append(result.Errors, err.Error())
	}
	if err := writeJSON(filepath.Join(dataDir, "hotspots.json"), *hotspots); err != nil {
		result.Errors = append(result.Errors, err.Error())
	}
	return true
}

func usePagedFallback(ctx context.Context, client *tjekapi.Client, pdfProcessor *pdf.Processor, config collectConfig, publication tjekapi.Publication, publicationDir, dataDir, pdfPath string, pdfErr error, result *CollectedPublication) ([]string, bool) {
	if pdfPath != "" || config.SkipImages {
		return nil, false
	}
	// Only fall back to page images when the PDF path failed. A nil pdfErr
	// with an empty pdfPath (e.g. SkipPDF) means there is nothing to fall back from.
	if pdfErr == nil {
		return nil, false
	}
	pageURLs, err := client.CatalogPageImageURLs(ctx, publication.ID)
	if err != nil {
		return nil, false
	}
	pagesDir := filepath.Join(publicationDir, "pages")
	pagePaths, err := pdfProcessor.DownloadCatalogPages(ctx, pageURLs, pagesDir)
	if err != nil || len(pagePaths) == 0 {
		return nil, false
	}
	result.Source = sourcePaged
	result.PageImages = pagePaths
	if err := writeJSON(filepath.Join(dataDir, "pages.json"), pageURLs); err != nil {
		result.Errors = append(result.Errors, err.Error())
	}
	log.Printf("using paged images for %s / %s (%d pages)", publication.ID, result.PublicationID, len(pagePaths))
	return pagePaths, true
}

func collectedOffers(hotspots []tjekapi.Hotspot, details map[string]tjekapi.OfferDetails, deals []tjekapi.Deal, business tjekapi.Business, skipImages bool) []CollectedOffer {
	offers := make([]CollectedOffer, 0, len(hotspots))
	for index, hotspot := range hotspots {
		collected := CollectedOffer{
			Hotspot: hotspot,
			Parsed:  tjekapi.ParseOfferName(hotspot.OfferName),
		}
		if detail, ok := details[hotspot.OfferID]; ok {
			detail.Business = mergeBusiness(detail.Business, business)
			collected.Details = &detail
		}
		if !skipImages && index < len(deals) {
			deal := deals[index]
			collected.ImagePath = deal.ImagePath
			collected.UnitPrice = deal.UnitPrice
			collected.PackQuantity = deal.PackQuantity
			collected.PackVolumeCL = deal.PackVolumeCL
		}
		offers = append(offers, collected)
	}
	return offers
}

func recordPDFError(publicationID string, pdfErr error, pagedUsed bool, result *CollectedPublication) {
	if pdfErr == nil {
		return
	}
	// A paged fallback fully replaces the PDF: hotspots, offer details and
	// cropped images all come from the catalog page images.
	if pagedUsed && tjekapi.IsPDFNotAvailable(pdfErr) {
		return
	}
	if result.PDFURL == "" {
		result.Errors = append(result.Errors, fmt.Sprintf("fetch pdf URL %s: %v", publicationID, pdfErr))
		return
	}
	result.Errors = append(result.Errors, fmt.Sprintf("download pdf %s: %v", publicationID, pdfErr))
}

func dealsFromHotspots(hotspots []tjekapi.Hotspot) []tjekapi.Deal {
	deals := make([]tjekapi.Deal, 0, len(hotspots))
	for _, hotspot := range hotspots {
		parsed := tjekapi.ParseOfferName(hotspot.OfferName)
		deals = append(deals, tjekapi.Deal{
			OfferName:  hotspot.OfferName,
			CleanName:  imageName(parsed.CleanName, hotspot.OfferID),
			Price:      parsed.Price,
			IsAppPrice: parsed.IsAppPrice,
			OfferID:    hotspot.OfferID,
			X1:         hotspot.X1,
			Y1:         hotspot.Y1,
			X2:         hotspot.X2,
			Y2:         hotspot.Y2,
			PageNumber: hotspot.PageNumber,
		})
	}
	return deals
}

func uniqueOfferIDs(hotspots []tjekapi.Hotspot) []string {
	ids := make([]string, 0, len(hotspots))
	for _, hotspot := range hotspots {
		if hotspot.OfferID == "" || slices.Contains(ids, hotspot.OfferID) {
			continue
		}
		ids = append(ids, hotspot.OfferID)
	}
	return ids
}
