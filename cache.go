package tjekapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

const appCacheEndpoint = "https://etilbudsavis.dk/"
const appCacheAPIKey = "152000596c6e45d9983eab0c14afebea"

type appCacheRequest struct {
	Data []string `json:"data"`
}

type AppCacheResult struct {
	Key        AppDataKey      `json:"key"`
	EncodedKey string          `json:"encodedKey"`
	Status     string          `json:"status"`
	Value      json.RawMessage `json:"value"`
}

// FetchAppCache posts encoded query keys to etilbudsavis.dk and decodes the newline-delimited response.
func (c *Client) FetchAppCache(ctx context.Context, keys ...any) ([]AppCacheResult, error) {
	encoded := make([]string, 0, len(keys))
	for _, key := range keys {
		item, err := encodeAppCacheKey(key)
		if err != nil {
			return nil, err
		}
		encoded = append(encoded, item)
	}

	body, err := json.Marshal(appCacheRequest{Data: encoded})
	if err != nil {
		return nil, err
	}

	response, err := c.executePostText(ctx, appCacheEndpoint, "application/json", body, func(headers map[string]string) {
		headers["Accept"] = "*/*"
		headers["Origin"] = "https://etilbudsavis.dk"
		headers["Referer"] = "https://etilbudsavis.dk/"
		headers["x-api-key"] = appCacheAPIKey
	})
	if err != nil {
		return nil, err
	}
	return parseAppCacheResults(response)
}

func encodeAppCacheKey(key any) (string, error) {
	raw, err := json.Marshal(key)
	if err != nil {
		return "", fmt.Errorf("encode app cache key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

func parseAppCacheResults(text string) ([]AppCacheResult, error) {
	results := make([]AppCacheResult, 0)
	scanner := bufio.NewScanner(bytes.NewBufferString(text))
	scanner.Buffer(make([]byte, 0, 64*1024), 20*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var raw struct {
			Key    string          `json:"key"`
			Status string          `json:"status"`
			Value  json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal(line, &raw); err != nil {
			return nil, fmt.Errorf("parse app cache response line: %w", err)
		}

		key, err := parseAppDataKey(raw.Key)
		if err != nil {
			return nil, err
		}
		results = append(results, AppCacheResult{
			Key:        key,
			EncodedKey: raw.Key,
			Status:     raw.Status,
			Value:      raw.Value,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read app cache response: %w", err)
	}
	return results, nil
}
