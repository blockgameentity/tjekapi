package pdf

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"tjekapi"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/webassembly"
)

type cropJob struct {
	Index      int
	Deal       tjekapi.Deal
	OutputPath string
}

// CropHotspotFromPDF renders a PDF page and crops a percentage-based hotspot.
func (p *Processor) CropHotspotFromPDF(pdfPath string, pageNumber int, x1, y1, x2, y2 float64, outputPath string) error {
	p.logger.Info(
		"cropping PDF hotspot",
		slog.String("pdf", pdfPath),
		slog.Int("page", pageNumber),
		slog.Float64("x1", x1),
		slog.Float64("y1", y1),
		slog.Float64("x2", x2),
		slog.Float64("y2", y2),
	)

	if err := p.ensurePDFium(); err != nil {
		return err
	}

	pdfBytes, err := os.ReadFile(pdfPath)
	if err != nil {
		return err
	}

	return p.withPDFium(func(instance pdfium.Pdfium) error {
		return p.cropHotspotFromPDFBytes(instance, pdfBytes, pageNumber, x1, y1, x2, y2, outputPath)
	})
}

func (p *Processor) cropHotspotFromPDFBytes(instance pdfium.Pdfium, pdfBytes []byte, pageNumber int, x1, y1, x2, y2 float64, outputPath string) error {
	doc, err := instance.OpenDocument(&requests.OpenDocument{File: &pdfBytes})
	if err != nil {
		return err
	}
	defer instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})

	pageCount, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return err
	}
	if pageNumber < 0 || pageNumber >= pageCount.PageCount {
		return fmt.Errorf("page %d does not exist in PDF", pageNumber)
	}

	rendered, err := renderPage(instance, doc.Document, pageNumber)
	if err != nil {
		return err
	}
	defer rendered.Cleanup()

	return saveCroppedPNG(rendered.Result.Image, x1, y1, x2, y2, outputPath)
}

func (p *Processor) cropPageDealImages(pdfBytes []byte, pageNumber int, jobs []cropJob, output []tjekapi.Deal) {
	err := p.withPDFium(func(instance pdfium.Pdfium) error {
		doc, err := instance.OpenDocument(&requests.OpenDocument{File: &pdfBytes})
		if err != nil {
			return err
		}
		defer instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})

		pageCount, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
		if err != nil {
			return err
		}
		if pageNumber < 0 || pageNumber >= pageCount.PageCount {
			return fmt.Errorf("page %d does not exist in PDF", pageNumber)
		}

		rendered, err := renderPage(instance, doc.Document, pageNumber)
		if err != nil {
			return err
		}
		defer rendered.Cleanup()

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
				err = saveCroppedPNG(rendered.Result.Image, x1, y1, x2, y2, job.OutputPath)
			}

			if err != nil {
				p.logger.Error("failed to crop image", slog.String("deal", job.Deal.CleanName), slog.String("error", err.Error()))
				updated.ImagePath = ""
			} else {
				updated.ImagePath = job.OutputPath
				p.addOCRUnitPrice(&updated)
			}
			output[job.Index] = updated
		}
		return nil
	})
	if err != nil {
		for _, job := range jobs {
			updated := job.Deal
			updated.ImagePath = ""
			output[job.Index] = updated
			p.logger.Error("failed to render PDF page", slog.Int("page", pageNumber), slog.String("deal", job.Deal.CleanName), slog.String("error", err.Error()))
		}
	}
}

func renderPage(instance pdfium.Pdfium, document references.FPDF_DOCUMENT, pageNumber int) (*responses.RenderPageInDPI, error) {
	return instance.RenderPageInDPI(&requests.RenderPageInDPI{
		DPI: 144,
		Page: requests.Page{
			ByIndex: &requests.PageByIndex{
				Document: document,
				Index:    pageNumber,
			},
		},
	})
}

func (p *Processor) ensurePDFium() error {
	p.once.Do(func() {
		workers := p.renderWorkers
		if workers <= 0 {
			workers = runtime.GOMAXPROCS(0)
		}
		if workers < 1 {
			workers = 1
		}
		p.pool, p.initErr = webassembly.Init(webassembly.Config{
			MinIdle:      min(workers, 2),
			MaxIdle:      workers,
			MaxTotal:     workers,
			ReuseWorkers: true,
		})
	})
	return p.initErr
}

func (p *Processor) withPDFium(fn func(pdfium.Pdfium) error) error {
	if err := p.ensurePDFium(); err != nil {
		return err
	}
	instance, err := p.pool.GetInstance(30 * time.Second)
	if err != nil {
		return err
	}
	defer instance.Close()
	return fn(instance)
}

func processPageJobsConcurrently(p *Processor, pdfBytes []byte, pageJobs map[int][]cropJob, output []tjekapi.Deal) {
	if len(pageJobs) == 0 {
		return
	}

	pages := maps.Keys(pageJobs)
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
				p.cropPageDealImages(pdfBytes, page, pageJobs[page], output)
			}
		}()
	}

	for page := range pages {
		pageCh <- page
	}
	close(pageCh)
	wg.Wait()
}

func saveCroppedPNG(source image.Image, x1, y1, x2, y2 float64, outputPath string) error {
	rect := cropRectangle(source.Bounds().Dx(), source.Bounds().Dy(), x1, y1, x2, y2)
	cropped := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(cropped, cropped.Bounds(), source, rect.Min, draw.Src)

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
	if err := png.Encode(output, cropped); err != nil {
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
