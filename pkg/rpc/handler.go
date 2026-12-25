package rpc

import (
	"fmt"
	"strings"
	"sync"

	"github.com/last9/rex-telemetry/pkg/model"
)

// BlockState holds one running block's live telemetry data and cursor selection.
// Both the UI renderer and Rex Block API methods read/write this struct.
type BlockState struct {
	mu           sync.RWMutex
	Flavor       string
	View         string // traces | logs | metrics | profile
	Source       string
	Service      string
	Query        string
	Traces       []model.Trace
	Logs         []model.LogRow
	Profile      []model.ProfileNode
	SelectedIdx  int
	SelectedSpan int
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
		next := s.SelectedSpan + delta
		if next < 0 {
			next = 0
		}
		if next >= spans {
			next = spans - 1
		}
		s.SelectedSpan = next
	case "logs":
		n := len(s.filteredLogsLocked())
		if n == 0 {
			return
		}
		next := s.SelectedIdx + delta
		if next < 0 {
			next = 0
		}
		if next >= n {
			next = n - 1
		}
		s.SelectedIdx = next
	case "profile":
		n := len(s.Profile)
		if n == 0 {
			return
		}
		next := s.SelectedIdx + delta
		if next < 0 {
			next = 0
		}
		if next >= n {
			next = n - 1
		}
		s.SelectedIdx = next
	}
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
		if s.SelectedIdx < 0 || s.SelectedIdx >= len(s.Profile) {
			return model.Selection{Kind: "none", Source: s.Source}
		}
		node := s.Profile[s.SelectedIdx]
		return model.Selection{
			Kind:        "profile_node",
			Source:      s.Source,
			ProfileNode: &node,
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
	switch s.View {
	case "logs":
		count = len(s.filteredLogsLocked())
	case "profile":
		count = len(s.Profile)
	}
	return model.Context{
		Flavor:   s.Flavor,
		View:     s.View,
		Source:   s.Source,
		Service:  s.Service,
		Query:    s.Query,
		RowCount: count,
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
		return len(s.Profile)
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
