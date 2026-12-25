package rpc

import (
	"context"
	"fmt"
	"net"
	"os"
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

func TestSocketPathLengthAndIsolation(t *testing.T) {
	// Verify Darwin 104-byte sun_path safety with a full Rex block UUID.
	p := SocketPathForBlock("block:01a2ab17-62d8-7810-b40c-de8f79b2ddbb")
	if len(p) >= maxUnixSocketPathBytes {
		t.Fatalf("socket path exceeds Darwin sun_path budget (%d bytes): %s", len(p), p)
	}

	// Use a short /tmp path so the test binds reliably on Darwin.
	sock := fmt.Sprintf("/tmp/rxt-test-%d.sock", time.Now().UnixNano())
	defer os.Remove(sock)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := &BlockState{Flavor: "io.last9.telemetry.explorer", View: "services"}

	errCh := make(chan error, 1)
	go func() { errCh <- ServeSocket(ctx, sock, st) }()

	// Wait until the first listener responds to a real RPC.
	ready := false
	for i := 0; i < 40; i++ {
		if raw, err := QuerySocket(sock, "context"); err == nil && strings.Contains(string(raw), "services") {
			ready = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !ready {
		t.Fatalf("first ServeSocket never became ready at %s", sock)
	}

	// Second ServeSocket on the same active path must fail without unlinking.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	if err := ServeSocket(ctx2, sock, st); err == nil || !strings.Contains(err.Error(), "already active") {
		t.Fatalf("expected 'already active' error, got: %v", err)
	}

	// Original listener must still respond after the rejected collision.
	if raw, err := QuerySocket(sock, "context"); err != nil || !strings.Contains(string(raw), "services") {
		t.Fatalf("original listener stopped responding after collision: raw=%q err=%v", string(raw), err)
	}

	// Non-socket regular files must never be deleted.
	regFile := filepath.Join(t.TempDir(), "keep.txt")
	if err := os.WriteFile(regFile, []byte("precious"), 0o600); err != nil {
		t.Fatalf("write regFile: %v", err)
	}
	if len(regFile) < maxUnixSocketPathBytes {
		if err := ServeSocket(ctx2, regFile, st); err == nil || !strings.Contains(err.Error(), "non-socket") {
			t.Fatalf("expected non-socket refusal, got: %v", err)
		}
		if data, err := os.ReadFile(regFile); err != nil || string(data) != "precious" {
			t.Fatalf("regular file was modified or removed: err=%v data=%q", err, string(data))
		}
	}

	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("first ServeSocket returned unexpected error on shutdown: %v", err)
	}

	// Live non-stream Unix datagram socket must never be unlinked.
	dgramSock := fmt.Sprintf("/tmp/rxt-dgram-%d.sock", time.Now().UnixNano())
	pc, err := net.ListenPacket("unixgram", dgramSock)
	if err != nil {
		t.Fatalf("listen unixgram: %v", err)
	}
	defer func() {
		_ = pc.Close()
		_ = os.Remove(dgramSock)
	}()
	if err := ServeSocket(ctx2, dgramSock, st); err == nil {
		t.Fatalf("expected error when unixgram listener occupies path")
	}
	if _, err := os.Lstat(dgramSock); err != nil {
		t.Fatalf("live unixgram socket was removed: %v", err)
	}
}
