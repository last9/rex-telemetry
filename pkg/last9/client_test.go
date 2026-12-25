package last9

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInstantQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatalf("missing bearer token")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": "success",
			"data": {
				"resultType": "vector",
				"result": [{
					"metric": {"__name__": "http_requests_total", "service": "checkout-api"},
					"value": [1735060000, "42.5"]
				}]
			}
		}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, APIKey: "test-token", HTTPClient: srv.Client()}
	rows, err := c.InstantQuery(context.Background(), `http_requests_total{service="checkout-api"}`)
	if err != nil {
		t.Fatalf("InstantQuery failed: %v", err)
	}
	if len(rows) != 1 || rows[0].Value != 42.5 || rows[0].Metric["service"] != "checkout-api" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
}
