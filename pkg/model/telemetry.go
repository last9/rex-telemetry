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

// CallEdge represents a caller or callee edge in a pprof call graph.
type CallEdge struct {
	Function string  `json:"function"`
	Value    int64   `json:"value"`
	Pct      float64 `json:"pct"`
}

// ProfileSampleType describes one metric dimension in a pprof file (e.g. alloc_space / bytes).
type ProfileSampleType struct {
	Type  string `json:"type"`
	Unit  string `json:"unit"`
	Total int64  `json:"total"`
}

// ProfileNode represents one aggregated function in a pprof profile.
type ProfileNode struct {
	Function  string     `json:"function"`
	File      string     `json:"file,omitempty"`
	Line      int        `json:"line,omitempty"`
	FlatValue int64      `json:"flat_value"`
	CumValue  int64      `json:"cum_value"`
	FlatPct   float64    `json:"flat_pct"`
	CumPct    float64    `json:"cum_pct"`
	Unit      string     `json:"unit,omitempty"`
	Callers   []CallEdge `json:"callers,omitempty"`
	Callees   []CallEdge `json:"callees,omitempty"`
}

// ProfileData holds all decoded sample dimensions of a pprof file.
type ProfileData struct {
	SampleTypes []ProfileSampleType `json:"sample_types"`
	ActiveType  int                 `json:"active_type"`
	NodesByType [][]ProfileNode     `json:"nodes_by_type"`
}

// ServiceRow represents one service entry from Last9 get_service_summary.
type ServiceRow struct {
	Service        string  `json:"service"`
	Env            string  `json:"env"`
	RequestCount   int64   `json:"request_count"`
	ThroughputRPM  float64 `json:"throughput_rpm"`
	HTTP4xxCount   int64   `json:"http_4xx_count"`
	HTTP5xxCount   int64   `json:"http_5xx_count"`
	GRPCErrorCount int64   `json:"grpc_error_count"`
	URL            string  `json:"url,omitempty"`
}

// ExceptionRow represents one aggregated exception from Last9 get_exceptions.
type ExceptionRow struct {
	Count         int64  `json:"count"`
	Env           string `json:"deployment_environment"`
	ExceptionType string `json:"exception_type"`
	Fingerprint   string `json:"fingerprint"`
	ServiceName   string `json:"service_name"`
	SpanName      string `json:"span_name"`
	LastSeen      string `json:"last_seen,omitempty"`
	URL           string `json:"url,omitempty"`
}

// Selection is returned by io.last9.telemetry.selection.
type Selection struct {
	Kind        string        `json:"kind"` // span | trace | log | profile_node | service | exception | none
	Source      string        `json:"source,omitempty"`
	TraceID     string        `json:"trace_id,omitempty"`
	Span        *Span         `json:"span,omitempty"`
	Log         *LogRow       `json:"log,omitempty"`
	ProfileNode *ProfileNode  `json:"profile_node,omitempty"`
	Service     *ServiceRow   `json:"service,omitempty"`
	Exception   *ExceptionRow `json:"exception,omitempty"`
}

// Context is returned by io.last9.telemetry.context.
type Context struct {
	Flavor     string `json:"flavor"`
	View       string `json:"view"` // traces | logs | metrics | profile
	Source     string `json:"source,omitempty"`
	Service    string `json:"service,omitempty"`
	Query      string `json:"query,omitempty"`
	SampleType string `json:"sample_type,omitempty"`
	SortBy     string `json:"sort_by,omitempty"`
	RowCount   int    `json:"row_count"`
}
