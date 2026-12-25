package rpc

import (
	"fmt"
	"strings"

	"github.com/last9/rex-telemetry/pkg/model"
)

// BlockState holds one running block's live telemetry data and cursor selection.
// Both the UI renderer and Rex Block API methods read/write this struct.
type BlockState struct {
	Flavor       string
	View         string // traces | logs | metrics | profile
	Source       string
	Service      string
	Query        string
	Traces       []model.Trace
	Logs         []model.LogRow
	SelectedIdx  int
	SelectedSpan int
}

// Selection implements io.last9.telemetry.selection.
func (s *BlockState) Selection() model.Selection {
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
		filtered := s.FilteredLogs()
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
	default:
		return model.Selection{Kind: "none", Source: s.Source}
	}
}

// Context implements io.last9.telemetry.context.
func (s *BlockState) Context() model.Context {
	count := len(s.Traces)
	if s.View == "logs" {
		count = len(s.FilteredLogs())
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
	s.Query = strings.TrimSpace(query)
	if view != "" {
		s.View = view
	}
	s.SelectedIdx = 0
	s.SelectedSpan = 0
	if s.View == "logs" {
		return len(s.FilteredLogs())
	}
	return len(s.Traces)
}

// FilteredLogs returns logs matching the current Query substring (case-insensitive).
func (s *BlockState) FilteredLogs() []model.LogRow {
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
