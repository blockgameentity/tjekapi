package tjekapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func statusResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestPDFURLFromPublicationReturnsSentinelOn404(t *testing.T) {
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			return statusResponse(http.StatusNotFound, `{"code":1501,"name":"NOT_FOUND","message":"PDF not found"}`), nil
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	_, err := client.PDFURLFromPublication(context.Background(), "kac7DDUo")
	if err == nil {
		t.Fatal("PDFURLFromPublication() error = nil, want ErrPDFNotAvailable")
	}
	if !errors.Is(err, ErrPDFNotAvailable) {
		t.Fatalf("PDFURLFromPublication() error = %v, want ErrPDFNotAvailable", err)
	}
	if !IsPDFNotAvailable(err) {
		t.Fatalf("IsPDFNotAvailable(%v) = false, want true", err)
	}
}

func TestPDFURLFromPublicationReturnsSentinelOnNullURL(t *testing.T) {
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			return jsonResponse(`{"pdf_url":null}`), nil
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	_, err := client.PDFURLFromPublication(context.Background(), "kac7DDUo")
	if !errors.Is(err, ErrPDFNotAvailable) {
		t.Fatalf("PDFURLFromPublication() error = %v, want ErrPDFNotAvailable", err)
	}
}

func TestPDFURLFromPublicationReturnsURLOnSuccess(t *testing.T) {
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			return jsonResponse(`{"pdf_url":"https://example.com/catalog.pdf"}`), nil
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	url, err := client.PDFURLFromPublication(context.Background(), "pub")
	if err != nil {
		t.Fatalf("PDFURLFromPublication() error = %v", err)
	}
	if url != "https://example.com/catalog.pdf" {
		t.Fatalf("PDFURLFromPublication() = %q, want catalog URL", url)
	}
}

func TestFetchCatalogParsesNullPDFURL(t *testing.T) {
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			return jsonResponse(`{"id":"kac7DDUo","label":"Uge 38","page_count":71,"offer_count":352,"types":["paged"],"pdf_url":null}`), nil
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	catalog, err := client.FetchCatalog(context.Background(), "kac7DDUo")
	if err != nil {
		t.Fatalf("FetchCatalog() error = %v", err)
	}
	if catalog.ID != "kac7DDUo" || catalog.PageCount != 71 {
		t.Fatalf("FetchCatalog() = %+v, want føtex metadata", catalog)
	}
	if catalog.HasPDF() {
		t.Fatal("HasPDF() = true, want false for pdf_url null")
	}
}

func TestCatalogPageImageURLsPrefersZoom(t *testing.T) {
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			return jsonResponse(`[` +
				`{"thumb":"t1","view":"v1","zoom":"z1"},` +
				`{"thumb":"","view":"v2","zoom":""},` +
				`{"thumb":"","view":"","zoom":""}` +
				`]`), nil
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	urls, err := client.CatalogPageImageURLs(context.Background(), "kac7DDUo")
	if err != nil {
		t.Fatalf("CatalogPageImageURLs() error = %v", err)
	}
	if len(urls) != 2 || urls[0] != "z1" || urls[1] != "v2" {
		t.Fatalf("CatalogPageImageURLs() = %v, want [z1 v2]", urls)
	}
}

func TestCatalogEndpointsShareRateLimitFamily(t *testing.T) {
	for url, want := range map[string]Endpoint{
		"https://squid-api.tjek.com/v2/catalogs/kac7DDUo":          EndpointCatalog,
		"https://squid-api.tjek.com/v2/catalogs/kac7DDUo/pages":    EndpointCatalog,
		"https://squid-api.tjek.com/v2/catalogs/kac7DDUo/download": EndpointCatalogDownload,
	} {
		if got := endpointForURL(url); got != want {
			t.Fatalf("endpointForURL(%q) = %q, want %q", url, got, want)
		}
	}
}
