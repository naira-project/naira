package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/naira-project/naira/catalog/internal/catalog"
)

const pageSize = 1000

func main() {
	if err := run(context.Background(), os.Args[1:], os.Getenv, http.DefaultClient); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type listNodesResponse struct {
	Nodes         []catalog.SnapshotNode `json:"nodes"`
	NextPageToken string                 `json:"nextPageToken"`
}

type listRelationsResponse struct {
	Relations     []catalog.SnapshotRelation `json:"relations"`
	NextPageToken string                     `json:"nextPageToken"`
}

func run(ctx context.Context, args []string, getenv func(string) string, client *http.Client) error {
	flags := flag.NewFlagSet("catalog-snapshot", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	baseURLFlag := flags.String("base-url", "", "Catalog API base URL ending in /v1")
	outputFlag := flags.String("output", "catalog/data/demo-snapshot.json", "Snapshot output file")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("parse arguments: %w", err)
	}
	if *baseURLFlag == "" {
		return errors.New("catalog API base URL is required with --base-url")
	}
	baseURL, err := normalizeBaseURL(*baseURLFlag)
	if err != nil {
		return fmt.Errorf("validate catalog API base URL: %w", err)
	}
	token := strings.TrimSpace(getenv("CATALOG_EXPORT_TOKEN"))
	if token == "" {
		return errors.New("CATALOG_EXPORT_TOKEN must contain a valid Bearer token")
	}
	if client == nil {
		return errors.New("HTTP client must not be nil")
	}

	nodes, err := fetchAll[catalog.SnapshotNode](ctx, client, baseURL, "/nodes", token, fetchNodePage)
	if err != nil {
		return fmt.Errorf("export nodes: %w", err)
	}
	relations, err := fetchAll[catalog.SnapshotRelation](ctx, client, baseURL, "/relations", token, fetchRelationPage)
	if err != nil {
		return fmt.Errorf("export relations: %w", err)
	}

	snapshot := catalog.Snapshot{
		Version:    1,
		ExportedAt: time.Now().UTC(),
		Source:     baseURL,
		Nodes:      nodes,
		Relations:  relations,
	}
	if err := writeSnapshot(*outputFlag, snapshot); err != nil {
		return fmt.Errorf("write catalog snapshot: %w", err)
	}
	fmt.Printf("Exported %d nodes and %d relations to %s\n", len(nodes), len(relations), *outputFlag)
	return nil
}

func normalizeBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil {
		return "", fmt.Errorf("parse URL: %w", err)
	}
	if (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", errors.New("must be an absolute http(s) URL ending in /v1")
	}
	if !strings.HasSuffix(parsed.Path, "/v1") {
		return "", errors.New("must end in /v1 (include any ingress path prefix)")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("must not contain a query or fragment")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func fetchAll[T any](ctx context.Context, client *http.Client, baseURL, endpoint, token string, fetchPage func(context.Context, *http.Client, string, string, string, string) ([]T, string, error)) ([]T, error) {
	items := make([]T, 0)
	seenTokens := make(map[string]struct{})
	pageToken := ""
	for {
		pageItems, nextPageToken, err := fetchPage(ctx, client, baseURL, endpoint, token, pageToken)
		if err != nil {
			return nil, err
		}
		items = append(items, pageItems...)
		if nextPageToken == "" {
			return items, nil
		}
		if _, exists := seenTokens[nextPageToken]; exists {
			return nil, errors.New("API returned a repeated page token")
		}
		seenTokens[nextPageToken] = struct{}{}
		pageToken = nextPageToken
	}
}

func fetchNodePage(ctx context.Context, client *http.Client, baseURL, endpoint, token, pageToken string) ([]catalog.SnapshotNode, string, error) {
	var page listNodesResponse
	if err := getPage(ctx, client, baseURL, endpoint, token, pageToken, &page); err != nil {
		return nil, "", err
	}
	return page.Nodes, page.NextPageToken, nil
}

func fetchRelationPage(ctx context.Context, client *http.Client, baseURL, endpoint, token, pageToken string) ([]catalog.SnapshotRelation, string, error) {
	var page listRelationsResponse
	if err := getPage(ctx, client, baseURL, endpoint, token, pageToken, &page); err != nil {
		return nil, "", err
	}
	return page.Relations, page.NextPageToken, nil
}

func getPage(ctx context.Context, client *http.Client, baseURL, endpoint, token, pageToken string, target any) error {
	query := url.Values{"pageSize": {fmt.Sprint(pageSize)}}
	if pageToken != "" {
		query.Set("pageToken", pageToken)
	}
	requestURL := baseURL + endpoint + "?" + query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("request %s: %w", endpoint, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 4096))
		if readErr != nil {
			return fmt.Errorf("read %s error response: %w", endpoint, readErr)
		}
		return fmt.Errorf("GET %s returned %s: %s", endpoint, response.Status, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		return fmt.Errorf("decode %s response: %w", endpoint, err)
	}
	return nil
}

func writeSnapshot(path string, snapshot catalog.Snapshot) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %q: %w", path, err)
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(snapshot); err != nil {
		_ = file.Close()
		return fmt.Errorf("encode JSON: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close %q: %w", path, err)
	}
	return nil
}
