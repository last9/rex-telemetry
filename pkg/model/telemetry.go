package model

// Span represents one normalized OpenTelemetry span.
type Span struct {
	TraceID      string         `json:"trace_id"`
	SpanID       string         `json:"span_id"`
	ParentSpanID string         `json:"parent_span_id,omitempty"`
	Name         string         `json:"name"`
	Service      string         `json:"service"`
	StartTimeNS  uint64         `json:"start_time_ns"`
	EndTimeNS    uint64         `json:"end_time_ns"`
	DurationMS   float64        `json:"duration_ms"`
	Status       string         `json:"status"` // OK | ERROR | UNSET
	Attributes   map[string]any `json:"attributes,omitempty"`
}

// Trace groups spans sharing a TraceID.
type Trace struct {
	TraceID    string  `json:"trace_id"`
	Service    string  `json:"service"`
	RootSpan   string  `json:"root_span"`
	DurationMS float64 `json:"duration_ms"`
	HasError   bool    `json:"has_error"`
	Spans      []Span  `json:"spans"`
}

// LogRow represents a single structured log entry (JSONL / ClickHouse).
type LogRow struct {
	Timestamp  string         `json:"timestamp,omitempty"`
	Level      string         `json:"level"`
	Service    string         `json:"service,omitempty"`
	Message    string         `json:"message"`
	TraceID    string         `json:"trace_id,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// ProfileNode represents one aggregated frame in a pprof profile.
type ProfileNode struct {
	Function string  `json:"function"`
	File     string  `json:"file,omitempty"`
	Line     int     `json:"line,omitempty"`
	FlatPct  float64 `json:"flat_pct"`
	CumPct   float64 `json:"cum_pct"`
}

// Selection is returned by io.last9.telemetry.selection.
type Selection struct {
	Kind        string       `json:"kind"` // span | trace | log | profile_node | none
	Source      string       `json:"source,omitempty"`
	TraceID     string       `json:"trace_id,omitempty"`
	Span        *Span        `json:"span,omitempty"`
	Log         *LogRow      `json:"log,omitempty"`
	ProfileNode *ProfileNode `json:"profile_node,omitempty"`
}

// Context is returned by io.last9.telemetry.context.
type Context struct {
	Flavor   string `json:"flavor"`
	View     string `json:"view"` // traces | logs | metrics | profile
	Source   string `json:"source,omitempty"`
	Service  string `json:"service,omitempty"`
	Query    string `json:"query,omitempty"`
	RowCount int    `json:"row_count"`
}
