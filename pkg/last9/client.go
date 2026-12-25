package last9

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Client queries a live Last9 workspace (SaaS or Glassbox BYOC) or standard Prometheus HTTP API.
type Client struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// SeriesSample represents one instant PromQL result row.
type SeriesSample struct {
	Metric map[string]string `json:"metric"`
	Value  float64           `json:"value"`
	Time   float64           `json:"time"`
}

// NewFromEnv builds a Client from LAST9_ENDPOINT / PROMETHEUS_URL and LAST9_API_KEY.
func NewFromEnv() (*Client, error) {
	base := strings.TrimRight(os.Getenv("LAST9_ENDPOINT"), "/")
	if base == "" {
		base = strings.TrimRight(os.Getenv("PROMETHEUS_URL"), "/")
	}
	if base == "" {
		return nil, fmt.Errorf("set LAST9_ENDPOINT or PROMETHEUS_URL to query live telemetry")
	}
	return &Client{
		BaseURL:    base,
		APIKey:     os.Getenv("LAST9_API_KEY"),
		HTTPClient: &http.Client{Timeout: 10 * time.Second},
	}, nil
}

// InstantQuery executes a PromQL instant query against /api/v1/query.
func (c *Client) InstantQuery(ctx context.Context, promql string) ([]SeriesSample, error) {
	endpoint := c.BaseURL + "/api/v1/query?query=" + url.QueryEscape(promql)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("promql request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("promql HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Data   struct {
			Result []struct {
				Metric map[string]string `json:"metric"`
				Value  []any             `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode promql response: %w", err)
	}
	if payload.Status != "success" {
		return nil, fmt.Errorf("promql error: %s", payload.Error)
	}

	out := make([]SeriesSample, 0, len(payload.Data.Result))
	for _, r := range payload.Data.Result {
		var ts, val float64
		if len(r.Value) >= 2 {
			if f, ok := r.Value[0].(float64); ok {
				ts = f
			}
			if s, ok := r.Value[1].(string); ok {
				val, _ = strconv.ParseFloat(s, 64)
			}
		}
		out = append(out, SeriesSample{
			Metric: r.Metric,
			Value:  val,
			Time:   ts,
		})
	}
	return out, nil
}
