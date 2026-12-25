package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Client speaks MCP JSON-RPC 2.0 over Streamable HTTP (application/json and text/event-stream).
type Client struct {
	Endpoint         string
	Token            string
	RefreshToken     string
	TokenExchangeURL string
	HTTPClient       *http.Client

	mu          sync.Mutex
	sessionID   string
	initialized bool
	nextID      atomic.Int64
}

const defaultTokenExchangeURL = "https://app.last9.io/api/v4/oauth/access_token"

// NewFromEnv builds an MCP Client from LAST9_ORG (or LAST9_MCP_URL) and LAST9_REFRESH_TOKEN.
func NewFromEnv() (*Client, error) {
	endpoint := strings.TrimSpace(os.Getenv("LAST9_MCP_URL"))
	if endpoint == "" {
		if org := strings.TrimSpace(os.Getenv("LAST9_ORG")); org != "" {
			endpoint = fmt.Sprintf("https://app.last9.io/api/v4/organizations/%s/mcp", org)
		}
	}
	if endpoint == "" {
		return nil, fmt.Errorf("set LAST9_ORG (or LAST9_MCP_URL) and LAST9_REFRESH_TOKEN to connect to Last9 MCP")
	}
	return &Client{
		Endpoint:         endpoint,
		RefreshToken:     strings.TrimSpace(os.Getenv("LAST9_REFRESH_TOKEN")),
		TokenExchangeURL: defaultTokenExchangeURL,
		HTTPClient:       &http.Client{Timeout: 30 * time.Second},
	}, nil
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Initialize performs token exchange (if RefreshToken is set) and the MCP initialize handshake once.
func (c *Client) Initialize(ctx context.Context) error {
	c.mu.Lock()
	if c.initialized {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()

	if c.Token == "" && c.RefreshToken != "" {
		if err := c.exchangeRefreshToken(ctx); err != nil {
			return err
		}
	}

	params := map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "rex-telemetry",
			"version": "0.1.0",
		},
	}
	if _, err := c.call(ctx, "initialize", params); err != nil {
		return fmt.Errorf("mcp initialize: %w", err)
	}

	// Best-effort initialized notification
	_ = c.notify(ctx, "notifications/initialized", map[string]any{})

	c.mu.Lock()
	c.initialized = true
	c.mu.Unlock()
	return nil
}

func (c *Client) exchangeRefreshToken(ctx context.Context) error {
	exchangeURL := c.TokenExchangeURL
	if exchangeURL == "" {
		exchangeURL = defaultTokenExchangeURL
	}
	body, _ := json.Marshal(map[string]string{"refresh_token": c.RefreshToken})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, exchangeURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("exchange refresh token: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("refresh token exchange HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil || tok.AccessToken == "" {
		return fmt.Errorf("decode access_token from refresh token exchange")
	}
	c.mu.Lock()
	c.Token = tok.AccessToken
	c.mu.Unlock()
	return nil
}

// CallTool invokes a named MCP tool and returns its primary text payload.
func (c *Client) CallTool(ctx context.Context, name string, args map[string]any) (string, error) {
	if err := c.Initialize(ctx); err != nil {
		return "", err
	}
	if args == nil {
		args = map[string]any{}
	}
	raw, err := c.call(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return "", fmt.Errorf("mcp tools/call %s: %w", name, err)
	}

	var toolRes struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(raw, &toolRes); err != nil {
		return string(raw), nil
	}

	var texts []string
	for _, item := range toolRes.Content {
		if item.Text != "" {
			texts = append(texts, item.Text)
		}
	}
	joined := strings.Join(texts, "\n")
	if toolRes.IsError {
		return "", fmt.Errorf("mcp tool %s error: %s", name, joined)
	}
	return joined, nil
}

func (c *Client) notify(ctx context.Context, method string, params any) error {
	body, err := json.Marshal(rpcRequest{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	req, err := c.newHTTPRequest(ctx, body)
	if err != nil {
		return err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	body, err := json.Marshal(rpcRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, err
	}
	req, err := c.newHTTPRequest(ctx, body)
	if err != nil {
		return nil, err
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		c.mu.Lock()
		c.sessionID = sid
		c.mu.Unlock()
	}

	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	var envelope rpcResponse
	if strings.Contains(ct, "text/event-stream") {
		env, err := parseSSEResponse(resp.Body, id)
		if err != nil {
			return nil, err
		}
		envelope = env
	} else {
		if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
			return nil, fmt.Errorf("decode json-rpc: %w", err)
		}
		if envelope.ID != id {
			return nil, fmt.Errorf("json-rpc response id mismatch: got %d, want %d", envelope.ID, id)
		}
	}

	if envelope.Error != nil {
		return nil, fmt.Errorf("rpc error %d: %s", envelope.Error.Code, envelope.Error.Message)
	}
	return envelope.Result, nil
}

func (c *Client) newHTTPRequest(ctx context.Context, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	c.mu.Lock()
	sid := c.sessionID
	c.mu.Unlock()
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	return req, nil
}

func parseSSEResponse(r io.Reader, targetID int64) (rpcResponse, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var env rpcResponse
		if err := json.Unmarshal([]byte(data), &env); err != nil {
			continue
		}
		if env.ID == targetID {
			return env, nil
		}
	}
	if err := sc.Err(); err != nil {
		return rpcResponse{}, err
	}
	return rpcResponse{}, fmt.Errorf("no json-rpc response with id %d in SSE stream", targetID)
}
