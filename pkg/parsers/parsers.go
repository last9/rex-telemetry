package parsers

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/last9/rex-telemetry/pkg/model"
)

// Sanitize strips ANSI/control characters so untrusted telemetry cannot inject escape sequences.
func Sanitize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\t' || r == ' ' || (!unicode.IsControl(r) && r != 0x1b) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type otlpPayload struct {
	ResourceSpans []struct {
		Resource struct {
			Attributes []otlpKV `json:"attributes"`
		} `json:"resource"`
		ScopeSpans []struct {
			Spans []struct {
				TraceID           string   `json:"traceId"`
				SpanID            string   `json:"spanId"`
				ParentSpanID      string   `json:"parentSpanId"`
				Name              string   `json:"name"`
				StartTimeUnixNano any      `json:"startTimeUnixNano"`
				EndTimeUnixNano   any      `json:"endTimeUnixNano"`
				Attributes        []otlpKV `json:"attributes"`
				Status            struct {
					Code any `json:"code"`
				} `json:"status"`
			} `json:"spans"`
		} `json:"scopeSpans"`
	} `json:"resourceSpans"`
}

type otlpKV struct {
	Key   string `json:"key"`
	Value struct {
		StringValue *string  `json:"stringValue"`
		IntValue    any      `json:"intValue"`
		DoubleValue *float64 `json:"doubleValue"`
		BoolValue   *bool    `json:"boolValue"`
	} `json:"value"`
}

func decodeOTLPVal(kv otlpKV) any {
	if kv.Value.StringValue != nil {
		return Sanitize(*kv.Value.StringValue)
	}
	if kv.Value.DoubleValue != nil {
		return *kv.Value.DoubleValue
	}
	if kv.Value.BoolValue != nil {
		return *kv.Value.BoolValue
	}
	if kv.Value.IntValue != nil {
		return kv.Value.IntValue
	}
	return nil
}

func parseUint64(v any) uint64 {
	switch t := v.(type) {
	case float64:
		if t > 0 {
			return uint64(t)
		}
	case string:
		u, _ := strconv.ParseUint(t, 10, 64)
		return u
	}
	return 0
}

func parseStatus(code any) string {
	switch v := code.(type) {
	case float64:
		if int(v) == 2 {
			return "ERROR"
		}
		if int(v) == 1 {
			return "OK"
		}
	case string:
		upper := strings.ToUpper(v)
		if strings.Contains(upper, "ERROR") {
			return "ERROR"
		}
		if strings.Contains(upper, "OK") {
			return "OK"
		}
	}
	return "UNSET"
}

// ParseOTLPJSON decodes an OTLP/JSON ExportTraceServiceRequest into grouped Traces.
func ParseOTLPJSON(r io.Reader) ([]model.Trace, error) {
	var payload otlpPayload
	if err := json.NewDecoder(r).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode otlp json: %w", err)
	}

	byTrace := make(map[string]*model.Trace)
	for _, rs := range payload.ResourceSpans {
		svc := "unknown"
		for _, attr := range rs.Resource.Attributes {
			if attr.Key == "service.name" && attr.Value.StringValue != nil {
				svc = Sanitize(*attr.Value.StringValue)
			}
		}
		for _, ss := range rs.ScopeSpans {
			for _, raw := range ss.Spans {
				startNS := parseUint64(raw.StartTimeUnixNano)
				endNS := parseUint64(raw.EndTimeUnixNano)
				var durMS float64
				if endNS >= startNS {
					durMS = float64(endNS-startNS) / 1e6
				}
				attrs := make(map[string]any, len(raw.Attributes))
				for _, kv := range raw.Attributes {
					if val := decodeOTLPVal(kv); val != nil {
						attrs[Sanitize(kv.Key)] = val
					}
				}
				status := parseStatus(raw.Status.Code)
				sp := model.Span{
					TraceID:      Sanitize(raw.TraceID),
					SpanID:       Sanitize(raw.SpanID),
					ParentSpanID: Sanitize(raw.ParentSpanID),
					Name:         Sanitize(raw.Name),
					Service:      svc,
					StartTimeNS:  startNS,
					EndTimeNS:    endNS,
					DurationMS:   durMS,
					Status:       status,
					Attributes:   attrs,
				}
				tr, ok := byTrace[sp.TraceID]
				if !ok {
					tr = &model.Trace{
						TraceID: sp.TraceID,
						Service: svc,
					}
					byTrace[sp.TraceID] = tr
				}
				tr.Spans = append(tr.Spans, sp)
				if sp.ParentSpanID == "" || tr.RootSpan == "" {
					tr.RootSpan = sp.Name
					tr.Service = sp.Service
				}
				if sp.DurationMS > tr.DurationMS {
					tr.DurationMS = sp.DurationMS
				}
				if status == "ERROR" {
					tr.HasError = true
				}
			}
		}
	}

	traces := make([]model.Trace, 0, len(byTrace))
	for _, tr := range byTrace {
		sort.Slice(tr.Spans, func(i, j int) bool {
			return tr.Spans[i].StartTimeNS < tr.Spans[j].StartTimeNS
		})
		traces = append(traces, *tr)
	}
	sort.Slice(traces, func(i, j int) bool {
		return traces[i].DurationMS > traces[j].DurationMS
	})
	return traces, nil
}

// ParseJSONL parses newline-delimited structured logs safely.
func ParseJSONL(r io.Reader) ([]model.LogRow, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var rows []model.LogRow
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			rows = append(rows, model.LogRow{
				Level:   "INFO",
				Message: Sanitize(line),
			})
			continue
		}
		row := model.LogRow{
			Timestamp:  firstString(raw, "timestamp", "ts", "time"),
			Level:      strings.ToUpper(firstString(raw, "level", "severity", "lvl")),
			Service:    firstString(raw, "service", "service.name", "app"),
			Message:    firstString(raw, "msg", "message", "body"),
			TraceID:    firstString(raw, "trace_id", "traceId"),
			Attributes: raw,
		}
		if row.Level == "" {
			row.Level = "INFO"
		}
		rows = append(rows, row)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan jsonl: %w", err)
	}
	return rows, nil
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return Sanitize(s)
			}
		}
	}
	return ""
}
