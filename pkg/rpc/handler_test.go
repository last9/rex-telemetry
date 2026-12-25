package rpc

import (
	"strings"
	"testing"

	"github.com/last9/rex-telemetry/pkg/parsers"
)

const sampleOTLP = `{
  "resourceSpans": [{
    "resource": {"attributes": [{"key": "service.name", "value": {"stringValue": "checkout-api"}}]},
    "scopeSpans": [{
      "spans": [
        {
          "traceId": "4bf92f3577b34da6a3ce929d0e0e4736",
          "spanId": "00f067aa0ba902b7",
          "name": "POST /v1/checkout",
          "startTimeUnixNano": "1700000000000000000",
          "endTimeUnixNano":   "1700000000450000000",
          "status": {"code": 2},
          "attributes": [{"key": "http.status_code", "value": {"intValue": 500}}]
        },
        {
          "traceId": "4bf92f3577b34da6a3ce929d0e0e4736",
          "spanId": "11a067aa0ba902b8",
          "parentSpanId": "00f067aa0ba902b7",
          "name": "SELECT inventory",
          "startTimeUnixNano": "1700000000010000000",
          "endTimeUnixNano":   "1700000000430000000",
          "status": {"code": 2},
          "attributes": [{"key": "code.filepath", "value": {"stringValue": "checkout/inventory.go"}}]
        }
      ]
    }]
  }]
}`

const sampleJSONL = `{"ts":"2026-12-24T17:00:01Z","level":"info","service":"checkout-api","msg":"started"}
{"ts":"2026-12-24T17:00:02Z","level":"error","service":"checkout-api","trace_id":"4bf92f3577b34da6a3ce929d0e0e4736","msg":"pool exhausted\u001b[31m"}`

func TestOTLPSelectionAndWaterfall(t *testing.T) {
	traces, err := parsers.ParseOTLPJSON(strings.NewReader(sampleOTLP))
	if err != nil {
		t.Fatalf("ParseOTLPJSON failed: %v", err)
	}
	if len(traces) != 1 || len(traces[0].Spans) != 2 {
		t.Fatalf("expected 1 trace with 2 spans, got %+v", traces)
	}

	st := &BlockState{
		Flavor:       "io.last9.telemetry.viewer",
		View:         "traces",
		Source:       "/tmp/prod.otlp.json",
		Traces:       traces,
		SelectedIdx:  0,
		SelectedSpan: 1,
	}

	sel := st.Selection()
	if sel.Kind != "span" || sel.Span == nil || sel.Span.Name != "SELECT inventory" {
		t.Fatalf("unexpected selection: %+v", sel)
	}
	if sel.Span.DurationMS < 419.0 || sel.Span.DurationMS > 421.0 {
		t.Fatalf("expected ~420ms span duration, got %v", sel.Span.DurationMS)
	}

	wf, err := st.TraceWaterfall("")
	if err != nil || len(wf.Spans) != 2 || !wf.HasError {
		t.Fatalf("unexpected waterfall: %+v, err=%v", wf, err)
	}
}

func TestJSONLFilterAndSanitize(t *testing.T) {
	rows, err := parsers.ParseJSONL(strings.NewReader(sampleJSONL))
	if err != nil {
		t.Fatalf("ParseJSONL failed: %v", err)
	}
	st := &BlockState{
		Flavor: "io.last9.telemetry.viewer",
		View:   "logs",
		Logs:   rows,
	}

	matched := st.SetFilter("error", "logs")
	if matched != 1 {
		t.Fatalf("expected 1 error row, got %d", matched)
	}
	sel := st.Selection()
	if sel.Kind != "log" || sel.Log == nil {
		t.Fatalf("expected log selection, got %+v", sel)
	}
	if strings.ContainsRune(sel.Log.Message, '\x1b') {
		t.Fatalf("escape sequence was not sanitized: %q", sel.Log.Message)
	}
}
