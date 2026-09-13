package workflow

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"tjekapi"
	"tjekapi/pdf"
)

const (
	DefaultWorkRoot         = "work"
	DefaultWorkRetentionAge = 14 * 24 * time.Hour
)

// Workflow coordinates publication lookup, hotspot filtering, PDF download, and image cropping.
type Workflow struct {
	Client           *tjekapi.Client
	PDFProcessor     *pdf.Processor
	WorkRoot         string
	WorkRetentionAge time.Duration
	Logger           *slog.Logger
}

// WorkflowOption customizes a Workflow.
type WorkflowOption func(*Workflow)

// NewWorkflow creates a high-level deal processing workflow.
func NewWorkflow(options ...WorkflowOption) *Workflow {
	workflow := &Workflow{
		Client:           tjekapi.NewClient(),
		PDFProcessor:     pdf.NewProcessor(),
		WorkRoot:         DefaultWorkRoot,
		WorkRetentionAge: DefaultWorkRetentionAge,
		Logger:           slog.Default(),
	}
	for _, option := range options {
		option(workflow)
	}
	if workflow.Client == nil {
		workflow.Client = tjekapi.NewClient()
	}
	if workflow.PDFProcessor == nil {
		workflow.PDFProcessor = pdf.NewProcessor()
	}
	if workflow.WorkRoot == "" {
		workflow.WorkRoot = DefaultWorkRoot
	}
	if workflow.Logger == nil {
		workflow.Logger = slog.Default()
	}
	return workflow
}

// WithWorkflowClient sets the Tjek API client.
func WithWorkflowClient(client *tjekapi.Client) WorkflowOption {
	return func(workflow *Workflow) {
		if client != nil {
			workflow.Client = client
		}
	}
}

// WithWorkflowPDFProcessor sets the PDF processor.
func WithWorkflowPDFProcessor(processor *pdf.Processor) WorkflowOption {
	return func(workflow *Workflow) {
		if processor != nil {
			workflow.PDFProcessor = processor
		}
	}
}

// WithWorkflowWorkRoot sets the directory used for downloaded PDFs and crops.
func WithWorkflowWorkRoot(workRoot string) WorkflowOption {
	return func(workflow *Workflow) {
		workflow.WorkRoot = workRoot
	}
}

// WithWorkflowRetention sets how long old work folders are kept.
func WithWorkflowRetention(retention time.Duration) WorkflowOption {
	return func(workflow *Workflow) {
		workflow.WorkRetentionAge = retention
	}
}

// WithWorkflowLogger sets the workflow logger.
func WithWorkflowLogger(logger *slog.Logger) WorkflowOption {
	return func(workflow *Workflow) {
		if logger != nil {
			workflow.Logger = logger
		}
	}
}

// CurrentPublicationID returns the first current publication for a business.
func (w *Workflow) CurrentPublicationID(ctx context.Context, business string) (string, error) {
	return w.Client.CurrentPublicationID(ctx, business)
}

// FetchAndProcessDeals runs the old bot's core deal flow as a reusable library call.
func (w *Workflow) FetchAndProcessDeals(ctx context.Context, business string, keywords []string) ([]tjekapi.Deal, error) {
	w.Logger.Info("starting to fetch and process deals", slog.String("business", business))

	publicationID, err := w.Client.CurrentPublicationID(ctx, business)
	if err != nil {
		return nil, err
	}
	w.Logger.Info("publication ID", slog.String("publication_id", publicationID))

	workDir := filepath.Join(w.WorkRoot, publicationID)
	if err := cleanupOldWorkDirs(w.WorkRoot, w.WorkRetentionAge, workDir, w.Logger); err != nil {
		w.Logger.Warn("failed to cleanup old work folders", slog.String("error", err.Error()))
	}

	hotspots, err := w.Client.FetchAllHotspots(ctx, publicationID)
	if err != nil {
		return nil, err
	}
	w.Logger.Info("fetched hotspots", slog.Int("count", len(hotspots)))

	matchingHotspots := tjekapi.FilterHotspotsByKeywords(hotspots, keywords, w.Logger)
	finalDeals := tjekapi.GroupAndDeduplicateOffers(matchingHotspots, w.Logger)

	outputDir := filepath.Join(workDir, "cropped")
	dealsWithImages := w.processDealsWithPDFFallback(ctx, workDir, publicationID, finalDeals, outputDir)

	validDeals := make([]tjekapi.Deal, 0, len(dealsWithImages))
	for _, deal := range dealsWithImages {
		if deal.ImagePath == "" || deal.Price == nil || *deal.Price <= 0 {
			continue
		}
		validDeals = append(validDeals, deal)
	}

	w.Logger.Info("valid deals with images and price", slog.Int("count", len(validDeals)))
	return validDeals, nil
}

// processDealsWithPDFFallback crops deal images from the catalog PDF when
// available and falls back to per-page catalog images for paged-only
// publications without a PDF (e.g. føtex kac7DDUo). A PDF download error that
// is not ErrPDFNotAvailable is still fatal because it may be transient.
func (w *Workflow) processDealsWithPDFFallback(ctx context.Context, workDir, publicationID string, finalDeals []tjekapi.Deal, outputDir string) []tjekapi.Deal {
	pdfPath := filepath.Join(workDir, "catalog.pdf")
	if stat, err := os.Stat(pdfPath); err == nil && !stat.IsDir() && stat.Size() > 0 {
		return w.PDFProcessor.ProcessDealImages(pdfPath, finalDeals, outputDir)
	}
	pdfURL, err := w.Client.PDFURLFromPublication(ctx, publicationID)
	if err == nil {
		if dlErr := w.PDFProcessor.DownloadPDF(ctx, pdfURL, pdfPath); dlErr == nil {
			return w.PDFProcessor.ProcessDealImages(pdfPath, finalDeals, outputDir)
		} else if !tjekapi.IsPDFNotAvailable(dlErr) {
			w.Logger.Warn("failed to download PDF", slog.String("error", dlErr.Error()))
			return w.PDFProcessor.ProcessDealImages(pdfPath, finalDeals, outputDir)
		}
	} else if !tjekapi.IsPDFNotAvailable(err) {
		w.Logger.Warn("failed to resolve PDF URL", slog.String("error", err.Error()))
		return w.PDFProcessor.ProcessDealImages(pdfPath, finalDeals, outputDir)
	}
	w.Logger.Info("no PDF available, using catalog page images", slog.String("publication_id", publicationID))
	pageURLs, err := w.Client.CatalogPageImageURLs(ctx, publicationID)
	if err != nil {
		w.Logger.Warn("failed to fetch catalog pages", slog.String("error", err.Error()))
		return finalDeals
	}
	pagesDir := filepath.Join(workDir, "pages")
	pagePaths, err := w.PDFProcessor.DownloadCatalogPages(ctx, pageURLs, pagesDir)
	if err != nil {
		w.Logger.Warn("failed to download catalog pages", slog.String("error", err.Error()))
	}
	if len(pagePaths) == 0 {
		return finalDeals
	}
	return w.PDFProcessor.ProcessDealImagesFromPages(pagePaths, finalDeals, outputDir)
}
