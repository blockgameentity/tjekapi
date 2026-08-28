package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tjekapi"
)

func downloadOfferImagesFromDetails(ctx context.Context, rateLimiter *tjekapi.RateLimiter, imageDir string, offers []CollectedOffer, workers int) []error {
	if workers <= 0 {
		workers = defaultImageWorkers
	}
	client := &http.Client{Timeout: 90 * time.Second}

	type imageJob struct {
		Index int
		URL   string
		Base  string
	}

	jobs := make(chan imageJob)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errors []error

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				path, err := downloadImage(ctx, rateLimiter, client, job.URL, imageDir, job.Base)
				mu.Lock()
				if err != nil {
					errors = append(errors, fmt.Errorf("download image %s: %w", job.URL, err))
				} else {
					offers[job.Index].ImagePath = path
				}
				mu.Unlock()
			}
		}()
	}

	for index, offer := range offers {
		imageURL := offerImageURL(offer)
		if imageURL == "" {
			continue
		}
		jobs <- imageJob{Index: index, URL: imageURL, Base: imageName(offer.Parsed.CleanName, offer.Hotspot.OfferID)}
	}
	close(jobs)
	wg.Wait()
	return errors
}

func offerImageURL(offer CollectedOffer) string {
	if offer.Details == nil {
		return ""
	}
	if offer.Details.ImageLarge != "" {
		return offer.Details.ImageLarge
	}
	return offer.Details.Image
}

func downloadImage(ctx context.Context, rateLimiter *tjekapi.RateLimiter, client *http.Client, imageURL, imageDir, baseName string) (string, error) {
	if err := rateLimiter.Wait(ctx, tjekapi.EndpointImageFile); err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", imageUserAgent)

	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", response.StatusCode)
	}

	extension := imageExtension(imageURL, response.Header.Get("Content-Type"))
	path := filepath.Join(imageDir, safePath(baseName)+extension)
	if err := os.MkdirAll(imageDir, 0o755); err != nil {
		return "", err
	}

	tempPath := path + ".tmp"
	output, err := os.Create(tempPath)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(output, response.Body); err != nil {
		output.Close()
		os.Remove(tempPath)
		return "", err
	}
	if err := output.Close(); err != nil {
		os.Remove(tempPath)
		return "", err
	}
	if err := replaceFile(tempPath, path); err != nil {
		os.Remove(tempPath)
		return "", err
	}
	return path, nil
}

func imageExtension(imageURL, contentType string) string {
	contentType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch contentType {
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	}

	parsed, err := url.Parse(imageURL)
	if err == nil {
		extension := strings.ToLower(filepath.Ext(parsed.Path))
		switch extension {
		case ".png", ".jpg", ".jpeg", ".webp":
			if extension == ".jpeg" {
				return ".jpg"
			}
			return extension
		}
	}
	return ".img"
}
