package tjekapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"strconv"
	"strings"

	nethtml "golang.org/x/net/html"
)

// FetchSSRData downloads the businesses page and decodes every <app-data> SSR chunk.
func (c *Client) FetchSSRData(ctx context.Context) (*SSRData, error) {
	return c.FetchSSRDataFromURL(ctx, DefaultWebsiteURL)
}

// FetchSSRDataFromURL downloads a page and decodes every <app-data> SSR chunk.
func (c *Client) FetchSSRDataFromURL(ctx context.Context, pageURL string) (*SSRData, error) {
	body, err := c.executeText(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	ssrData, err := ParseSSRData(body)
	if err != nil {
		return nil, err
	}
	if len(ssrData.Publications) > 0 {
		return ssrData, nil
	}

	cacheData, err := c.FetchBusinessSSRDataFromAppCache(ctx)
	if err != nil {
		return ssrData, nil
	}
	if len(cacheData.Publications) == 0 {
		return ssrData, nil
	}
	return cacheData, nil
}

// ParseSSRData decodes app-data chunks and derives a publication index.
func ParseSSRData(document string) (*SSRData, error) {
	chunks, err := ParseAppDataChunks(document)
	if err != nil {
		return nil, err
	}

	publications, publicationErr := PublicationsFromAppData(chunks)
	if publicationErr != nil && !errors.Is(publicationErr, ErrAppDataKeyNotFound) {
		return nil, publicationErr
	}

	offers, offerErr := OfferReferencesFromAppData(chunks)
	if offerErr != nil && !errors.Is(offerErr, ErrAppDataKeyNotFound) {
		return nil, offerErr
	}

	publicationIDs := PublicationIDsByBusiness(publications)
	publicationIDs = mergeOfferPublicationIDs(publicationIDs, offers)

	return &SSRData{
		Chunks:          chunks,
		Publications:    publications,
		PublicationIDs:  publicationIDs,
		OfferReferences: offers,
	}, nil
}

// FetchBusinessSSRDataFromAppCache fetches the same groupedFronts chunk that /butikker needs.
func (c *Client) FetchBusinessSSRDataFromAppCache(ctx context.Context) (*SSRData, error) {
	results, err := c.FetchAppCache(ctx, []any{"groupedFronts", nil})
	if err != nil {
		return nil, err
	}
	return ParseAppCacheSSRData(results)
}

// ParseAppCacheSSRData derives SSRData from app-cache results.
func ParseAppCacheSSRData(results []AppCacheResult) (*SSRData, error) {
	chunks := make([]AppDataChunk, 0, len(results))
	for _, result := range results {
		chunks = append(chunks, AppDataChunk{
			Key:        result.Key,
			EncodedKey: result.EncodedKey,
			Status:     result.Status,
			Size:       len(result.Value),
			Data:       result.Value,
		})
	}

	publications, publicationErr := PublicationsFromAppData(chunks)
	if publicationErr != nil && !errors.Is(publicationErr, ErrAppDataKeyNotFound) {
		return nil, publicationErr
	}
	publicationIDs := PublicationIDsByBusiness(publications)

	return &SSRData{
		Chunks:         chunks,
		Publications:   publications,
		PublicationIDs: publicationIDs,
	}, nil
}

// ErrAppDataKeyNotFound means an expected SSR cache key is absent.
var ErrAppDataKeyNotFound = errors.New("app-data key not found")

// ParseAppDataChunks extracts app-data elements and decodes their base64 keys.
func ParseAppDataChunks(document string) ([]AppDataChunk, error) {
	root, err := nethtml.Parse(strings.NewReader(document))
	if err != nil {
		return nil, fmt.Errorf("parse HTML: %w", err)
	}

	chunks := make([]AppDataChunk, 0)
	var walk func(*nethtml.Node) error
	walk = func(node *nethtml.Node) error {
		if node.Type == nethtml.ElementNode && strings.EqualFold(node.Data, "app-data") {
			chunk, err := parseAppDataNode(node)
			if err != nil {
				return err
			}
			chunks = append(chunks, chunk)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}

	if err := walk(root); err != nil {
		return nil, err
	}
	if len(chunks) == 0 {
		return nil, errors.New("no app-data elements found")
	}
	return chunks, nil
}

func parseAppDataNode(node *nethtml.Node) (AppDataChunk, error) {
	encodedKey := attrValue(node, "data-key")
	if encodedKey == "" {
		return AppDataChunk{}, errors.New("app-data element is missing data-key")
	}

	key, err := parseAppDataKey(encodedKey)
	if err != nil {
		return AppDataChunk{}, err
	}

	size := 0
	if rawSize := attrValue(node, "data-size"); rawSize != "" {
		parsedSize, err := strconv.Atoi(rawSize)
		if err != nil {
			return AppDataChunk{}, fmt.Errorf("parse app-data size %q: %w", rawSize, err)
		}
		size = parsedSize
	}

	data := strings.TrimSpace(stdhtml.UnescapeString(nodeText(node)))
	if data == "" {
		data = "null"
	}

	return AppDataChunk{
		Key:        key,
		EncodedKey: encodedKey,
		Status:     attrValue(node, "data-status"),
		Size:       size,
		Data:       json.RawMessage(data),
	}, nil
}

func parseAppDataKey(encoded string) (AppDataKey, error) {
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return AppDataKey{}, fmt.Errorf("decode app-data key: %w", err)
	}

	var parts []json.RawMessage
	if err := json.Unmarshal(decoded, &parts); err != nil {
		return AppDataKey{}, fmt.Errorf("parse app-data key %q: %w", decoded, err)
	}
	if len(parts) == 0 {
		return AppDataKey{}, fmt.Errorf("app-data key %q is empty", decoded)
	}

	var name string
	if err := json.Unmarshal(parts[0], &name); err != nil {
		return AppDataKey{}, fmt.Errorf("parse app-data key name %q: %w", decoded, err)
	}

	var params json.RawMessage
	if len(parts) > 1 && string(parts[1]) != "null" {
		params = append(json.RawMessage(nil), parts[1]...)
	}

	return AppDataKey{
		Name:   name,
		Params: params,
		Raw:    append(json.RawMessage(nil), decoded...),
	}, nil
}

func attrValue(node *nethtml.Node, key string) string {
	for _, attr := range node.Attr {
		if strings.EqualFold(attr.Key, key) {
			return attr.Val
		}
	}
	return ""
}

func nodeText(node *nethtml.Node) string {
	var builder strings.Builder
	var walk func(*nethtml.Node)
	walk = func(current *nethtml.Node) {
		if current.Type == nethtml.TextNode {
			builder.WriteString(current.Data)
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return strings.TrimSpace(builder.String())
}
