package tjekapi

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestEndpointForURLClassifiesKnownEndpoints(t *testing.T) {
	tests := map[string]Endpoint{
		DefaultWebsiteURL: EndpointWebsite,
		appCacheEndpoint:  EndpointAppCache,
		"https://publication-viewer.tjek.com/api/paged-publications/pub/1":           EndpointPublicationViewer,
		"https://squid-api.tjek.com/v2/catalogs/pub/download":                        EndpointCatalogDownload,
		"https://squid-api.tjek.com/v4/rpc/generate_incito_from_publication":         EndpointIncitoPublication,
		"https://squid-api.tjek.com/v4/rpc/generate_incito_from_publication_section": EndpointIncitoSection,
		"https://image-transformer-api.tjek.com/?u=s3%3A%2F%2Fimage":                 EndpointImageFile,
	}
	for endpoint, want := range tests {
		if got := endpointForURL(endpoint); got != want {
			t.Fatalf("endpointForURL(%q) = %q, want %q", endpoint, got, want)
		}
	}
}

func TestRateLimiterWaitAppliesSpacing(t *testing.T) {
	limiter := NewRateLimiter(RateLimitConfig{
		EndpointOther: {Requests: 1, Per: 25 * time.Millisecond},
	})

	start := time.Now()
	if err := limiter.Wait(context.Background(), EndpointOther); err != nil {
		t.Fatal(err)
	}
	if err := limiter.Wait(context.Background(), EndpointOther); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 20*time.Millisecond {
		t.Fatalf("elapsed = %s, want rate-limited wait", elapsed)
	}
}

func TestRateLimiterWaitHonorsContextCancellation(t *testing.T) {
	limiter := NewRateLimiter(RateLimitConfig{
		EndpointOther: {Requests: 1, Per: time.Hour},
	})
	if err := limiter.Wait(context.Background(), EndpointOther); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	err := limiter.Wait(ctx, EndpointOther)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context deadline", err)
	}
}
