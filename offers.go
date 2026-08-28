package tjekapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

const (
	defaultOfferBatchSize = 50
	defaultOfferWorkers   = 8
)

// FetchOfferDetails fetches full offer data, including unit price fields, for one offer public ID.
func (c *Client) FetchOfferDetails(ctx context.Context, publicID string) (OfferDetails, error) {
	offers, err := c.FetchOfferDetailsBatch(ctx, []string{publicID})
	if err != nil {
		return OfferDetails{}, err
	}
	offer, ok := offers[publicID]
	if !ok {
		return OfferDetails{}, fmt.Errorf("offer %q not found in app cache response", publicID)
	}
	return offer, nil
}

// FetchOfferDetailsBatch fetches full offer data for many offer public IDs.
func (c *Client) FetchOfferDetailsBatch(ctx context.Context, publicIDs []string) (map[string]OfferDetails, error) {
	return c.FetchOfferDetailsBatchWithWorkers(ctx, publicIDs, defaultOfferWorkers)
}

// FetchOfferDetailsBatchWithWorkers fetches full offer data using concurrent app-cache chunk requests.
func (c *Client) FetchOfferDetailsBatchWithWorkers(ctx context.Context, publicIDs []string, workers int) (map[string]OfferDetails, error) {
	if len(publicIDs) == 0 {
		return map[string]OfferDetails{}, nil
	}
	if workers <= 0 {
		workers = defaultOfferWorkers
	}

	chunks := make(chan []string)
	type chunkResult struct {
		Offers map[string]OfferDetails
		Err    error
	}
	results := make(chan chunkResult)
	var wg sync.WaitGroup

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for chunk := range chunks {
				result := make(map[string]OfferDetails, len(chunk))
				err := c.fetchOfferDetailsChunk(ctx, chunk, result)
				results <- chunkResult{Offers: result, Err: err}
			}
		}()
	}

	go func() {
		for start := 0; start < len(publicIDs); start += defaultOfferBatchSize {
			end := start + defaultOfferBatchSize
			if end > len(publicIDs) {
				end = len(publicIDs)
			}
			chunks <- publicIDs[start:end]
		}
		close(chunks)
		wg.Wait()
		close(results)
	}()

	result := make(map[string]OfferDetails, len(publicIDs))
	var errMessages []string
	for chunk := range results {
		if chunk.Err != nil {
			errMessages = append(errMessages, chunk.Err.Error())
			continue
		}
		for publicID, offer := range chunk.Offers {
			result[publicID] = offer
		}
	}
	if len(errMessages) > 0 {
		return result, errors.New(strings.Join(errMessages, "; "))
	}
	return result, nil
}

func (c *Client) fetchOfferDetailsChunk(ctx context.Context, publicIDs []string, result map[string]OfferDetails) error {
	keys := make([]any, 0, len(publicIDs)*2)
	for _, publicID := range publicIDs {
		if publicID == "" {
			continue
		}
		params := map[string]string{"publicId": publicID}
		keys = append(keys, []any{"offer", params}, []any{"offerProducts", params})
	}
	if len(keys) == 0 {
		return nil
	}

	cacheResults, err := c.FetchAppCache(ctx, keys...)
	if err != nil {
		return err
	}

	productsByOffer := make(map[string][]json.RawMessage)
	for _, item := range cacheResults {
		publicID, ok := publicIDFromAppDataKey(item.Key)
		if !ok {
			continue
		}
		switch item.Key.Name {
		case "offer":
			var offer OfferDetails
			if err := json.Unmarshal(item.Value, &offer); err != nil {
				return fmt.Errorf("parse offer %s: %w", publicID, err)
			}
			if offer.PublicID == "" {
				offer.PublicID = publicID
			}
			result[publicID] = offer
		case "offerProducts":
			var products []json.RawMessage
			if string(item.Value) != "null" {
				if err := json.Unmarshal(item.Value, &products); err != nil {
					return fmt.Errorf("parse offer products %s: %w", publicID, err)
				}
			}
			productsByOffer[publicID] = products
		}
	}

	for publicID, products := range productsByOffer {
		offer := result[publicID]
		offer.Products = products
		result[publicID] = offer
	}
	return nil
}

func publicIDFromAppDataKey(key AppDataKey) (string, bool) {
	if len(key.Params) == 0 {
		return "", false
	}
	var params struct {
		PublicID string `json:"publicId"`
	}
	if err := json.Unmarshal(key.Params, &params); err != nil {
		return "", false
	}
	return params.PublicID, params.PublicID != ""
}
