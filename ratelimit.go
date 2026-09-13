package tjekapi

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Endpoint identifies a remote Tjek/etilbudsavis endpoint family.
type Endpoint string

const (
	EndpointWebsite           Endpoint = "website"
	EndpointAppCache          Endpoint = "app-cache"
	EndpointPublicationViewer Endpoint = "publication-viewer"
	EndpointCatalogDownload   Endpoint = "catalog-download"
	EndpointCatalog           Endpoint = "catalog"
	EndpointIncitoPublication Endpoint = "incito-publication"
	EndpointIncitoSection     Endpoint = "incito-section"
	EndpointPDFFile           Endpoint = "pdf-file"
	EndpointImageFile         Endpoint = "image-file"
	EndpointPrejWebsite       Endpoint = "prej-website"
	EndpointOther             Endpoint = "other"
)

// RateLimit describes how often one endpoint family may be called.
type RateLimit struct {
	Requests int           `json:"requests"`
	Per      time.Duration `json:"per"`
}

// RateLimitConfig contains per-endpoint limits. A zero limit disables throttling for that endpoint.
type RateLimitConfig map[Endpoint]RateLimit

// DefaultRateLimits returns conservative defaults that still allow concurrent collection.
func DefaultRateLimits() RateLimitConfig {
	return RateLimitConfig{
		EndpointWebsite:           {Requests: 1, Per: time.Second},
		EndpointAppCache:          {Requests: 4, Per: time.Second},
		EndpointPublicationViewer: {Requests: 10, Per: time.Second},
		EndpointCatalogDownload:   {Requests: 4, Per: time.Second},
		EndpointCatalog:           {Requests: 4, Per: time.Second},
		EndpointIncitoPublication: {Requests: 2, Per: time.Second},
		EndpointIncitoSection:     {Requests: 8, Per: time.Second},
		EndpointPDFFile:           {Requests: 2, Per: time.Second},
		EndpointImageFile:         {Requests: 16, Per: time.Second},
		EndpointPrejWebsite:       {Requests: 1, Per: time.Second},
		EndpointOther:             {Requests: 4, Per: time.Second},
	}
}

// RateLimiter serializes requests per endpoint family according to RateLimitConfig.
type RateLimiter struct {
	mu     sync.Mutex
	config RateLimitConfig
	next   map[Endpoint]time.Time
}

// NewRateLimiter creates a rate limiter using a defensive copy of config.
func NewRateLimiter(config RateLimitConfig) *RateLimiter {
	return &RateLimiter{
		config: cloneRateLimits(config),
		next:   map[Endpoint]time.Time{},
	}
}

// Wait blocks until endpoint may be called.
func (limiter *RateLimiter) Wait(ctx context.Context, endpoint Endpoint) error {
	if limiter == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	limit := limiter.limit(endpoint)
	interval := limit.interval()
	if interval <= 0 {
		return nil
	}

	limiter.mu.Lock()
	now := time.Now()
	readyAt := limiter.next[endpoint]
	if readyAt.Before(now) {
		readyAt = now
	}
	limiter.next[endpoint] = readyAt.Add(interval)
	delay := time.Until(readyAt)
	limiter.mu.Unlock()

	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (limiter *RateLimiter) limit(endpoint Endpoint) RateLimit {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	if limit, ok := limiter.config[endpoint]; ok {
		return limit
	}
	return limiter.config[EndpointOther]
}

func (limit RateLimit) interval() time.Duration {
	if limit.Requests <= 0 || limit.Per <= 0 {
		return 0
	}
	return limit.Per / time.Duration(limit.Requests)
}

func cloneRateLimits(config RateLimitConfig) RateLimitConfig {
	if config == nil {
		config = DefaultRateLimits()
	}
	clone := make(RateLimitConfig, len(config))
	for endpoint, limit := range config {
		clone[endpoint] = limit
	}
	return clone
}

func endpointForURL(endpoint string) Endpoint {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return EndpointOther
	}
	switch parsed.Host {
	case "etilbudsavis.dk":
		if endpoint == appCacheEndpoint {
			return EndpointAppCache
		}
		return EndpointWebsite
	case "publication-viewer.tjek.com":
		return EndpointPublicationViewer
	case "squid-api.tjek.com":
		switch {
		case strings.HasPrefix(parsed.Path, "/v2/catalogs/") && strings.HasSuffix(parsed.Path, "/download"):
			return EndpointCatalogDownload
		case strings.HasPrefix(parsed.Path, "/v2/catalogs/"):
			return EndpointCatalog
		case parsed.Path == "/v4/rpc/generate_incito_from_publication":
			return EndpointIncitoPublication
		case parsed.Path == "/v4/rpc/generate_incito_from_publication_section":
			return EndpointIncitoSection
		default:
			return EndpointOther
		}
	case "image-transformer-api.tjek.com":
		return EndpointImageFile
	case "prej.dk", "www.prej.dk":
		return EndpointPrejWebsite
	default:
		return EndpointOther
	}
}
