package tjekapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFetchOfferDetailsBatchPostsAppCacheKeys(t *testing.T) {
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			if request.Method != http.MethodPost {
				t.Fatalf("method = %s, want POST", request.Method)
			}
			if request.URL.String() != appCacheEndpoint {
				t.Fatalf("url = %s, want %s", request.URL.String(), appCacheEndpoint)
			}
			if got := request.Header.Get("x-api-key"); got != appCacheAPIKey {
				t.Fatalf("x-api-key = %q, want app cache API key", got)
			}

			var payload appCacheRequest
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			if len(payload.Data) != 2 {
				t.Fatalf("request key count = %d, want offer and offerProducts", len(payload.Data))
			}

			offerKey, err := encodeAppCacheKey([]any{"offer", map[string]string{"publicId": "offer-1"}})
			if err != nil {
				t.Fatal(err)
			}
			productsKey, err := encodeAppCacheKey([]any{"offerProducts", map[string]string{"publicId": "offer-1"}})
			if err != nil {
				t.Fatal(err)
			}
			body := `{"key":"` + offerKey + `","status":"success","value":{"publicId":"offer-1","name":"Milk","currencyCode":"DKK","price":10,"unitPrice":20,"baseUnit":"liter","unitSymbol":"ml","unitSizeFrom":500,"unitSizeTo":500}}` + "\n" +
				`{"key":"` + productsKey + `","status":"success","value":[{"ean":"123"}]}` + "\n"
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	offers, err := client.FetchOfferDetailsBatch(context.Background(), []string{"offer-1"})
	if err != nil {
		t.Fatalf("FetchOfferDetailsBatch() error = %v", err)
	}
	offer := offers["offer-1"]
	if offer.Name != "Milk" {
		t.Fatalf("offer.Name = %q, want Milk", offer.Name)
	}
	if offer.UnitPrice == nil || *offer.UnitPrice != 20 {
		t.Fatalf("offer.UnitPrice = %v, want 20", offer.UnitPrice)
	}
	if offer.Price == nil || *offer.Price != 10 {
		t.Fatalf("offer.Price = %v, want 10", offer.Price)
	}
	if len(offer.Products) != 1 {
		t.Fatalf("len(offer.Products) = %d, want 1", len(offer.Products))
	}
}

func TestFetchOfferDetailsBatchWithWorkersFetchesChunksConcurrently(t *testing.T) {
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			current := inFlight.Add(1)
			recordMaxInFlight(&maxInFlight, current)
			time.Sleep(20 * time.Millisecond)
			inFlight.Add(-1)

			var payload appCacheRequest
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Fatalf("decode request: %v", err)
			}

			var lines []string
			for _, encoded := range payload.Data {
				key, err := parseAppDataKey(encoded)
				if err != nil {
					t.Fatal(err)
				}
				publicID, ok := publicIDFromAppDataKey(key)
				if !ok || key.Name != "offer" {
					continue
				}
				lines = append(lines, `{"key":"`+encoded+`","status":"success","value":{"publicId":"`+publicID+`","name":"`+publicID+`"}}`)
			}
			return jsonResponse(strings.Join(lines, "\n")), nil
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	publicIDs := make([]string, defaultOfferBatchSize*2)
	for index := range publicIDs {
		publicIDs[index] = "offer-" + strconv.Itoa(index)
	}

	offers, err := client.FetchOfferDetailsBatchWithWorkers(context.Background(), publicIDs, 2)
	if err != nil {
		t.Fatalf("FetchOfferDetailsBatchWithWorkers() error = %v", err)
	}
	if len(offers) == 0 {
		t.Fatal("expected offers")
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("max concurrent offer requests = %d, want at least 2", maxInFlight.Load())
	}
}
