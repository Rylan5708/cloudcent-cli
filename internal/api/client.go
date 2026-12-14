package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/OverloadBlitz/cloudcent-cli/internal/config"
)

const (
	APIBaseURL = "https://api.cloudcent.io"
	//APIBaseURL = "http://localhost:8080"
)

// Client is the CloudCent HTTP client. The API needs no key; it rate-limits each IP instead.
type Client struct {
	http *http.Client
}

// New creates a new Client.
func New() *Client {
	return &Client{http: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) doRequest(method, endpoint string, body io.Reader, contentType string) (int, []byte, error) {
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, data, nil
}

func (c *Client) get(endpoint string) (int, []byte, error) {
	return c.doRequest(http.MethodGet, endpoint, nil, "")
}

func (c *Client) post(endpoint string, payload any) (int, []byte, error) {
	var (
		body        io.Reader
		contentType string
	)
	if payload != nil {
		bodyBytes, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, fmt.Errorf("failed to marshal POST request body: %w", err)
		}
		body = bytes.NewReader(bodyBytes)
		contentType = "application/json"
	}

	return c.doRequest(http.MethodPost, endpoint, body, contentType)
}

// statusError describes a failed response, spelling out a 429 (rate limited or blocked) with when to retry.
func statusError(what string, status int, body []byte) error {
	if status == http.StatusTooManyRequests {
		var limited struct {
			Error      string `json:"error"`
			RetryAfter int    `json:"retry_after"`
		}
		_ = json.Unmarshal(body, &limited)
		msg := limited.Error
		if msg == "" {
			msg = "rate limited"
		}
		if limited.RetryAfter > 0 {
			return fmt.Errorf("%s: CloudCent API %s; try again in %s", what, msg, time.Duration(limited.RetryAfter)*time.Second)
		}
		return fmt.Errorf("%s: CloudCent API %s; try again later", what, msg)
	}
	return fmt.Errorf("%s (%d): %s", what, status, string(body))
}

// FetchPricing calls POST /pricing with the given filters.
func (c *Client) FetchPricing(products, regions []string, attrs map[string]string, prices []string) (*PricingAPIResponse, error) {
	params := url.Values{}
	for _, p := range products {
		parts := strings.SplitN(p, " ", 2)
		if len(parts) >= 1 && parts[0] != "" {
			params.Add("provider", parts[0])
		}
		if len(parts) == 2 && parts[1] != "" {
			params.Add("products", parts[1])
		}
	}
	for _, r := range regions {
		params.Add("region", r)
	}

	endpoint := APIBaseURL + "/pricing?" + params.Encode()
	status, respBytes, err := c.post(endpoint, PricingRequest{Attrs: attrs, Prices: prices})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to pricing API: %w", err)
	}

	if status == http.StatusNotFound {
		return &PricingAPIResponse{Data: []PricingItem{}, Total: 0}, nil
	}
	if status >= 300 {
		return nil, statusError("API request failed", status, respBytes)
	}

	var result PricingAPIResponse
	if err := json.Unmarshal(respBytes, &result); err != nil {
		preview := string(respBytes)
		if len(preview) > 500 {
			preview = preview[:500]
		}
		return nil, fmt.Errorf("failed to parse pricing response: %w (first 500 chars: %s)", err, preview)
	}
	return &result, nil
}

func (c *Client) FetchPricingBatch(requests BatchPricingRequest) (*BatchPricingApiResponse, error) {
	endpoint := APIBaseURL + "/pricing/batch"
	status, respBytes, err := c.post(endpoint, requests)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to batch pricing API: %w", err)
	}
	if status >= 300 {
		return nil, statusError("batch pricing request failed", status, respBytes)
	}

	var result BatchPricingApiResponse
	if err := json.Unmarshal(respBytes, &result); err != nil {
		preview := string(respBytes)
		if len(preview) > 500 {
			preview = preview[:500]
		}
		return nil, fmt.Errorf("failed to parse batch pricing response: %w (first 500 chars: %s)", err, preview)
	}
	return &result, nil
}

// DownloadMetadataGz downloads /pricing/metadata and saves as metadata.json.gz.
func (c *Client) DownloadMetadataGz() error {
	status, data, err := c.get(APIBaseURL + "/pricing/metadata")
	if err != nil {
		return fmt.Errorf("failed to download metadata: %w", err)
	}
	if status >= 300 {
		return statusError("failed to download metadata", status, data)
	}

	p, err := config.MetadataGzPath()
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// LoadMetadataFromFile reads and decompresses ~/.cloudcent/metadata.json.gz.
func LoadMetadataFromFile() (*MetadataResponse, error) {
	p, err := config.MetadataGzPath()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("metadata file not found — run 'cloudcent metadata refresh' first")
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("failed to open gzip metadata: %w", err)
	}
	defer gr.Close()

	var meta MetadataResponse
	if err := json.NewDecoder(gr).Decode(&meta); err != nil {
		return nil, fmt.Errorf("failed to parse metadata JSON: %w", err)
	}
	return &meta, nil
}
