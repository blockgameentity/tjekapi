package pdf

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"tjekapi"

	"github.com/klippa-app/go-pdfium"
)

const (
	defaultUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	defaultMaxHTTPAttempts = 3
	defaultRetryBaseDelay  = 500 * time.Millisecond
)

// OCRReader converts an image into text for optional deal enrichment.
type OCRReader interface {
	Text(imagePath string) (string, error)
}

// Processor downloads PDFs and crops hotspot images.
type Processor struct {
	client *http.Client
	logger *slog.Logger
	ocr    OCRReader
	force  bool

	renderWorkers int
	rateLimiter   *tjekapi.RateLimiter

	pool    pdfium.Pool
	once    sync.Once
	initErr error
}

// Option customizes a Processor.
type Option func(*Processor)

// NewProcessor creates a PDF processor. OCR is disabled unless WithOCRReader is used.
func NewProcessor(options ...Option) *Processor {
	processor := &Processor{
		client:        &http.Client{Timeout: 2 * time.Minute},
		logger:        slog.Default(),
		renderWorkers: defaultRenderWorkers(),
		rateLimiter:   tjekapi.NewRateLimiter(tjekapi.DefaultRateLimits()),
	}
	for _, option := range options {
		option(processor)
	}
	if processor.client == nil {
		processor.client = &http.Client{Timeout: 2 * time.Minute}
	}
	if processor.logger == nil {
		processor.logger = slog.Default()
	}
	if processor.renderWorkers <= 0 {
		processor.renderWorkers = defaultRenderWorkers()
	}
	if processor.rateLimiter == nil {
		processor.rateLimiter = tjekapi.NewRateLimiter(tjekapi.DefaultRateLimits())
	}
	return processor
}

// WithHTTPClient sets the HTTP client used for PDF downloads.
func WithHTTPClient(client *http.Client) Option {
	return func(processor *Processor) {
		if client != nil {
			processor.client = client
		}
	}
}

// WithLogger sets the logger used by the PDF processor.
func WithLogger(logger *slog.Logger) Option {
	return func(processor *Processor) {
		if logger != nil {
			processor.logger = logger
		}
	}
}

// WithOCRReader enables OCR enrichment for cropped deal images.
func WithOCRReader(reader OCRReader) Option {
	return func(processor *Processor) {
		processor.ocr = reader
	}
}

// WithPaddleOCR enables the bundled PaddleOCR integration.
func WithPaddleOCR(options ...PaddleOCROption) Option {
	return func(processor *Processor) {
		processor.ocr = NewPaddleOCRReader(options...)
	}
}

// WithOverwrite allows PDF downloads and cropped images to replace existing files.
func WithOverwrite(overwrite bool) Option {
	return func(processor *Processor) {
		processor.force = overwrite
	}
}

// WithRenderWorkers sets how many PDFium workers can render/crop at once.
// Values less than 1 use GOMAXPROCS, which usually matches available CPU cores.
func WithRenderWorkers(workers int) Option {
	return func(processor *Processor) {
		processor.renderWorkers = workers
	}
}

// WithRateLimits configures request throttling for PDF file downloads.
func WithRateLimits(config tjekapi.RateLimitConfig) Option {
	return func(processor *Processor) {
		processor.rateLimiter = tjekapi.NewRateLimiter(config)
	}
}

// WithRateLimiter sets the shared limiter used before each PDF download attempt.
func WithRateLimiter(limiter *tjekapi.RateLimiter) Option {
	return func(processor *Processor) {
		processor.rateLimiter = limiter
	}
}

// Close releases the PDFium worker pool and any configured OCR reader that
// also implements io.Closer, such as PaddleOCRReader.
func (p *Processor) Close() error {
	var closeErrs []error
	if p.pool != nil {
		if err := p.pool.Close(); err != nil {
			closeErrs = append(closeErrs, err)
		}
	}
	if closer, ok := p.ocr.(io.Closer); ok {
		if err := closer.Close(); err != nil {
			closeErrs = append(closeErrs, err)
		}
	}
	return errors.Join(closeErrs...)
}

// DownloadPDF downloads and validates a PDF.
func (p *Processor) DownloadPDF(ctx context.Context, pdfURL, outputPath string) error {
	if ctx == nil {
		ctx = context.Background()
	}

	p.logger.Info("downloading PDF", slog.String("url", pdfURL))

	var lastErr error
	for attempt := 1; attempt <= defaultMaxHTTPAttempts; attempt++ {
		retry, err := p.downloadPDFOnce(ctx, pdfURL, outputPath)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retry || attempt == defaultMaxHTTPAttempts {
			break
		}

		delay := retryDelay(attempt, defaultRetryBaseDelay)
		p.logger.Warn(
			"retrying PDF download",
			slog.String("url", pdfURL),
			slog.Int("attempt", attempt),
			slog.Duration("delay", delay),
			slog.String("error", err.Error()),
		)
		if err := sleepContext(ctx, delay); err != nil {
			return err
		}
	}
	return lastErr
}

func (p *Processor) downloadPDFOnce(ctx context.Context, pdfURL, outputPath string) (bool, error) {
	if err := p.rateLimiter.Wait(ctx, tjekapi.EndpointPDFFile); err != nil {
		return true, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, pdfURL, nil)
	if err != nil {
		return false, err
	}
	request.Header.Set("User-Agent", defaultUserAgent)

	response, err := p.client.Do(request)
	if err != nil {
		return true, err
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return retryableStatus(response.StatusCode), fmt.Errorf("HTTP %d while downloading %s", response.StatusCode, pdfURL)
	}

	if dir := filepath.Dir(outputPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return false, err
		}
	}

	tempPath := outputPath + ".tmp"
	file, err := os.Create(tempPath)
	if err != nil {
		return false, err
	}
	if _, err := io.Copy(file, response.Body); err != nil {
		file.Close()
		os.Remove(tempPath)
		return true, err
	}
	if err := file.Close(); err != nil {
		os.Remove(tempPath)
		return true, err
	}

	info, err := os.Stat(tempPath)
	if err != nil {
		os.Remove(tempPath)
		return true, err
	}
	p.logger.Info("PDF downloaded", slog.String("path", tempPath), slog.Int64("bytes", info.Size()))

	if err := validatePDF(tempPath); err != nil {
		os.Remove(tempPath)
		return true, err
	}

	if err := replaceFile(tempPath, outputPath); err != nil {
		os.Remove(tempPath)
		return false, err
	}

	return false, nil
}

// ProcessDealImages crops images for deals and enriches unit prices when OCR is configured.
func (p *Processor) ProcessDealImages(pdfPath string, input []tjekapi.Deal, outputDir string) []tjekapi.Deal {
	p.logger.Info("processing deal images", slog.Int("count", len(input)), slog.Int("workers", p.renderWorkers))

	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		p.logger.Error("failed to create output directory", slog.String("error", err.Error()))
		return input
	}

	pdfBytes, err := os.ReadFile(pdfPath)
	if err != nil {
		p.logger.Error("failed to read PDF", slog.String("path", pdfPath), slog.String("error", err.Error()))
		return input
	}

	processed := make([]tjekapi.Deal, len(input))
	pageJobs := make(map[int][]cropJob)
	for index, deal := range input {
		outputPath := filepath.Join(outputDir, safeImageName(deal.CleanName)+".png")
		updated := deal
		if !p.force && cachedImageExists(outputPath) {
			updated.ImagePath = outputPath
			p.addOCRUnitPrice(&updated)
			processed[index] = updated
			continue
		}

		processed[index] = updated
		pageJobs[deal.PageNumber] = append(pageJobs[deal.PageNumber], cropJob{
			Index:      index,
			Deal:       deal,
			OutputPath: outputPath,
		})
	}
	processPageJobsConcurrently(p, pdfBytes, pageJobs, processed)
	return processed
}

// ProcessDealsImages preserves the old method name.
func (p *Processor) ProcessDealsImages(pdfPath string, input []tjekapi.Deal, outputDir string) []tjekapi.Deal {
	return p.ProcessDealImages(pdfPath, input, outputDir)
}

func (p *Processor) addOCRUnitPrice(deal *tjekapi.Deal) {
	if deal == nil || deal.ImagePath == "" || deal.Price == nil || *deal.Price <= 0 {
		return
	}
	if p.ocr == nil {
		return
	}

	ocrImagePath := ocrImagePath(deal.ImagePath)
	if !cachedImageExists(ocrImagePath) {
		if err := saveBlackAndWhitePNG(deal.ImagePath, ocrImagePath); err != nil {
			p.logger.Warn("failed to create OCR image", slog.String("deal", deal.CleanName), slog.String("error", err.Error()))
			return
		}
	}

	text, err := p.ocr.Text(ocrImagePath)
	if err != nil {
		p.logger.Warn("failed to OCR deal image", slog.String("deal", deal.CleanName), slog.String("error", err.Error()))
		return
	}

	quantity, volumeCL, ok := tjekapi.ExtractPackSizeFromOCRText(text)
	if !ok {
		return
	}

	unitPrice := *deal.Price / float64(quantity)
	deal.UnitPrice = &unitPrice
	deal.PackQuantity = quantity
	deal.PackVolumeCL = volumeCL
	p.logger.Info(
		"OCR pack size found",
		slog.String("deal", deal.CleanName),
		slog.Int("quantity", quantity),
		slog.Int("volume_cl", volumeCL),
		slog.Float64("unit_price", unitPrice),
	)
}

func retryableStatus(status int) bool {
	return status == http.StatusRequestTimeout ||
		status == http.StatusTooManyRequests ||
		(status >= 500 && status <= 599)
}

func retryDelay(attempt int, baseDelay time.Duration) time.Duration {
	return time.Duration(attempt) * baseDelay
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func defaultRenderWorkers() int {
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		return 1
	}
	return workers
}
