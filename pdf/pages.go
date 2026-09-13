package pdf

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"tjekapi"

	_ "golang.org/x/image/webp"
)

// DownloadCatalogPages downloads per-page catalog images (the paged fallback
// for publications without a PDF, e.g. føtex kac7DDUo) into dir.
// Files are named page-001, page-002, ... with an extension derived from the
// response Content-Type or URL. Already-downloaded non-empty files are reused.
// It returns the local paths in page order.
func (p *Processor) DownloadCatalogPages(ctx context.Context, urls []string, dir string) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("no page image URLs to download")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	paths := make([]string, len(urls))
	type job struct {
		index int
		url   string
	}
	type result struct {
		index int
		path  string
		err   error
	}

	workers := min(p.renderWorkers, len(urls))
	if workers < 1 {
		workers = 1
	}
	jobs := make(chan job)
	results := make(chan result)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				path, err := p.downloadPageImage(ctx, j.url, dir, j.index)
				results <- result{index: j.index, path: path, err: err}
			}
		}()
	}
	go func() {
		for i, url := range urls {
			jobs <- job{index: i, url: url}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	var firstErr error
	for r := range results {
		if r.err != nil {
			p.logger.Error("failed to download catalog page",
				slog.Int("page", r.index),
				slog.String("error", r.err.Error()))
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		paths[r.index] = r.path
	}
	for i, path := range paths {
		if path == "" && firstErr == nil {
			firstErr = fmt.Errorf("missing page image for page %d", i)
		}
	}
	if firstErr != nil {
		return paths, firstErr
	}
	return paths, nil
}

func (p *Processor) downloadPageImage(ctx context.Context, url, dir string, index int) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= defaultMaxHTTPAttempts; attempt++ {
		path, retry, err := p.downloadPageImageOnce(ctx, url, dir, index)
		if err == nil {
			return path, nil
		}
		lastErr = err
		if !retry || attempt == defaultMaxHTTPAttempts {
			break
		}
		delay := retryDelay(attempt, defaultRetryBaseDelay)
		p.logger.Warn("retrying page image download",
			slog.String("url", url),
			slog.Int("attempt", attempt),
			slog.Duration("delay", delay),
			slog.String("error", err.Error()))
		if err := sleepContext(ctx, delay); err != nil {
			return "", err
		}
	}
	return "", lastErr
}

func (p *Processor) downloadPageImageOnce(ctx context.Context, url, dir string, index int) (string, bool, error) {
	if err := p.rateLimiter.Wait(ctx, tjekapi.EndpointImageFile); err != nil {
		return "", true, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", false, err
	}
	request.Header.Set("User-Agent", defaultUserAgent)

	response, err := p.client.Do(request)
	if err != nil {
		return "", true, err
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", retryableStatus(response.StatusCode), fmt.Errorf("HTTP %d while downloading %s", response.StatusCode, url)
	}

	extension := pageImageExtension(url, response.Header.Get("Content-Type"))
	path := filepath.Join(dir, fmt.Sprintf("page-%03d%s", index+1, extension))
	if cachedImageExists(path) {
		return path, false, nil
	}

	tempPath := path + ".tmp"
	file, err := os.Create(tempPath)
	if err != nil {
		return "", false, err
	}
	if _, err := io.Copy(file, response.Body); err != nil {
		file.Close()
		os.Remove(tempPath)
		return "", true, err
	}
	if err := file.Close(); err != nil {
		os.Remove(tempPath)
		return "", true, err
	}
	info, err := os.Stat(tempPath)
	if err != nil || info.Size() == 0 {
		os.Remove(tempPath)
		return "", true, fmt.Errorf("empty page image for %s", url)
	}
	if err := replaceFile(tempPath, path); err != nil {
		os.Remove(tempPath)
		return "", false, err
	}
	p.logger.Info("catalog page downloaded", slog.String("path", path), slog.Int64("bytes", info.Size()))
	return path, false, nil
}

func pageImageExtension(rawURL, contentType string) string {
	if contentType != "" {
		mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(strings.Split(contentType, ";")[0]))
		if err == nil {
			switch strings.ToLower(mediaType) {
			case "image/png":
				return ".png"
			case "image/jpeg":
				return ".jpg"
			case "image/webp":
				return ".webp"
			case "image/gif":
				return ".gif"
			}
		}
	}
	lower := strings.ToLower(rawURL)
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif"} {
		if strings.Contains(lower, ext) {
			if ext == ".jpeg" {
				return ".jpg"
			}
			return ext
		}
	}
	return ".img"
}

// ProcessDealImagesFromPages crops deal images from downloaded catalog page
// images instead of a PDF. pagePaths[deal.PageNumber] is the full-page image
// for that deal; deals pointing at missing pages keep an empty ImagePath.
func (p *Processor) ProcessDealImagesFromPages(pagePaths []string, input []tjekapi.Deal, outputDir string) []tjekapi.Deal {
	p.logger.Info("processing deal images from catalog pages",
		slog.Int("count", len(input)),
		slog.Int("pages", len(pagePaths)))

	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		p.logger.Error("failed to create output directory", slog.String("error", err.Error()))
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
		if deal.PageNumber < 0 || deal.PageNumber >= len(pagePaths) || pagePaths[deal.PageNumber] == "" {
			p.logger.Warn("no page image for deal",
				slog.String("deal", deal.CleanName),
				slog.Int("page", deal.PageNumber))
			continue
		}
		pageJobs[deal.PageNumber] = append(pageJobs[deal.PageNumber], cropJob{
			Index:      index,
			Deal:       deal,
			OutputPath: outputPath,
		})
	}
	processPageImageJobs(p, pagePaths, pageJobs, processed)
	return processed
}

func processPageImageJobs(p *Processor, pagePaths []string, pageJobs map[int][]cropJob, output []tjekapi.Deal) {
	if len(pageJobs) == 0 {
		return
	}
	workers := min(p.renderWorkers, len(pageJobs))
	if workers < 1 {
		workers = 1
	}
	pageCh := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for page := range pageCh {
				cropFromPageImage(p, pagePaths[page], page, pageJobs[page], output)
			}
		}()
	}
	for page := range pageJobs {
		pageCh <- page
	}
	close(pageCh)
	wg.Wait()
}

func cropFromPageImage(p *Processor, pagePath string, pageNumber int, jobs []cropJob, output []tjekapi.Deal) {
	source, err := decodeImageFile(pagePath)
	if err != nil {
		for _, job := range jobs {
			updated := job.Deal
			updated.ImagePath = ""
			output[job.Index] = updated
			p.logger.Error("failed to decode page image",
				slog.Int("page", pageNumber),
				slog.String("deal", job.Deal.CleanName),
				slog.String("error", err.Error()))
		}
		return
	}
	for _, job := range jobs {
		updated := job.Deal
		x1, err := requireCoordinate(job.Deal.X1, "x1", job.Deal)
		var y1, x2, y2 float64
		if err == nil {
			y1, err = requireCoordinate(job.Deal.Y1, "y1", job.Deal)
		}
		if err == nil {
			x2, err = requireCoordinate(job.Deal.X2, "x2", job.Deal)
		}
		if err == nil {
			y2, err = requireCoordinate(job.Deal.Y2, "y2", job.Deal)
		}
		if err == nil {
			err = saveCroppedPNG(source, x1, y1, x2, y2, job.OutputPath)
		}
		if err != nil {
			p.logger.Error("failed to crop page image",
				slog.String("deal", job.Deal.CleanName),
				slog.String("error", err.Error()))
			updated.ImagePath = ""
		} else {
			updated.ImagePath = job.OutputPath
			p.addOCRUnitPrice(&updated)
		}
		output[job.Index] = updated
	}
}

func decodeImageFile(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	source, _, err := image.Decode(file)
	if err != nil {
		return nil, fmt.Errorf("decode image %s: %w", path, err)
	}
	return source, nil
}
