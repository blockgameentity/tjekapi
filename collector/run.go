package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tjekapi"
	"tjekapi/pdf"
)

func run(ctx context.Context, config collectConfig) error {
	config = normalizeConfig(config)
	rateLimiter := tjekapi.NewRateLimiter(tjekapi.DefaultRateLimits())
	client := tjekapi.NewClient(tjekapi.WithRateLimiter(rateLimiter))
	processorOptions := []pdf.Option{
		pdf.WithOverwrite(true),
		pdf.WithRenderWorkers(config.PDFWorkers),
		pdf.WithRateLimiter(rateLimiter),
	}
	if config.EnableOCR {
		ocrOptions := make([]pdf.PaddleOCROption, 0, 4)
		if config.PaddleOCRPython != "" {
			ocrOptions = append(ocrOptions, pdf.WithPaddleOCRPython(config.PaddleOCRPython))
		}
		if config.PaddleOCRLanguage != "" {
			ocrOptions = append(ocrOptions, pdf.WithPaddleOCRLanguage(config.PaddleOCRLanguage))
		}
		if config.PaddleOCREngine != "" {
			ocrOptions = append(ocrOptions, pdf.WithPaddleOCREngine(config.PaddleOCREngine))
		}
		if config.PaddleOCRDevice != "" {
			ocrOptions = append(ocrOptions, pdf.WithPaddleOCRDevice(config.PaddleOCRDevice))
		}
		processorOptions = append(processorOptions, pdf.WithPaddleOCR(ocrOptions...))
	}
	pdfProcessor := pdf.NewProcessor(processorOptions...)
	defer pdfProcessor.Close()

	if err := os.MkdirAll(config.OutputDir, 0o755); err != nil {
		return err
	}

	log.Println("fetching businesses and publication IDs")
	ssr, err := client.FetchSSRData(ctx)
	if err != nil {
		return err
	}
	if len(ssr.Publications) == 0 {
		return fmt.Errorf("no businesses found from %s or app-cache groupedFronts fallback", tjekapi.DefaultWebsiteURL)
	}

	fronts := ssr.Publications
	if config.LimitBusinesses > 0 && config.LimitBusinesses < len(fronts) {
		fronts = fronts[:config.LimitBusinesses]
	}

	manifest := CollectionManifest{
		GeneratedAt: time.Now().Format(time.RFC3339),
		OutputDir:   config.OutputDir,
		Businesses:  make([]CollectedBusiness, len(fronts)),
	}
	tasks, err := prepareBusinessManifests(config, fronts, manifest.Businesses)
	if err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(config.OutputDir, "manifest.json"), manifest); err != nil {
		return err
	}

	processPublications(ctx, processContext{
		config:       config,
		client:       client,
		pdfProcessor: pdfProcessor,
		rateLimiter:  rateLimiter,
		manifest:     &manifest,
		tasks:        tasks,
	})

	return writeJSON(filepath.Join(config.OutputDir, "manifest.json"), manifest)
}

func prepareBusinessManifests(config collectConfig, fronts []tjekapi.BusinessPublications, businesses []CollectedBusiness) ([]publicationTask, error) {
	tasks := make([]publicationTask, 0)
	for businessIndex, front := range fronts {
		businessDir := filepath.Join(config.OutputDir, safePath(front.Business.Name+"_"+front.Business.PublicID))
		publications := front.Publications
		if config.LimitPublications > 0 && config.LimitPublications < len(publications) {
			publications = publications[:config.LimitPublications]
		}

		collectedBusiness := CollectedBusiness{
			Business:     front.Business,
			Category:     front.Category,
			Directory:    businessDir,
			Publications: make([]CollectedPublication, len(publications)),
		}
		if err := os.MkdirAll(filepath.Join(businessDir, "data"), 0o755); err != nil {
			return nil, err
		}
		if err := writeJSON(filepath.Join(businessDir, "data", "business.json"), front); err != nil {
			return nil, err
		}

		for publicationIndex, publication := range publications {
			collectedBusiness.Publications[publicationIndex] = CollectedPublication{
				PublicationID: publication.ID,
				Publication:   publication,
				Directory:     filepath.Join(businessDir, safePath(publication.ID)),
			}
			tasks = append(tasks, publicationTask{
				BusinessIndex:    businessIndex,
				PublicationIndex: publicationIndex,
				Business:         front.Business,
				Publication:      publication,
				BusinessDir:      businessDir,
			})
		}
		businesses[businessIndex] = collectedBusiness
		if err := writeJSON(filepath.Join(businessDir, "data", "manifest.json"), collectedBusiness); err != nil {
			return nil, err
		}
	}
	return tasks, nil
}

type processContext struct {
	config       collectConfig
	client       *tjekapi.Client
	pdfProcessor *pdf.Processor
	rateLimiter  *tjekapi.RateLimiter
	manifest     *CollectionManifest
	tasks        []publicationTask
}

func processPublications(ctx context.Context, state processContext) {
	taskCh := make(chan publicationTask)
	var wg sync.WaitGroup
	var manifestMu sync.Mutex

	for worker := 0; worker < state.config.PublicationWorkers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for task := range taskCh {
				processPublicationTask(ctx, state, task, &manifestMu)
			}
		}()
	}

	for _, task := range state.tasks {
		taskCh <- task
	}
	close(taskCh)
	wg.Wait()
}

func processPublicationTask(ctx context.Context, state processContext, task publicationTask, manifestMu *sync.Mutex) {
	log.Printf("collecting %s / %s", task.Business.Name, task.Publication.ID)
	collected := collectPublication(ctx, state.client, state.pdfProcessor, state.rateLimiter, state.config, task.Business, task.Publication, task.BusinessDir)

	manifestMu.Lock()
	business := &state.manifest.Businesses[task.BusinessIndex]
	business.Publications[task.PublicationIndex] = collected
	if len(collected.Errors) > 0 {
		business.Errors = append(business.Errors, collected.Errors...)
		state.manifest.Errors = append(state.manifest.Errors, collected.Errors...)
	}
	businessSnapshot := *business
	writeErr := writeJSON(filepath.Join(task.BusinessDir, "data", "manifest.json"), businessSnapshot)
	if writeErr == nil {
		writeErr = writeJSON(filepath.Join(state.config.OutputDir, "manifest.json"), state.manifest)
	}
	manifestMu.Unlock()

	if writeErr != nil {
		log.Printf("write manifest: %v", writeErr)
	}
}
