package rpc

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/last9/rex-telemetry/pkg/model"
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

func TestFocusRejectsUnsupportedAndFullQueue(t *testing.T) {
	st := &BlockState{View: "profile"}
	if err := st.RequestFocus(FocusCommand{View: "services"}); err == nil {
		t.Fatalf("expected error when no focus consumer is registered")
	}
	_ = st.RegisterFocusConsumer()
	if err := st.RequestFocus(FocusCommand{View: "bogus"}); err == nil {
		t.Fatalf("expected error on invalid view")
	}
	for i := 0; i < 8; i++ {
		if err := st.RequestFocus(FocusCommand{View: "services"}); err != nil {
			t.Fatalf("unexpected error on slot %d: %v", i, err)
		}
	}
	if err := st.RequestFocus(FocusCommand{View: "services"}); err == nil {
		t.Fatalf("expected full-queue error on 9th command")
	}
}

func TestPublishSnapshotRaceFreeAndSpanCount(t *testing.T) {
	spans := make([]model.Span, 60)
	for i := range spans {
		spans[i] = model.Span{TraceID: "t1", SpanID: "s", Name: "op"}
	}
	st := &BlockState{Flavor: "io.last9.telemetry.explorer"}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			st.PublishSnapshot(Snapshot{
				View:         "traces",
				Source:       "last9-mcp://trace/t1",
				Traces:       []model.Trace{{TraceID: "t1", Spans: spans}},
				SelectedIdx:  0,
				SelectedSpan: 59,
			})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_ = st.Selection()
			_ = st.Context()
		}
	}()
	wg.Wait()
	if got := st.Context().RowCount; got != 60 {
		t.Fatalf("expected RowCount 60 spans, got %d", got)
	}
}

func TestSocketRefusesClobberingLiveViewer(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "viewer.sock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := &BlockState{View: "services"}

	errCh := make(chan error, 1)
	go func() { errCh <- ServeSocket(ctx, sock, st) }()
	time.Sleep(50 * time.Millisecond)

	if err := ServeSocket(ctx, sock, st); err == nil {
		t.Fatalf("expected second ServeSocket on active path to fail instead of unlinking")
	}
	cancel()
	<-errCh
}
