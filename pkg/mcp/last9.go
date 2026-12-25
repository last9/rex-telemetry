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
				Name         string         `json:"span_name"`
				AltName      string         `json:"name"`
				Service      string         `json:"service_name"`
				AltService   string         `json:"service"`
				DurationMS   float64        `json:"duration_ms"`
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
		name := raw.Name
		if name == "" {
			name = raw.AltName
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
