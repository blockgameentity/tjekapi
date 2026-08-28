package main

import (
	"context"
	"flag"
	"log"
	"runtime"
)

func main() {
	var outputDir string
	var limitBusinesses int
	var limitPublications int
	var skipPDF bool
	var skipImages bool
	var force bool
	var publicationWorkers int
	var hotspotWorkers int
	var offerWorkers int
	var pdfWorkers int
	var imageWorkers int

	flag.StringVar(&outputDir, "out", "collected", "output directory")
	flag.IntVar(&limitBusinesses, "limit-businesses", 0, "maximum businesses to collect; 0 means all")
	flag.IntVar(&limitPublications, "limit-publications", 0, "maximum publications per business; 0 means all")
	flag.BoolVar(&skipPDF, "skip-pdf", false, "skip PDF downloads")
	flag.BoolVar(&skipImages, "skip-images", false, "skip cropped image generation")
	flag.BoolVar(&force, "force", false, "re-fetch publications even when their manifest says they are complete")
	flag.IntVar(&publicationWorkers, "publication-workers", defaultPublicationWorkers, "concurrent publication workers")
	flag.IntVar(&hotspotWorkers, "hotspot-workers", defaultHotspotWorkers, "concurrent hotspot page workers per publication")
	flag.IntVar(&offerWorkers, "offer-workers", defaultOfferWorkers, "concurrent offer-detail batch workers per publication")
	flag.IntVar(&pdfWorkers, "pdf-workers", runtime.GOMAXPROCS(0), "concurrent PDF render workers shared by all publications")
	flag.IntVar(&imageWorkers, "image-workers", defaultImageWorkers, "concurrent Incito image download workers per publication")
	flag.Parse()

	config := collectConfig{
		OutputDir:          outputDir,
		LimitBusinesses:    limitBusinesses,
		LimitPublications:  limitPublications,
		SkipPDF:            skipPDF,
		SkipImages:         skipImages,
		Force:              force,
		PublicationWorkers: publicationWorkers,
		HotspotWorkers:     hotspotWorkers,
		OfferWorkers:       offerWorkers,
		PDFWorkers:         pdfWorkers,
		ImageWorkers:       imageWorkers,
	}
	if err := run(context.Background(), config); err != nil {
		log.Fatal(err)
	}
}
