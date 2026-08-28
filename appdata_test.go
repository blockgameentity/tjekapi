package tjekapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	stdhtml "html"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestParseAppDataChunksDecodesKeyAndHTMLJSON(t *testing.T) {
	document := `<div id="app-data">` +
		testAppData("auth", "null", `{"person":null}`) +
		`</div>`

	chunks, err := ParseAppDataChunks(document)
	if err != nil {
		t.Fatalf("ParseAppDataChunks() error = %v", err)
	}
	if len(chunks) != 1 {
		t.Fatalf("len(chunks) = %d, want 1", len(chunks))
	}
	if chunks[0].Key.Name != "auth" {
		t.Fatalf("chunk key = %q, want auth", chunks[0].Key.Name)
	}
	if string(chunks[0].Data) != `{"person":null}` {
		t.Fatalf("chunk data = %s, want decoded JSON", chunks[0].Data)
	}
}

func TestParseSSRDataExtractsPublicationIDsFromGroupedFronts(t *testing.T) {
	document := `<html><body><div id="app-data">` +
		testAppData("groupedFronts", "null", groupedFrontsFixture()) +
		`</div></body></html>`

	ssr, err := ParseSSRData(document)
	if err != nil {
		t.Fatalf("ParseSSRData() error = %v", err)
	}

	ids, err := publicationIDsForBusinessFromIndex(ssr.PublicationIDs, "SPAR")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []string{"spar-current", "spar-next"}) {
		t.Fatalf("SPAR publication IDs = %v, want spar-current/spar-next", ids)
	}
}

func TestFetchSSRDataRequestsEtilbudsavisBusinessesPage(t *testing.T) {
	var requestedURL string
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			requestedURL = request.URL.String()
			body := `<div id="app-data">` + testAppData("groupedFronts", "null", groupedFrontsFixture()) + `</div>`
			return htmlResponse(body), nil
		})}),
		WithLogger(discardLogger()),
	)

	ssr, err := client.FetchSSRData(context.Background())
	if err != nil {
		t.Fatalf("FetchSSRData() error = %v", err)
	}
	if requestedURL != DefaultWebsiteURL {
		t.Fatalf("requested URL = %q, want %q", requestedURL, DefaultWebsiteURL)
	}
	if len(ssr.PublicationIDs) == 0 {
		t.Fatal("FetchSSRData() returned no publication IDs")
	}
}

func TestFetchSSRDataFallsBackToGroupedFrontsAppCache(t *testing.T) {
	var requested []string
	groupedFrontsKey, err := encodeAppCacheKey([]any{"groupedFronts", nil})
	if err != nil {
		t.Fatal(err)
	}

	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			requested = append(requested, request.Method+" "+request.URL.String())
			switch request.Method {
			case http.MethodGet:
				body := `<div id="app-data">` + testAppData("auth", "null", `{"person":null}`) + `</div>`
				return htmlResponse(body), nil
			case http.MethodPost:
				body := `{"key":"` + groupedFrontsKey + `","status":"success","value":` + compactJSON(t, groupedFrontsFixture()) + `}` + "\n"
				return jsonResponse(body), nil
			default:
				t.Fatalf("unexpected method %s", request.Method)
			}
			return nil, nil
		})}),
		WithLogger(discardLogger()),
	)

	ssr, err := client.FetchSSRData(context.Background())
	if err != nil {
		t.Fatalf("FetchSSRData() error = %v", err)
	}
	if !slices.Equal(requested, []string{"GET " + DefaultWebsiteURL, "POST https://etilbudsavis.dk/"}) {
		t.Fatalf("requests = %v, want GET businesses page then POST app cache", requested)
	}
	ids, err := publicationIDsForBusinessFromIndex(ssr.PublicationIDs, "SPAR")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []string{"spar-current", "spar-next"}) {
		t.Fatalf("SPAR publication IDs = %v, want fallback IDs", ids)
	}
}

func compactJSON(t *testing.T, value string) string {
	t.Helper()

	var decoded any
	if err := json.Unmarshal([]byte(value), &decoded); err != nil {
		t.Fatalf("decode fixture JSON: %v", err)
	}
	encoded, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("compact fixture JSON: %v", err)
	}
	return string(encoded)
}

func TestPublicationIDsForBusinessMatchesSlugNameAndPublicID(t *testing.T) {
	client := NewClient(
		WithHTTPClient(&http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			body := `<div id="app-data">` + testAppData("groupedFronts", "null", groupedFrontsFixture()) + `</div>`
			return htmlResponse(body), nil
		})}),
		WithLogger(discardLogger()),
	)

	for _, query := range []string{"SPAR", "spar", "603dfL"} {
		ids, err := client.PublicationIDsForBusiness(context.Background(), query)
		if err != nil {
			t.Fatalf("PublicationIDsForBusiness(%q) error = %v", query, err)
		}
		if !slices.Equal(ids, []string{"spar-current", "spar-next"}) {
			t.Fatalf("PublicationIDsForBusiness(%q) = %v", query, ids)
		}
	}
}

func groupedFrontsFixture() string {
	return `[
		["groceries", [
			{
				"category": "groceries",
				"business": {"publicId":"603dfL", "name":"SPAR", "slugs":["SPAR"]},
				"publications": [{"id":"spar-current", "label":"Uge 25"}, {"id":"spar-next", "label":"Uge 26"}]
			},
			{
				"category": "groceries",
				"business": {"publicId":"11deC", "name":"REMA 1000", "slugs":["REMA-1000"]},
				"publications": [{"id":"rema-current"}]
			}
		]]
	]`
}

func testAppData(keyName, params, data string) string {
	key := fmt.Sprintf(`["%s",%s]`, keyName, params)
	encodedKey := base64.StdEncoding.EncodeToString([]byte(key))
	return fmt.Sprintf(`<app-data data-key="%s" data-size="%d" data-status="success">%s</app-data>`, encodedKey, len(data), stdhtml.EscapeString(data))
}

func publicationIDsForBusinessFromIndex(index []BusinessPublicationIDs, query string) ([]string, error) {
	for _, item := range index {
		if businessMatches(item.Business, query) {
			return item.PublicationIDs, nil
		}
	}
	return nil, fmt.Errorf("business %q not found", query)
}

func htmlResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/html"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
