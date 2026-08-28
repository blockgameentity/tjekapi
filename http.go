package tjekapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

func (c *Client) executeJSON(ctx context.Context, endpoint string, target any) error {
	body, err := c.executeText(ctx, endpoint)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(body), target); err != nil {
		return fmt.Errorf("parse JSON from %s: %w", endpoint, err)
	}
	return nil
}

func (c *Client) executeText(ctx context.Context, endpoint string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	var lastErr error
	for attempt := 1; attempt <= c.maxHTTPAttempts; attempt++ {
		body, retry, err := c.executeTextOnce(ctx, endpoint)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry || attempt == c.maxHTTPAttempts {
			break
		}

		delay := retryDelay(attempt, c.retryBaseDelay)
		c.logger.Warn(
			"retrying HTTP request",
			slog.String("url", endpoint),
			slog.Int("attempt", attempt),
			slog.Duration("delay", delay),
			slog.String("error", err.Error()),
		)
		if err := sleepContext(ctx, delay); err != nil {
			return "", err
		}
	}
	return "", lastErr
}

func (c *Client) executePostText(ctx context.Context, endpoint, contentType string, body []byte, setHeaders func(map[string]string)) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	var headers map[string]string
	if setHeaders != nil {
		headers = make(map[string]string)
		setHeaders(headers)
	}

	var lastErr error
	for attempt := 1; attempt <= c.maxHTTPAttempts; attempt++ {
		responseBody, retry, err := c.executePostTextOnce(ctx, endpoint, contentType, body, headers)
		if err == nil {
			return responseBody, nil
		}
		lastErr = err
		if !retry || attempt == c.maxHTTPAttempts {
			break
		}

		delay := retryDelay(attempt, c.retryBaseDelay)
		c.logger.Warn(
			"retrying HTTP request",
			slog.String("url", endpoint),
			slog.Int("attempt", attempt),
			slog.Duration("delay", delay),
			slog.String("error", err.Error()),
		)
		if err := sleepContext(ctx, delay); err != nil {
			return "", err
		}
	}
	return "", lastErr
}

func (c *Client) executeTextOnce(ctx context.Context, endpoint string) (string, bool, error) {
	if err := c.rateLimiter.Wait(ctx, endpointForURL(endpoint)); err != nil {
		return "", true, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", false, err
	}
	request.Header.Set("User-Agent", c.userAgent)

	response, err := c.httpClient.Do(request)
	if err != nil {
		return "", true, err
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", retryableStatus(response.StatusCode), fmt.Errorf("HTTP %d for %s", response.StatusCode, endpoint)
	}

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", true, err
	}
	if len(body) == 0 {
		return "", true, fmt.Errorf("empty response body for %s", endpoint)
	}
	return string(body), false, nil
}

func (c *Client) executePostTextOnce(ctx context.Context, endpoint, contentType string, body []byte, headers map[string]string) (string, bool, error) {
	if err := c.rateLimiter.Wait(ctx, endpointForURL(endpoint)); err != nil {
		return "", true, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	request.Header.Set("User-Agent", c.userAgent)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return "", true, err
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", retryableStatus(response.StatusCode), fmt.Errorf("HTTP %d for %s", response.StatusCode, endpoint)
	}

	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return "", true, err
	}
	if len(responseBody) == 0 {
		return "", true, fmt.Errorf("empty response body for %s", endpoint)
	}
	return string(responseBody), false, nil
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
