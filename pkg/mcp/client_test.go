package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMCPTopFunctionsAndTraceWaterfall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-mcp-token" {
			t.Fatalf("missing bearer token")
		}
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode req: %v", err)
		}
		w.Header().Set("Mcp-Session-Id", "sess-123")

		switch req.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"protocolVersion": "2025-03-26"},
			})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/call":
			params := req.Params.(map[string]any)
			tool := params["name"].(string)
			if tool == "get_top_functions" {
				// Test SSE stream response
				w.Header().Set("Content-Type", "text/event-stream")
				payload := `{"profile_type":"cpu","total_samples":500000000,"unit":"nanoseconds","functions":[{"function":"checkout.Process","file":"checkout/order.go","line":42,"self_samples":300000000,"total_samples":450000000,"self_percent":60.0,"total_percent":90.0}]}`
				resp, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"content": []map[string]any{{"type": "text", "text": payload}}},
				})
				_, _ = w.Write([]byte("event: message\ndata: " + string(resp) + "\n\n"))
			} else if tool == "get_trace_waterfall" {
				w.Header().Set("Content-Type", "application/json")
				payload := `{"data":{"trace_id":"4bf92f3577b34da6a3ce929d0e0e4736","duration_ms":412.5,"spans":[{"span_id":"s1","span_name":"POST /v1/checkout","service_name":"checkout-api","duration_ms":412.5,"status_code":"ERROR"}]}}`
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"content": []map[string]any{{"type": "text", "text": payload}}},
				})
			}
		}
	}))
	defer srv.Close()

	tokSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["refresh_token"] != "my-refresh-token" {
			t.Fatalf("unexpected refresh_token: %q", body["refresh_token"])
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "test-mcp-token"})
	}))
	defer tokSrv.Close()

	c := &Client{
		Endpoint:         srv.URL,
		RefreshToken:     "my-refresh-token",
		TokenExchangeURL: tokSrv.URL,
		HTTPClient:       srv.Client(),
	}

	pd, err := c.TopFunctions(context.Background(), "checkout-api", "cpu", 60)
	if err != nil {
		t.Fatalf("TopFunctions failed: %v", err)
	}
	if len(pd.NodesByType) != 1 || len(pd.NodesByType[0]) != 1 || pd.NodesByType[0][0].Function != "checkout.Process" {
		t.Fatalf("unexpected profile data: %+v", pd)
	}

	tr, err := c.TraceWaterfall(context.Background(), "4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("TraceWaterfall failed: %v", err)
	}
	if len(tr.Spans) != 1 || !tr.HasError || tr.Spans[0].Name != "POST /v1/checkout" {
		t.Fatalf("unexpected trace: %+v", tr)
	}
}

func TestMCPMismatchedIDRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		// Stream contains only a notification and a response for a different ID (999)
		_, _ = w.Write([]byte("data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\n"))
		_, _ = w.Write([]byte("data: {\"jsonrpc\":\"2.0\",\"id\":999,\"result\":{}}\n\n"))
	}))
	defer srv.Close()

	c := &Client{Endpoint: srv.URL, HTTPClient: srv.Client()}
	if err := c.Initialize(context.Background()); err == nil {
		t.Fatalf("expected error on mismatched SSE response ID, got nil")
	}
}
