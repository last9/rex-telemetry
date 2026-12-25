package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/last9/rex-telemetry/pkg/model"
	"github.com/last9/rex-telemetry/pkg/parsers"
)

// WorkspaceOverview calls Last9 MCP `get_workspace_overview`.
func (c *Client) WorkspaceOverview(ctx context.Context) (string, error) {
	return c.CallTool(ctx, "get_workspace_overview", map[string]any{})
}

// ServiceSummary calls Last9 MCP `get_service_summary`.
func (c *Client) ServiceSummary(ctx context.Context, lookbackMinutes, limit int) ([]model.ServiceRow, error) {
	if lookbackMinutes <= 0 {
		lookbackMinutes = 60
	}
	if limit <= 0 {
		limit = 30
	}
	text, err := c.CallTool(ctx, "get_service_summary", map[string]any{
		"lookback_minutes": lookbackMinutes,
		"limit":            limit,
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Rows []model.ServiceRow `json:"rows"`
	}
	if err := json.Unmarshal([]byte(extractJSON(text)), &payload); err != nil {
		return nil, fmt.Errorf("decode get_service_summary: %w", err)
	}
	for i := range payload.Rows {
		payload.Rows[i].Service = parsers.Sanitize(payload.Rows[i].Service)
		payload.Rows[i].Env = parsers.Sanitize(payload.Rows[i].Env)
	}
	return payload.Rows, nil
}

// Exceptions calls Last9 MCP `get_exceptions`.
func (c *Client) Exceptions(ctx context.Context, lookbackMinutes, limit int) ([]model.ExceptionRow, error) {
	if lookbackMinutes <= 0 {
		lookbackMinutes = 60
	}
	if limit <= 0 {
		limit = 30
	}
	text, err := c.CallTool(ctx, "get_exceptions", map[string]any{
		"lookback_minutes": lookbackMinutes,
		"limit":            limit,
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Exceptions []model.ExceptionRow `json:"exceptions"`
	}
	if err := json.Unmarshal([]byte(extractJSON(text)), &payload); err != nil {
		return nil, fmt.Errorf("decode get_exceptions: %w", err)
	}
	for i := range payload.Exceptions {
		payload.Exceptions[i].ServiceName = parsers.Sanitize(payload.Exceptions[i].ServiceName)
		payload.Exceptions[i].SpanName = parsers.Sanitize(payload.Exceptions[i].SpanName)
		payload.Exceptions[i].ExceptionType = parsers.Sanitize(payload.Exceptions[i].ExceptionType)
		payload.Exceptions[i].Env = parsers.Sanitize(payload.Exceptions[i].Env)
	}
	return payload.Exceptions, nil
}

// ServiceTraces calls Last9 MCP `get_service_traces` for one service.
func (c *Client) ServiceTraces(ctx context.Context, service string, lookbackMinutes, limit int) ([]model.Trace, error) {
	if lookbackMinutes <= 0 {
		lookbackMinutes = 60
	}
	if limit <= 0 {
		limit = 20
	}
	text, err := c.CallTool(ctx, "get_service_traces", map[string]any{
		"service_name":     service,
		"lookback_minutes": lookbackMinutes,
		"limit":            limit,
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data []struct {
			TraceID    string `json:"trace_id"`
			SpanID     string `json:"span_id"`
			SpanName   string `json:"span_name"`
			Service    string `json:"service_name"`
			DurationNS int64  `json:"duration"`
			StatusCode string `json:"status_code"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(extractJSON(text)), &payload); err != nil {
		return nil, fmt.Errorf("decode get_service_traces: %w", err)
	}
	traces := make([]model.Trace, 0, len(payload.Data))
	for _, d := range payload.Data {
		durMS := float64(d.DurationNS) / 1e6
		hasErr := strings.Contains(strings.ToUpper(d.StatusCode), "ERROR")
		status := "OK"
		if hasErr {
			status = "ERROR"
		}
		sp := model.Span{
			TraceID:    parsers.Sanitize(d.TraceID),
			SpanID:     parsers.Sanitize(d.SpanID),
			Name:       parsers.Sanitize(d.SpanName),
			Service:    parsers.Sanitize(d.Service),
			DurationMS: durMS,
			Status:     status,
		}
		traces = append(traces, model.Trace{
			TraceID:    sp.TraceID,
			Service:    sp.Service,
			RootSpan:   sp.Name,
			DurationMS: durMS,
			HasError:   hasErr,
			Spans:      []model.Span{sp},
		})
	}
	return traces, nil
}

// TopFunctions calls Last9 MCP `get_top_functions` and maps it into ProfileData
// so the interactive pprof viewer renders live Last9 continuous profiles identically.
func (c *Client) TopFunctions(ctx context.Context, service, profileType string, lookbackMinutes int) (*model.ProfileData, error) {
	if profileType == "" {
		profileType = "cpu"
	}
	if lookbackMinutes <= 0 {
		lookbackMinutes = 60
	}
	text, err := c.CallTool(ctx, "get_top_functions", map[string]any{
		"service":          service,
		"profile_type":     profileType,
		"lookback_minutes": lookbackMinutes,
		"limit":            50,
	})
	if err != nil {
		return nil, err
	}

	var payload struct {
		ProfileType  string `json:"profile_type"`
		TotalSamples int64  `json:"total_samples"`
		Unit         string `json:"unit"`
		Functions    []struct {
			Name         string  `json:"name"`
			Function     string  `json:"function"`
			File         string  `json:"file"`
			Line         int     `json:"line"`
			SelfSamples  int64   `json:"self_samples"`
			TotalSamples int64   `json:"total_samples"`
			SelfPercent  float64 `json:"self_percent"`
			TotalPercent float64 `json:"total_percent"`
		} `json:"functions"`
	}
	if err := json.Unmarshal([]byte(extractJSON(text)), &payload); err != nil {
		return nil, fmt.Errorf("decode get_top_functions: %w", err)
	}

	unit := payload.Unit
	if unit == "" {
		switch profileType {
		case "alloc":
			unit = "bytes"
		case "cpu", "wall":
			unit = "nanoseconds"
		default:
			unit = "count"
		}
	}

	nodes := make([]model.ProfileNode, 0, len(payload.Functions))
	for _, f := range payload.Functions {
		fn := f.Function
		if fn == "" {
			fn = f.Name
		}
		nodes = append(nodes, model.ProfileNode{
			Function:  parsers.Sanitize(fn),
			File:      parsers.Sanitize(f.File),
			Line:      f.Line,
			FlatValue: f.SelfSamples,
			CumValue:  f.TotalSamples,
			FlatPct:   f.SelfPercent,
			CumPct:    f.TotalPercent,
			Unit:      unit,
		})
	}

	return &model.ProfileData{
		SampleTypes: []model.ProfileSampleType{
			{Type: profileType, Unit: unit, Total: payload.TotalSamples},
		},
		ActiveType:  0,
		NodesByType: [][]model.ProfileNode{nodes},
	}, nil
}

// TraceWaterfall calls Last9 MCP `get_trace_waterfall` and maps it into model.Trace.
func (c *Client) TraceWaterfall(ctx context.Context, traceID string) (*model.Trace, error) {
	text, err := c.CallTool(ctx, "get_trace_waterfall", map[string]any{
		"trace_id": traceID,
	})
	if err != nil {
		return nil, err
	}

	var envelope struct {
		Data struct {
			TraceID    string  `json:"trace_id"`
			DurationMS float64 `json:"duration_ms"`
			Spans      []struct {
				SpanID       string         `json:"span_id"`
				ParentSpanID string         `json:"parent_span_id"`
				Operation    string         `json:"operation"`
				Name         string         `json:"span_name"`
				AltName      string         `json:"name"`
				Service      string         `json:"service_name"`
				AltService   string         `json:"service"`
				DurationMS   float64        `json:"duration_ms"`
				Depth        int            `json:"depth"`
				Status       string         `json:"status_code"`
				AltStatus    string         `json:"status"`
				Attributes   map[string]any `json:"attributes"`
			} `json:"spans"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(extractJSON(text)), &envelope); err != nil {
		return nil, fmt.Errorf("decode get_trace_waterfall: %w", err)
	}

	tr := &model.Trace{
		TraceID:    traceID,
		DurationMS: envelope.Data.DurationMS,
	}
	for _, raw := range envelope.Data.Spans {
		name := raw.Operation
		if name == "" {
			name = raw.Name
		}
		if name == "" {
			name = raw.AltName
		}
		if raw.Depth > 0 {
			indent := raw.Depth
			if indent > 6 {
				indent = 6
			}
			name = strings.Repeat("  ", indent) + "└ " + name
		}
		svc := raw.Service
		if svc == "" {
			svc = raw.AltService
		}
		status := strings.ToUpper(raw.Status)
		if status == "" {
			status = strings.ToUpper(raw.AltStatus)
		}
		if strings.Contains(status, "ERROR") {
			status = "ERROR"
			tr.HasError = true
		} else if status == "" {
			status = "OK"
		}
		if raw.DurationMS > tr.DurationMS {
			tr.DurationMS = raw.DurationMS
		}
		if raw.ParentSpanID == "" || tr.RootSpan == "" {
			tr.RootSpan = parsers.Sanitize(name)
			tr.Service = parsers.Sanitize(svc)
		}
		tr.Spans = append(tr.Spans, model.Span{
			TraceID:      traceID,
			SpanID:       parsers.Sanitize(raw.SpanID),
			ParentSpanID: parsers.Sanitize(raw.ParentSpanID),
			Name:         parsers.Sanitize(name),
			Service:      parsers.Sanitize(svc),
			DurationMS:   raw.DurationMS,
			Status:       status,
			Attributes:   raw.Attributes,
		})
	}
	return tr, nil
}

// extractJSON handles MCP tool text that may prefix a brief before a JSON object.
func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '{'); idx >= 0 {
		return s[idx:]
	}
	return s
}
