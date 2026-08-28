package tjekapi

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFetchAllHotspotsContinuesAfterEmptyPage(t *testing.T) {
	var requestedPages pageRecorder
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			page := pageFromRequest(t, request)
			requestedPages.add(page)

			switch page {
			case 1:
				return jsonResponse(`{"hotspots":[{"offer":{"name":"First offer","id":"first"}}]}`), nil
			case 3:
				return jsonResponse(`{"hotspots":[{"offer":{"name":"Later offer","id":"later"}}]}`), nil
			default:
				return jsonResponse(`{"hotspots":[]}`), nil
			}
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	hotspots, err := client.FetchAllHotspots(context.Background(), "publication")
	if err != nil {
		t.Fatalf("FetchAllHotspots() error = %v", err)
	}

	if len(hotspots) != 2 {
		t.Fatalf("len(hotspots) = %d, want 2", len(hotspots))
	}
	if hotspots[0].OfferName != "First offer" || hotspots[0].PageNumber != 0 {
		t.Fatalf("first hotspot = %+v, want First offer on page 0", hotspots[0])
	}
	if hotspots[1].OfferName != "Later offer" || hotspots[1].PageNumber != 2 {
		t.Fatalf("second hotspot = %+v, want Later offer on page 2", hotspots[1])
	}
	if pages := requestedPages.snapshot(); !slices.Contains(pages, 3) {
		t.Fatalf("requested pages = %v, want page 3 after empty page 2", pages)
	}
}

func TestFetchAllHotspotsStopsAfterFiveEmptyLookaheadPages(t *testing.T) {
	var requestedPages pageRecorder
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			page := pageFromRequest(t, request)
			requestedPages.add(page)

			if page == 1 {
				return jsonResponse(`{"hotspots":[{"offer":{"name":"Only offer","id":"only"}}]}`), nil
			}
			return jsonResponse(`{"hotspots":[]}`), nil
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	hotspots, err := client.FetchAllHotspots(context.Background(), "publication")
	if err != nil {
		t.Fatalf("FetchAllHotspots() error = %v", err)
	}

	if len(hotspots) != 1 {
		t.Fatalf("len(hotspots) = %d, want 1", len(hotspots))
	}
	wantPages := []int{1, 2, 3, 4, 5, 6, 7}
	if pages := requestedPages.sortedSnapshot(); !slices.Equal(pages, wantPages) {
		t.Fatalf("requested pages = %v, want %v", pages, wantPages)
	}
}

func TestFetchAllHotspotsFetchesEmptyLookaheadConcurrently(t *testing.T) {
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			page := pageFromRequest(t, request)
			if page >= 3 && page <= 7 {
				current := inFlight.Add(1)
				recordMaxInFlight(&maxInFlight, current)
				time.Sleep(20 * time.Millisecond)
				inFlight.Add(-1)
			}

			if page == 1 {
				return jsonResponse(`{"hotspots":[{"offer":{"name":"Only offer","id":"only"}}]}`), nil
			}
			return jsonResponse(`{"hotspots":[]}`), nil
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	if _, err := client.FetchAllHotspots(context.Background(), "publication"); err != nil {
		t.Fatalf("FetchAllHotspots() error = %v", err)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("max concurrent lookahead requests = %d, want at least 2", maxInFlight.Load())
	}
}

func TestFetchAllHotspotsWithWorkersFetchesPagesConcurrently(t *testing.T) {
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			page := pageFromRequest(t, request)
			current := inFlight.Add(1)
			recordMaxInFlight(&maxInFlight, current)
			time.Sleep(20 * time.Millisecond)
			inFlight.Add(-1)

			switch page {
			case 1:
				return jsonResponse(`{"hotspots":[{"offer":{"name":"First offer","id":"first"}}]}`), nil
			case 2:
				return jsonResponse(`{"hotspots":[{"offer":{"name":"Second offer","id":"second"}}]}`), nil
			default:
				return jsonResponse(`{"hotspots":[]}`), nil
			}
		})}),
		WithLogger(discardLogger()),
		WithRateLimits(RateLimitConfig{}),
	)

	hotspots, err := client.FetchAllHotspotsWithWorkers(context.Background(), "publication", 4)
	if err != nil {
		t.Fatalf("FetchAllHotspotsWithWorkers() error = %v", err)
	}
	if len(hotspots) != 2 {
		t.Fatalf("len(hotspots) = %d, want 2", len(hotspots))
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("max concurrent hotspot requests = %d, want at least 2", maxInFlight.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func jsonResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func pageFromRequest(t *testing.T, request *http.Request) int {
	t.Helper()

	parts := strings.Split(strings.Trim(request.URL.Path, "/"), "/")
	page, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		t.Fatalf("parse page from %q: %v", request.URL.Path, err)
	}
	return page
}

type pageRecorder struct {
	mu    sync.Mutex
	pages []int
}

func (r *pageRecorder) add(page int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pages = append(r.pages, page)
}

func (r *pageRecorder) snapshot() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]int(nil), r.pages...)
}

func (r *pageRecorder) sortedSnapshot() []int {
	pages := r.snapshot()
	slices.Sort(pages)
	return pages
}

func recordMaxInFlight(maxInFlight *atomic.Int32, current int32) {
	for {
		maximum := maxInFlight.Load()
		if current <= maximum || maxInFlight.CompareAndSwap(maximum, current) {
			return
		}
	}
}
