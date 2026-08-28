package tjekapi

import (
	"log/slog"
	"net/http"
	"time"
)

const (
	DefaultWebsiteURL = "https://etilbudsavis.dk/butikker"

	defaultUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	defaultHTTPTimeout     = 45 * time.Second
	defaultMaxHTTPAttempts = 3
	defaultRetryBaseDelay  = 500 * time.Millisecond
)

// Client talks to the public Tjek endpoints used by etilbudsavis.dk.
type Client struct {
	httpClient      *http.Client
	logger          *slog.Logger
	userAgent       string
	maxHTTPAttempts int
	retryBaseDelay  time.Duration
	rateLimiter     *RateLimiter
}

// Option customizes a Client.
type Option func(*Client)

// NewClient creates a Tjek API client with sensible browser-like defaults.
func NewClient(options ...Option) *Client {
	client := &Client{
		httpClient:      &http.Client{Timeout: defaultHTTPTimeout},
		logger:          slog.Default(),
		userAgent:       defaultUserAgent,
		maxHTTPAttempts: defaultMaxHTTPAttempts,
		retryBaseDelay:  defaultRetryBaseDelay,
		rateLimiter:     NewRateLimiter(DefaultRateLimits()),
	}
	for _, option := range options {
		option(client)
	}
	if client.httpClient == nil {
		client.httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	if client.logger == nil {
		client.logger = slog.Default()
	}
	if client.userAgent == "" {
		client.userAgent = defaultUserAgent
	}
	if client.maxHTTPAttempts <= 0 {
		client.maxHTTPAttempts = defaultMaxHTTPAttempts
	}
	if client.retryBaseDelay <= 0 {
		client.retryBaseDelay = defaultRetryBaseDelay
	}
	if client.rateLimiter == nil {
		client.rateLimiter = NewRateLimiter(DefaultRateLimits())
	}
	return client
}

// NewTjekAPI preserves the constructor shape used by the old internal package.
func NewTjekAPI(client *http.Client, logger *slog.Logger) *Client {
	return NewClient(WithHTTPClient(client), WithLogger(logger))
}

// WithHTTPClient sets the HTTP client used for all API calls.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(client *Client) {
		if httpClient != nil {
			client.httpClient = httpClient
		}
	}
}

// WithLogger sets the structured logger used by the client.
func WithLogger(logger *slog.Logger) Option {
	return func(client *Client) {
		if logger != nil {
			client.logger = logger
		}
	}
}

// WithUserAgent sets the User-Agent header sent with HTTP requests.
func WithUserAgent(userAgent string) Option {
	return func(client *Client) {
		client.userAgent = userAgent
	}
}

// WithRetry configures simple retry behavior for transient HTTP failures.
func WithRetry(maxAttempts int, baseDelay time.Duration) Option {
	return func(client *Client) {
		client.maxHTTPAttempts = maxAttempts
		client.retryBaseDelay = baseDelay
	}
}

// WithRateLimits configures per-endpoint request throttling.
func WithRateLimits(config RateLimitConfig) Option {
	return func(client *Client) {
		client.rateLimiter = NewRateLimiter(config)
	}
}

// WithRateLimiter sets the shared limiter used before each HTTP attempt.
func WithRateLimiter(limiter *RateLimiter) Option {
	return func(client *Client) {
		client.rateLimiter = limiter
	}
}
