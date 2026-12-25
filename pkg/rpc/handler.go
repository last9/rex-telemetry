package rpc

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/last9/rex-telemetry/pkg/model"
)

// FocusResult is sent back to the RPC caller after the explorer applies or rejects a FocusCommand.
type FocusResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// FocusCommand asks a live explorer pane to navigate to a view, service, trace, or span.
type FocusCommand struct {
	View     string           `json:"view,omitempty"`    // services | exceptions
	Service  string           `json:"service,omitempty"` // drill into this service's traces
	TraceID  string           `json:"trace_id,omitempty"`
	SpanID   string           `json:"span_id,omitempty"`
	Deadline time.Time        `json:"-"`
	Reply    chan FocusResult `json:"-"`
}

// Snapshot holds a complete view update published atomically under BlockState's mutex.
type Snapshot struct {
	View         string
	Source       string
	Service      string
	Query        string
	Traces       []model.Trace
	Logs         []model.LogRow
	Profile      []model.ProfileNode
	ProfileData  *model.ProfileData
	Services     []model.ServiceRow
	Exceptions   []model.ExceptionRow
	SelectedIdx  int
	SelectedSpan int
}

// BlockState holds one running block's live telemetry data and cursor selection.
// Both the UI renderer and Rex Block API methods read/write this struct under mu.
type BlockState struct {
	mu           sync.RWMutex
	Flavor       string
	View         string // traces | logs | metrics | profile | services | exceptions
	Source       string
	Service      string
	Query        string
	SortBy       string // cum | flat | name
	Traces       []model.Trace
	Logs         []model.LogRow
	Profile      []model.ProfileNode
	ProfileData  *model.ProfileData
	Services     []model.ServiceRow
	Exceptions   []model.ExceptionRow
	SelectedIdx  int
	SelectedSpan int
	focusCh      chan FocusCommand
}

// PublishSnapshot atomically replaces view state under the mutex, clearing stale fields from prior views.
func (s *BlockState) PublishSnapshot(snap Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.View = snap.View
	s.Source = snap.Source
	s.Service = snap.Service
	s.Query = snap.Query
	s.Traces = snap.Traces
	s.Logs = snap.Logs
	s.Profile = snap.Profile
	s.ProfileData = snap.ProfileData
	s.Services = snap.Services
	s.Exceptions = snap.Exceptions
	s.SelectedIdx = snap.SelectedIdx
	s.SelectedSpan = snap.SelectedSpan
}

// RegisterFocusConsumer enables focus RPCs and returns the channel for the explorer loop.
func (s *BlockState) RegisterFocusConsumer() <-chan FocusCommand {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.focusCh == nil {
		s.focusCh = make(chan FocusCommand, 8)
	}
	return s.focusCh
}

// RequestFocus queues a FocusCommand only if an explorer consumer is registered and the queue has room.
func (s *BlockState) RequestFocus(cmd FocusCommand) error {
	if cmd.View != "" && cmd.View != "services" && cmd.View != "exceptions" {
		return fmt.Errorf("invalid focus view %q (expected services or exceptions)", cmd.View)
	}
	if cmd.View == "" && cmd.Service == "" && cmd.TraceID == "" {
		return fmt.Errorf("focus requires at least one of view, service, or trace_id")
	}
	s.mu.RLock()
	ch := s.focusCh
	s.mu.RUnlock()
	if ch == nil {
		return fmt.Errorf("focus is only supported in explore mode")
	}
	select {
	case ch <- cmd:
		return nil
	default:
		return fmt.Errorf("focus command queue is full")
	}
}

// MoveSelection shifts the active cursor by delta, clamped to valid bounds.
func (s *BlockState) MoveSelection(delta int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.View {
	case "traces":
		if len(s.Traces) == 0 {
			return
		}
		spans := len(s.Traces[s.SelectedIdx].Spans)
		s.SelectedSpan = clamp(s.SelectedSpan+delta, 0, spans-1)
	case "logs":
		n := len(s.filteredLogsLocked())
		s.SelectedIdx = clamp(s.SelectedIdx+delta, 0, n-1)
	case "profile":
		n := len(s.filteredProfileLocked())
		s.SelectedIdx = clamp(s.SelectedIdx+delta, 0, n-1)
	}
}

// JumpTo sets the cursor to top (0) or bottom (last item).
func (s *BlockState) JumpTo(bottom bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !bottom {
		if s.View == "traces" {
			s.SelectedSpan = 0
		} else {
			s.SelectedIdx = 0
		}
		return
	}
	switch s.View {
	case "traces":
		if len(s.Traces) > 0 {
			s.SelectedSpan = max(0, len(s.Traces[s.SelectedIdx].Spans)-1)
		}
	case "logs":
		s.SelectedIdx = max(0, len(s.filteredLogsLocked())-1)
	case "profile":
		s.SelectedIdx = max(0, len(s.filteredProfileLocked())-1)
	}
}

// CycleSampleType switches to the next sample type in a multi-metric pprof file.
func (s *BlockState) CycleSampleType() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ProfileData == nil || len(s.ProfileData.SampleTypes) <= 1 {
		return
	}
	s.ProfileData.ActiveType = (s.ProfileData.ActiveType + 1) % len(s.ProfileData.SampleTypes)
	s.SelectedIdx = 0
}

// CycleSort switches profile sorting between cum -> flat -> name.
func (s *BlockState) CycleSort() {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.SortBy {
	case "", "cum":
		s.SortBy = "flat"
	case "flat":
		s.SortBy = "name"
	default:
		s.SortBy = "cum"
	}
	s.SelectedIdx = 0
}

// ActiveSampleType returns the currently selected pprof sample type metadata, if any.
func (s *BlockState) ActiveSampleType() *model.ProfileSampleType {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.ProfileData == nil || len(s.ProfileData.SampleTypes) == 0 {
		return nil
	}
	st := s.ProfileData.SampleTypes[s.ProfileData.ActiveType]
	return &st
}

// ActiveTrace returns a copy of the currently selected trace and active span index.
func (s *BlockState) ActiveTrace() (*model.Trace, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.SelectedIdx < 0 || s.SelectedIdx >= len(s.Traces) {
		return nil, 0
	}
	tr := s.Traces[s.SelectedIdx]
	return &tr, s.SelectedSpan
}

// Selection implements io.last9.telemetry.selection.
func (s *BlockState) Selection() model.Selection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	switch s.View {
	case "traces":
		if s.SelectedIdx < 0 || s.SelectedIdx >= len(s.Traces) {
			return model.Selection{Kind: "none", Source: s.Source}
		}
		tr := s.Traces[s.SelectedIdx]
		if s.SelectedSpan >= 0 && s.SelectedSpan < len(tr.Spans) {
			sp := tr.Spans[s.SelectedSpan]
			return model.Selection{
				Kind:    "span",
				Source:  s.Source,
				TraceID: tr.TraceID,
				Span:    &sp,
			}
		}
		return model.Selection{
			Kind:    "trace",
			Source:  s.Source,
			TraceID: tr.TraceID,
		}
	case "logs":
		filtered := s.filteredLogsLocked()
		if s.SelectedIdx < 0 || s.SelectedIdx >= len(filtered) {
			return model.Selection{Kind: "none", Source: s.Source}
		}
		row := filtered[s.SelectedIdx]
		return model.Selection{
			Kind:    "log",
			Source:  s.Source,
			TraceID: row.TraceID,
			Log:     &row,
		}
	case "profile":
		nodes := s.filteredProfileLocked()
		if s.SelectedIdx < 0 || s.SelectedIdx >= len(nodes) {
			return model.Selection{Kind: "none", Source: s.Source}
		}
		node := nodes[s.SelectedIdx]
		return model.Selection{
			Kind:        "profile_node",
			Source:      s.Source,
			ProfileNode: &node,
		}
	case "services":
		if s.SelectedIdx < 0 || s.SelectedIdx >= len(s.Services) {
			return model.Selection{Kind: "none", Source: s.Source}
		}
		svc := s.Services[s.SelectedIdx]
		return model.Selection{
			Kind:    "service",
			Source:  s.Source,
			Service: &svc,
		}
	case "exceptions":
		if s.SelectedIdx < 0 || s.SelectedIdx >= len(s.Exceptions) {
			return model.Selection{Kind: "none", Source: s.Source}
		}
		ex := s.Exceptions[s.SelectedIdx]
		return model.Selection{
			Kind:      "exception",
			Source:    s.Source,
			Exception: &ex,
		}
	default:
		return model.Selection{Kind: "none", Source: s.Source}
	}
}

// Selected implements Rex 1.1.0-preview.4's array-shaped `selected` convention.
func (s *BlockState) Selected() map[string]any {
	sel := s.Selection()
	if sel.Kind == "none" {
		return map[string]any{"items": []model.Selection{}}
	}
	return map[string]any{"items": []model.Selection{sel}}
}

// Context implements io.last9.telemetry.context.
func (s *BlockState) Context() model.Context {
	s.mu.RLock()
	defer s.mu.RUnlock()
	count := len(s.Traces)
	sampleType := ""
	sortBy := s.SortBy
	switch s.View {
	case "traces":
		if s.SelectedIdx >= 0 && s.SelectedIdx < len(s.Traces) && s.SelectedSpan >= 0 {
			count = len(s.Traces[s.SelectedIdx].Spans)
		}
	case "logs":
		count = len(s.filteredLogsLocked())
	case "profile":
		count = len(s.filteredProfileLocked())
		if sortBy == "" {
			sortBy = "cum"
		}
		if s.ProfileData != nil && len(s.ProfileData.SampleTypes) > 0 {
			st := s.ProfileData.SampleTypes[s.ProfileData.ActiveType]
			sampleType = st.Type + "/" + st.Unit
		}
	case "services":
		count = len(s.Services)
	case "exceptions":
		count = len(s.Exceptions)
	}
	return model.Context{
		Flavor:     s.Flavor,
		View:       s.View,
		Source:     s.Source,
		Service:    s.Service,
		Query:      s.Query,
		SampleType: sampleType,
		SortBy:     sortBy,
		RowCount:   count,
	}
}

// TraceWaterfall implements io.last9.telemetry.trace_waterfall.
func (s *BlockState) TraceWaterfall(traceID string) (*model.Trace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if traceID == "" {
		if s.SelectedIdx >= 0 && s.SelectedIdx < len(s.Traces) {
			tr := s.Traces[s.SelectedIdx]
			return &tr, nil
		}
		return nil, fmt.Errorf("no trace selected")
	}
	for i := range s.Traces {
		if s.Traces[i].TraceID == traceID {
			tr := s.Traces[i]
			return &tr, nil
		}
	}
	return nil, fmt.Errorf("trace %q not found", traceID)
}

// SetFilter implements io.last9.telemetry.set_filter.
func (s *BlockState) SetFilter(query, view string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Query = strings.TrimSpace(query)
	if view != "" {
		s.View = view
	}
	s.SelectedIdx = 0
	s.SelectedSpan = 0
	switch s.View {
	case "logs":
		return len(s.filteredLogsLocked())
	case "profile":
		return len(s.filteredProfileLocked())
	default:
		return len(s.Traces)
	}
}

// FilteredLogs returns logs matching the current Query substring (case-insensitive).
func (s *BlockState) FilteredLogs() []model.LogRow {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.filteredLogsLocked()
}

// FilteredProfile returns profile nodes for the active sample type, filtered and sorted.
func (s *BlockState) FilteredProfile() []model.ProfileNode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.filteredProfileLocked()
}

func (s *BlockState) filteredProfileLocked() []model.ProfileNode {
	var src []model.ProfileNode
	if s.ProfileData != nil && s.ProfileData.ActiveType < len(s.ProfileData.NodesByType) {
		src = s.ProfileData.NodesByType[s.ProfileData.ActiveType]
	} else {
		src = s.Profile
	}

	q := strings.ToLower(s.Query)
	out := make([]model.ProfileNode, 0, len(src))
	for _, nd := range src {
		if q == "" ||
			strings.Contains(strings.ToLower(nd.Function), q) ||
			strings.Contains(strings.ToLower(nd.File), q) {
			out = append(out, nd)
		}
	}

	sortBy := s.SortBy
	if sortBy == "" {
		sortBy = "cum"
	}
	sort.Slice(out, func(i, j int) bool {
		switch sortBy {
		case "flat":
			if out[i].FlatValue != out[j].FlatValue {
				return out[i].FlatValue > out[j].FlatValue
			}
			return out[i].CumValue > out[j].CumValue
		case "name":
			return out[i].Function < out[j].Function
		default:
			if out[i].CumValue != out[j].CumValue {
				return out[i].CumValue > out[j].CumValue
			}
			return out[i].FlatValue > out[j].FlatValue
		}
	})
	return out
}

func (s *BlockState) filteredLogsLocked() []model.LogRow {
	if s.Query == "" {
		return s.Logs
	}
	q := strings.ToLower(s.Query)
	out := make([]model.LogRow, 0, len(s.Logs))
	for _, row := range s.Logs {
		if strings.Contains(strings.ToLower(row.Message), q) ||
			strings.Contains(strings.ToLower(row.Level), q) ||
			strings.Contains(strings.ToLower(row.Service), q) ||
			strings.Contains(strings.ToLower(row.TraceID), q) {
			out = append(out, row)
		}
	}
	return out
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
