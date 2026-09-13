# Tjek API

Go library for reading Tjek/etilbudsavis publication data, hotspot data, catalog PDFs, and cropped offer images.

## Install

```powershell
go get tjekapi
```

## SSR Publication IDs

The main SSR helper downloads `https://etilbudsavis.dk/butikker`, finds `<app-data>` elements, decodes their base64 `data-key` values, HTML-decodes their JSON payloads, and builds a company publication index. The businesses page is used because the root page can have a truncated SSR cache.

```go
ctx := context.Background()
client := tjekapi.NewClient()

ssr, err := client.FetchSSRData(ctx)
if err != nil {
    log.Fatal(err)
}

for _, item := range ssr.PublicationIDs {
    fmt.Println(item.Business.Name, item.PublicationIDs)
}
```

For a single business:

```go
ids, err := client.PublicationIDsForBusiness(ctx, "SPAR")
current, err := client.CurrentPublicationID(ctx, "SPAR")
```

## Hotspots and PDFs

```go
publicationID, err := client.CurrentPublicationID(ctx, "SPAR")
hotspots, err := client.FetchAllHotspots(ctx, publicationID)
pdfURL, err := client.PDFURLFromPublication(ctx, publicationID)
```

Use the `pdf` package when you want catalog downloads and cropped hotspot images:

```go
processor := pdf.NewProcessor()
err := processor.DownloadPDF(ctx, pdfURL, "work/catalog.pdf")
```

OCR is optional. The integration uses [PaddleOCR](https://github.com/PaddlePaddle/PaddleOCR)
through a long-lived Python worker, so
the models are loaded once and reused for all cropped images:

Use [uv](https://docs.astral.sh/uv/) to install the OCR runtime. The repository
commits both `pyproject.toml` and `uv.lock`, and `.python-version` pins the
environment to CPython 3.12.

```powershell
# Install uv once if it is not already installed.
winget install --id=astral-sh.uv -e

# Run these commands from the repository root.
uv python install 3.12
uv sync

# Verify the environment and print the interpreter used by uv.
uv run --locked python -c "import paddleocr, sys; print(sys.executable)"
```

For macOS and Linux, use the installation instructions in the
[uv documentation](https://docs.astral.sh/uv/getting-started/installation/).
`uv sync` creates `.venv` and installs the locked PaddlePaddle CPU and
PaddleOCR dependencies without requiring manual activation. `uv run` selects
the pinned Python version and synchronizes the environment when needed.

```go
processor := pdf.NewProcessor(pdf.WithPaddleOCR())
defer processor.Close()
```

The default PaddleOCR configuration is Danish (`da`) on the CPU (`cpu`). Use
`WithPaddleOCRLanguage`, `WithPaddleOCRDevice`, or `WithPaddleOCREngine` only
when overriding those defaults.

`PaddleOCRReader` invokes `python` by default. Use
`pdf.WithPaddleOCRPython("py", "-3")` or set `PADDLEOCR_PYTHON` when another
interpreter is needed. When using the uv environment from PowerShell, point
the worker at uv's interpreter before running the Go collector:

```powershell
$env:PADDLEOCR_PYTHON = (uv run --locked python -c "import sys; print(sys.executable)").Trim()
cd collector
go run . -out collected -ocr
```

PaddleOCR and its model files are required only when the first OCR request is
made. The default worker uses PaddleOCR's `paddle`
engine with document orientation, unwarping, and text-line orientation
disabled because catalog crops are already tightly rendered.

## Prej price comparison (web scraping, no API key)

`prej.go` scrapes the server-rendered prej.dk website instead of the
metered `api.prej.app` REST API, so there is no key, quota, or commercial
restriction to manage. Product pages already contain everything needed:

- `application/ld+json` Product block: name, brand, GTIN, image, category.
- Rendered `ul.price-list li.price-row` rows: per-chain price, quantity,
  unit price, `Tilbud slutter d. ...` offer badge, and last-seen text.
- The `PriceChart` `<astro-island>` `props` attribute: 30 days of
  per-chain/per-day history (`price` in øre plus `date`), encoded as
  Astro devalue `[tag, payload]` tuples (`[0, ...]` primitives/objects,
  `[1, ...]` arrays) which the parser revives into plain values.

```go
ctx := context.Background()
client := tjekapi.NewClient()

results, err := client.FetchPrejSearch(ctx, "tuborg grøn")
product, err := client.FetchPrejProduct(ctx, results[0].URL)

summaries := tjekapi.SummarizePrejHistory(product.History)
verdict := tjekapi.ComparePrejOffer(product, 4.00) // candidate Tjek/avis price
fmt.Println(verdict.IsGoodDeal, verdict.CheapestChain, verdict.PctAboveLowest)
```

Pure parsing helpers (`ParsePrejSearch`, `ParsePrejProductPage`,
`GroupPrejHistoryByChain`, `SummarizePrejHistory`, `ComparePrejOffer`,
`CheapestPrejPrice`) take HTML or already-fetched data so price-history
comparison is unit-testable without network access. Prej pages are
throttled under the `prej-website` endpoint (1 request/second by default).

## CLI Test Project

`cli/` is a separate Go module that uses this library through a local `replace`.

```powershell
cd cli
go run . publications -business SPAR
go run . current -business SPAR
go run . hotspots -publication <id>
go run . pdf-url -publication <id>
```

## Full Collector

`collector/` is a separate Go project for crawling all businesses and all publication IDs from the SSR business list. It writes a nested archive to disk:

```text
collected/
  manifest.json
  Business_publicId/
    data/business.json
    publicationId/
      catalog.pdf
      images/*.png
      data/publication.json
      data/hotspots.json
      data/offer_details.json
      data/offers.json
      data/manifest.json
```

Run it with:

```powershell
cd collector
go run . -out collected
```

Useful test flags:

```powershell
go run . -out sample -limit-businesses 1 -limit-publications 1
go run . -out data-only -skip-pdf -skip-images
```

Speed/concurrency knobs:

```powershell
go run . -out collected -publication-workers 16 -hotspot-workers 12 -offer-workers 12 -pdf-workers 16 -image-workers 24
```

Add `-ocr` to the collector command to enable PaddleOCR pack-size enrichment.
It defaults to the Danish language model and CPU execution:

```powershell
go run . -out collected -ocr
```

Rate limits are centralized in `ratelimit.go`. The default limiter is enabled for API calls, PDF downloads, Incito section calls, and Incito image downloads:

| Endpoint | Default |
| --- | --- |
| Website SSR pages | 1 request/second |
| etilbudsavis app-cache offer data | 4 requests/second |
| publication-viewer hotspots | 10 requests/second |
| catalog download lookup | 4 requests/second |
| Incito publication layout | 2 requests/second |
| Incito section layout | 8 requests/second |
| PDF files | 2 requests/second |
| image files | 16 requests/second |
| other endpoints | 4 requests/second |

Customize them by editing `DefaultRateLimits()` or by passing `tjekapi.WithRateLimits(...)` / `tjekapi.WithRateLimiter(...)`. Share the same limiter with `pdf.WithRateLimiter(...)` when you want one global throttle across the API client and PDF processor.

The collector uses each publication PDF as the image source, rendering/cropping the hotspot rectangles so the saved images come from the catalog pixels. PDF rendering is backed by a shared PDFium worker pool, defaulting to `GOMAXPROCS`, and the Tjek client also has concurrent hotspot-page and offer-detail batch fetchers.

Some stores, such as føtex, publish paged-only catalogs with no downloadable PDF: `v2/catalogs/{id}/download` answers HTTP 404 `PDF not found` and the catalog metadata carries `"pdf_url":null`. For those, `PDFURLFromPublication` returns `ErrPDFNotAvailable` (check with `IsPDFNotAvailable`) and the collector/workflow fall back to the per-page images from `v2/catalogs/{id}/pages`, cropping hotspot images from the downloaded `pages/` files with the same percentage coordinates used for PDFs. The collected manifest records `"source":"paged"` and the page paths in `pageImages`.

Some stores, such as Matas and Nazar, use Tjek's Incito HTML/layout format instead of a downloadable catalog PDF. When the PDF/hotspot path is empty or unavailable, the collector calls `v4/rpc/generate_incito_from_publication`, saves `data/incito.json`, converts Incito data into the same `hotspots.json`, `offer_details.json`, and `offers.json` shape, and downloads product images into the same `images/` folder. Matas-style Incito pages expose `tjek.offer.v1` product blocks directly. Nazar-style Incito pages expose embedded `generate_incito_from_publication_section` requests; the collector follows those section requests and synthesizes compatible offer records from section offer IDs, text, prices, and images.

Nested publication manifests are written as checkpoints. A resumed run skips complete publications, retries incomplete ones, and overwrites refreshed JSON/manifests without requiring you to delete the output folder. Use `-force` to deliberately re-fetch and replace already-complete PDFs and cropped PNGs.

Unit-price data comes from the etilbudsavis app-cache request shown in `har.txt`: `["offer",{"publicId":"..."}]` is posted to `https://etilbudsavis.dk/` and decoded into `OfferDetails`.
