package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/last9/rex-telemetry/pkg/mcp"
	"github.com/last9/rex-telemetry/pkg/model"
	"github.com/last9/rex-telemetry/pkg/rpc"
)

type explorerLevel int

const (
	levelServices explorerLevel = iota
	levelExceptions
	levelTraceList
	levelWaterfall
)

// RunExplorer launches a file-browser-style drill-down explorer over Last9 MCP:
//
//	[1] Services / [2] Exceptions  --Enter-->  Service Traces  --Enter-->  Trace Waterfall
//	Backspace / h navigates back up. Every level publishes atomic snapshots to BlockState.
func RunExplorer(client *mcp.Client, state *rpc.BlockState) error {
	raw := exec.Command("stty", "-icanon", "-echo", "min", "1")
	raw.Stdin = os.Stdin
	if err := raw.Run(); err != nil {
		return fmt.Errorf("stty raw: %w", err)
	}
	defer func() {
		restore := exec.Command("stty", "icanon", "echo")
		restore.Stdin = os.Stdin
		_ = restore.Run()
		fmt.Print("\x1b[?25h\x1b[?1049l")
	}()

	fmt.Print("\x1b[?1049h\x1b[?25l")

	var (
		level             = levelServices
		prevTop           = levelServices
		waterfallBack     = levelTraceList
		services          []model.ServiceRow
		exceptions        []model.ExceptionRow
		traceList         []model.Trace
		activeTrace       *model.Trace
		activeService     string
		cursor            = 0
		spanCursor        = 0
		query             = ""
		filterMode        = false
		showInspector     = true
		statusMsg         = "Loading services from Last9 MCP..."
	)

	syncRPC := func() {
		switch level {
		case levelServices:
			filtered := filterServices(services, query)
			state.PublishSnapshot(rpc.Snapshot{
				View:        "services",
				Source:      "last9-mcp://services",
				Query:       query,
				Services:    filtered,
				SelectedIdx: clampIdx(cursor, len(filtered)),
			})
		case levelExceptions:
			filtered := filterExceptions(exceptions, query)
			state.PublishSnapshot(rpc.Snapshot{
				View:        "exceptions",
				Source:      "last9-mcp://exceptions",
				Query:       query,
				Exceptions:  filtered,
				SelectedIdx: clampIdx(cursor, len(filtered)),
			})
		case levelTraceList:
			filtered := filterTraces(traceList, query)
			state.PublishSnapshot(rpc.Snapshot{
				View:         "traces",
				Source:       "last9-mcp://traces/" + activeService,
				Service:      activeService,
				Query:        query,
				Traces:       filtered,
				SelectedIdx:  clampIdx(cursor, len(filtered)),
				SelectedSpan: -1,
			})
		case levelWaterfall:
			if activeTrace != nil {
				state.PublishSnapshot(rpc.Snapshot{
					View:         "traces",
					Source:       "last9-mcp://trace/" + activeTrace.TraceID,
					Service:      activeTrace.Service,
					Traces:       []model.Trace{*activeTrace},
					SelectedIdx:  0,
					SelectedSpan: clampIdx(spanCursor, len(activeTrace.Spans)),
				})
			}
		}
	}

	draw := func() {
		syncRPC()
		renderExplorer(level, services, exceptions, traceList, activeTrace, activeService, cursor, spanCursor, query, filterMode, showInspector, statusMsg, state)
	}

	loadServices := func(ctx context.Context) error {
		statusMsg = "Fetching services from Last9 MCP..."
		draw()
		rows, err := client.ServiceSummary(ctx, 60, 30)
		if err != nil {
			statusMsg = "Error: " + err.Error()
			return err
		}
		services = rows
		level = levelServices
		prevTop = levelServices
		cursor = 0
		query = ""
		statusMsg = fmt.Sprintf("Loaded %d services (last 60m)", len(rows))
		return nil
	}

	loadExceptions := func(ctx context.Context) error {
		statusMsg = "Fetching exceptions from Last9 MCP..."
		draw()
		rows, err := client.Exceptions(ctx, 60, 30)
		if err != nil {
			statusMsg = "Error: " + err.Error()
			return err
		}
		exceptions = rows
		level = levelExceptions
		prevTop = levelExceptions
		cursor = 0
		query = ""
		statusMsg = fmt.Sprintf("Loaded %d exceptions (last 60m)", len(rows))
		return nil
	}

	loadTraces := func(ctx context.Context, svc string) error {
		statusMsg = fmt.Sprintf("Fetching traces for %s...", svc)
		draw()
		rows, err := client.ServiceTraces(ctx, svc, 60, 20)
		if err != nil {
			statusMsg = "Error: " + err.Error()
			return err
		}
		activeService = svc
		traceList = rows
		level = levelTraceList
		cursor = 0
		query = ""
		statusMsg = fmt.Sprintf("Loaded %d traces for %s", len(rows), svc)
		return nil
	}

	loadWaterfall := func(ctx context.Context, traceID, highlightSpanID string, backTo explorerLevel) error {
		statusMsg = fmt.Sprintf("Fetching waterfall for %s...", truncRight(traceID, 12))
		draw()
		tr, err := client.TraceWaterfall(ctx, traceID)
		if err != nil {
			statusMsg = "Error: " + err.Error()
			return err
		}
		if len(tr.Spans) == 0 {
			err := fmt.Errorf("trace %q has no spans", traceID)
			statusMsg = "Error: " + err.Error()
			return err
		}
		targetSpan := 0
		if highlightSpanID != "" {
			found := false
			for i, sp := range tr.Spans {
				if sp.SpanID == highlightSpanID {
					targetSpan = i
					found = true
					break
				}
			}
			if !found {
				err := fmt.Errorf("span %q not found in trace %q", highlightSpanID, traceID)
				statusMsg = "Error: " + err.Error()
				return err
			}
		}
		// Keep activeService bound to traceList; waterfall breadcrumb uses activeTrace.Service.
		activeTrace = tr
		waterfallBack = backTo
		level = levelWaterfall
		spanCursor = targetSpan
		statusMsg = fmt.Sprintf("Loaded %d spans (%s)", len(tr.Spans), formatDurationMS(tr.DurationMS))
		return nil
	}

	_ = loadServices(context.Background())

	keyCh := make(chan []byte, 32)
	go func() {
		buf := make([]byte, 32)
		var pending []byte
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil || n == 0 {
				if len(pending) > 0 {
					keyCh <- pending
				}
				close(keyCh)
				return
			}
			pending = append(pending, buf[:n]...)
			var keys [][]byte
			keys, pending = splitKeys(pending)
			for _, k := range keys {
				keyCh <- k
			}
		}
	}()

	focusCh := state.RegisterFocusConsumer()
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	for {
		draw()
		var b []byte
		select {
		case <-sigCh:
			return nil
		case cmd := <-focusCh:
			if !cmd.Deadline.IsZero() && time.Now().After(cmd.Deadline) {
				if cmd.Reply != nil {
					cmd.Reply <- rpc.FocusResult{OK: false, Error: "focus command expired before execution"}
				}
				continue
			}
			reqCtx := context.Background()
			var cancel context.CancelFunc
			if !cmd.Deadline.IsZero() {
				reqCtx, cancel = context.WithDeadline(reqCtx, cmd.Deadline)
			}
			filterMode = false
			var err error
			switch {
			case cmd.TraceID != "":
				back := level
				if back == levelWaterfall {
					back = waterfallBack
				}
				err = loadWaterfall(reqCtx, cmd.TraceID, cmd.SpanID, back)
				if err == nil {
					statusMsg = "Agent focused trace " + truncRight(cmd.TraceID, 12)
				}
			case cmd.Service != "":
				err = loadTraces(reqCtx, cmd.Service)
				if err == nil {
					statusMsg = "Agent focused service " + cmd.Service
				}
			case cmd.View == "exceptions":
				err = loadExceptions(reqCtx)
				if err == nil {
					statusMsg = "Agent focused Exceptions"
				}
			case cmd.View == "services":
				err = loadServices(reqCtx)
				if err == nil {
					statusMsg = "Agent focused Services"
				}
			default:
				err = fmt.Errorf("unsupported focus command")
				statusMsg = "Error: " + err.Error()
			}
			if cancel != nil {
				cancel()
			}
			syncRPC()
			if cmd.Reply != nil {
				if err != nil {
					cmd.Reply <- rpc.FocusResult{OK: false, Error: err.Error()}
				} else {
					cmd.Reply <- rpc.FocusResult{OK: true}
				}
			}
			continue
		case k, ok := <-keyCh:
			if !ok {
				return nil
			}
			b = k
		}
		n := len(b)

		if filterMode {
			switch {
			case b[0] == 3: // Ctrl-C always exits cleanly
				return nil
			case b[0] == 27: // Esc
				filterMode = false
			case b[0] == '\r' || b[0] == '\n':
				filterMode = false
			case b[0] == 127 || b[0] == 8:
				if len(query) > 0 {
					query = query[:len(query)-1]
					cursor = 0
				}
			case b[0] >= 32 && b[0] < 127:
				query += string(b[0])
				cursor = 0
			}
			continue
		}

		switch {
		case b[0] == 'q' || b[0] == 3:
			return nil
		case b[0] == '1':
			level = levelServices
			prevTop = levelServices
			query = ""
			cursor = 0
			if len(services) == 0 {
				_ = loadServices(context.Background())
			}
		case b[0] == '2':
			level = levelExceptions
			prevTop = levelExceptions
			query = ""
			cursor = 0
			if len(exceptions) == 0 {
				_ = loadExceptions(context.Background())
			}
		case b[0] == 'j' || (n >= 3 && b[0] == 27 && b[1] == '[' && b[2] == 'B'):
			if level == levelWaterfall {
				if activeTrace != nil {
					spanCursor = clampIdx(spanCursor+1, len(activeTrace.Spans))
				}
			} else {
				cursor = clampIdx(cursor+1, currentCount(level, services, exceptions, traceList, query))
			}
		case b[0] == 'k' || (n >= 3 && b[0] == 27 && b[1] == '[' && b[2] == 'A'):
			if level == levelWaterfall {
				if activeTrace != nil {
					spanCursor = clampIdx(spanCursor-1, len(activeTrace.Spans))
				}
			} else {
				cursor = clampIdx(cursor-1, currentCount(level, services, exceptions, traceList, query))
			}
		case b[0] == 4 || (n >= 4 && b[0] == 27 && b[1] == '[' && b[2] == '6' && b[3] == '~'): // Ctrl-D or PageDown
			if level == levelWaterfall {
				if activeTrace != nil {
					spanCursor = clampIdx(spanCursor+8, len(activeTrace.Spans))
				}
			} else {
				cursor = clampIdx(cursor+8, currentCount(level, services, exceptions, traceList, query))
			}
		case b[0] == 21 || (n >= 4 && b[0] == 27 && b[1] == '[' && b[2] == '5' && b[3] == '~'): // Ctrl-U or PageUp
			if level == levelWaterfall {
				if activeTrace != nil {
					spanCursor = clampIdx(spanCursor-8, len(activeTrace.Spans))
				}
			} else {
				cursor = clampIdx(cursor-8, currentCount(level, services, exceptions, traceList, query))
			}
		case b[0] == 'g':
			if level == levelWaterfall {
				spanCursor = 0
			} else {
				cursor = 0
			}
		case b[0] == 'G':
			if level == levelWaterfall && activeTrace != nil {
				spanCursor = max(0, len(activeTrace.Spans)-1)
			} else {
				cursor = max(0, currentCount(level, services, exceptions, traceList, query)-1)
			}
		case b[0] == '\r' || b[0] == '\n' || b[0] == 'l' || (n >= 3 && b[0] == 27 && b[1] == '[' && b[2] == 'C'):
			switch level {
			case levelServices:
				f := filterServices(services, query)
				if cursor >= 0 && cursor < len(f) {
					prevTop = levelServices
					_ = loadTraces(context.Background(), f[cursor].Service)
				}
			case levelExceptions:
				f := filterExceptions(exceptions, query)
				if cursor >= 0 && cursor < len(f) {
					prevTop = levelExceptions
					_ = loadTraces(context.Background(), f[cursor].ServiceName)
				}
			case levelTraceList:
				f := filterTraces(traceList, query)
				if cursor >= 0 && cursor < len(f) {
					_ = loadWaterfall(context.Background(), f[cursor].TraceID, "", levelTraceList)
				}
			}
		case b[0] == 127 || b[0] == 8 || b[0] == 'h' || (n == 1 && b[0] == 27) || (n >= 3 && b[0] == 27 && b[1] == '[' && b[2] == 'D'):
			switch level {
			case levelWaterfall:
				if waterfallBack == levelTraceList && len(traceList) > 0 {
					level = levelTraceList
					statusMsg = fmt.Sprintf("%s (%d traces)", activeService, len(traceList))
				} else {
					level = waterfallBack
					if level == levelTraceList {
						level = prevTop
					}
					query = ""
					cursor = 0
				}
			case levelTraceList:
				level = prevTop
				query = ""
				cursor = 0
			}
		case b[0] == '/':
			filterMode = true
		case b[0] == 'c':
			query = ""
			cursor = 0
		case b[0] == 'r':
			switch level {
			case levelServices:
				_ = loadServices(context.Background())
			case levelExceptions:
				_ = loadExceptions(context.Background())
			case levelTraceList:
				_ = loadTraces(context.Background(), activeService)
			case levelWaterfall:
				if activeTrace != nil {
					_ = loadWaterfall(context.Background(), activeTrace.TraceID, "", waterfallBack)
				}
			}
		case b[0] == 'i':
			showInspector = !showInspector
		}
	}
}

func renderExplorer(
	level explorerLevel,
	services []model.ServiceRow,
	exceptions []model.ExceptionRow,
	traceList []model.Trace,
	activeTrace *model.Trace,
	activeService string,
	cursor, spanCursor int,
	query string,
	filterMode, showInspector bool,
	statusMsg string,
	state *rpc.BlockState,
) {
	cols, rows := termSize()
	sep := gray + strings.Repeat("─", cols) + reset
	var lines []string

	// Top tabs + breadcrumb (guaranteed <= cols-1 visible columns)
	tab1Text, tab2Text := "[1] Services", "[2] Exceptions"
	brand := "LAST9 EXPLORER"
	if cols < 96 && (level == levelTraceList || level == levelWaterfall) {
		brand = "L9"
		tab1Text, tab2Text = "[1]Svc", "[2]Exc"
	}
	tab1 := dim + tab1Text + reset
	tab2 := dim + tab2Text + reset
	if level == levelServices {
		tab1 = bold + cyan + tab1Text + reset
	} else if level == levelExceptions {
		tab2 = bold + cyan + tab2Text + reset
	}
	usedCols := len([]rune(brand)) + 2 + len([]rune(tab1Text)) + 2 + len([]rune(tab2Text))

	var suffix string
	if level == levelTraceList {
		f := filterTraces(traceList, query)
		counter := fmt.Sprintf(" (%d/%d)", min(cursor+1, len(f)), len(f))
		avail := max(6, cols-1-usedCols-2-len([]rune(counter)))
		suffix = "  " + yellow + truncRight("› "+activeService+" › Traces", avail) + counter + reset
	} else if level == levelWaterfall && activeTrace != nil {
		svcLabel := activeTrace.Service
		if svcLabel == "" {
			svcLabel = activeService
		}
		counter := fmt.Sprintf(" (%d/%d)", min(spanCursor+1, len(activeTrace.Spans)), len(activeTrace.Spans))
		avail := max(6, cols-1-usedCols-2-len([]rune(counter)))
		suffix = "  " + yellow + truncRight("› "+svcLabel+" › "+truncRight(activeTrace.TraceID, 10), avail) + counter + reset
	} else if query != "" {
		avail := max(4, cols-1-usedCols-4)
		suffix = fmt.Sprintf("  %s/%s/%s", yellow, truncRight(query, avail), reset)
	}
	header := fmt.Sprintf("%s%s%s%s  %s  %s%s", bold, white, brand, reset, tab1, tab2, suffix)
	lines = append(lines, header, sep)

	inspectorBudget := 0
	if showInspector {
		inspectorBudget = 9
		if rows < 24 {
			inspectorBudget = 6
		}
	}
	listRows := max(4, rows-len(lines)-inspectorBudget-3)

	switch level {
	case levelServices:
		f := filterServices(services, query)
		svcW := max(12, cols-49)
		lines = append(lines, fmt.Sprintf("%s  %-*s %-12s %8s %8s %6s %6s%s",
			dim, svcW, "SERVICE", "ENV", "RPM", "REQS", "4XX", "5XX", reset))
		listRows--
		start := windowStart(cursor, len(f), listRows)
		for i := start; i < len(f) && i < start+listRows; i++ {
			r := f[i]
			prefix, bg := "  ", ""
			if i == cursor {
				prefix, bg = "▸ ", bgSel
			}
			c5 := gray
			if r.HTTP5xxCount > 0 {
				c5 = red
			}
			c4 := gray
			if r.HTTP4xxCount > 0 {
				c4 = yellow
			}
			lines = append(lines, fmt.Sprintf("%s%s%s%-*s%s %s%-12s%s %s%8.1f%s %8d %s%6d%s %s%6d%s",
				bg, prefix, white, svcW, truncRight(r.Service, svcW), reset,
				cyan, truncRight(r.Env, 12), reset,
				white, r.ThroughputRPM, reset, r.RequestCount,
				c4, r.HTTP4xxCount, reset, c5, r.HTTP5xxCount, reset))
		}

	case levelExceptions:
		f := filterExceptions(exceptions, query)
		rem := max(16, cols-40)
		typeW := rem / 2
		spanW := rem - typeW
		lines = append(lines, fmt.Sprintf("%s  %6s %-10s %-16s %-*s %s%s",
			dim, "COUNT", "ENV", "SERVICE", typeW, "EXCEPTION", "SPAN", reset))
		listRows--
		start := windowStart(cursor, len(f), listRows)
		for i := start; i < len(f) && i < start+listRows; i++ {
			r := f[i]
			prefix, bg := "  ", ""
			if i == cursor {
				prefix, bg = "▸ ", bgSel
			}
			lines = append(lines, fmt.Sprintf("%s%s%s%6d%s %s%-10s%s %s%-16s%s %s%-*s%s %s%s%s",
				bg, prefix, red, r.Count, reset,
				cyan, truncRight(r.Env, 10), reset,
				white, truncRight(r.ServiceName, 16), reset,
				yellow, typeW, truncRight(r.ExceptionType, typeW), reset,
				gray, truncRight(r.SpanName, spanW), reset))
		}

	case levelTraceList:
		f := filterTraces(traceList, query)
		opW := max(14, cols-36)
		lines = append(lines, fmt.Sprintf("%s  %9s %-6s %-*s %s%s",
			dim, "DURATION", "STATUS", opW, "OPERATION", "TRACE ID", reset))
		listRows--
		start := windowStart(cursor, len(f), listRows)
		for i := start; i < len(f) && i < start+listRows; i++ {
			tr := f[i]
			prefix, bg := "  ", ""
			if i == cursor {
				prefix, bg = "▸ ", bgSel
			}
			scol, stxt := green, "OK"
			if tr.HasError {
				scol, stxt = red, "ERROR"
			}
			lines = append(lines, fmt.Sprintf("%s%s%s%9s%s %s%-6s%s %s%-*s%s %s%s%s",
				bg, prefix, yellow, formatDurationMS(tr.DurationMS), reset,
				scol, stxt, reset,
				white, opW, truncRight(tr.RootSpan, opW), reset,
				gray, truncRight(tr.TraceID, 14), reset))
		}

	case levelWaterfall:
		if activeTrace != nil {
			maxDur := activeTrace.DurationMS
			if maxDur <= 0 {
				maxDur = 1
			}
			barW := min(22, max(10, cols/4))
			nameW := max(14, cols-barW-30)
			lines = append(lines, fmt.Sprintf("%s  %-*s %-*s %9s %s%s",
				dim, nameW, "SPAN", barW, "TIMING", "DURATION", "SERVICE", reset))
			listRows--
			start := windowStart(spanCursor, len(activeTrace.Spans), listRows)
			for i := start; i < len(activeTrace.Spans) && i < start+listRows; i++ {
				sp := activeTrace.Spans[i]
				barLen := max(1, int((sp.DurationMS/maxDur)*float64(barW)))
				col := cyan
				if sp.Status == "ERROR" {
					col = red
				}
				bar := col + strings.Repeat("█", barLen) + gray + strings.Repeat("░", barW-barLen) + reset
				prefix, bg := "  ", ""
				if i == spanCursor {
					prefix, bg = "▸ ", bgSel
				}
				lines = append(lines, fmt.Sprintf("%s%s%s%-*s%s %s %s%9s%s %s%s%s",
					bg, prefix, white, nameW, truncRight(sp.Name, nameW), reset,
					bar, col, formatDurationMS(sp.DurationMS), reset,
					gray, truncRight(sp.Service, 14), reset))
			}
		}
	}

	if showInspector {
		lines = append(lines, sep)
		lines = append(lines, fmt.Sprintf("%s%sINSPECTOR%s  %s(%s)%s", bold, white, reset, dim, truncRight(statusMsg, max(20, cols-20)), reset))
		raw, _ := json.MarshalIndent(state.Selection(), "  ", "  ")
		jlines := strings.Split(string(raw), "\n")
		limit := max(2, inspectorBudget-3)
		if len(jlines) > limit {
			jlines = append(jlines[:limit-1], "  …")
		}
		for _, jl := range jlines {
			lines = append(lines, dim+truncRight(jl, cols-1)+reset)
		}
	}

	for len(lines) < rows-1 {
		lines = append(lines, "")
	}
	if len(lines) > rows-1 {
		lines = lines[:rows-1]
	}

	var footer string
	if filterMode {
		footer = fmt.Sprintf("%s/%s%s%s  %s(Enter apply · Esc done)%s", yellow, white, query, reset, dim, reset)
	} else {
		footer = fmt.Sprintf("%sEnter open · Backspace/h back · 1/2 Services/Exceptions · j/k move · / filter · r refresh · i inspector · q quit%s", gray, reset)
	}
	lines = append(lines, truncRight(footer, cols-1))

	var out strings.Builder
	out.WriteString("\x1b[H")
	for i, l := range lines {
		out.WriteString(l)
		out.WriteString("\x1b[K")
		if i < len(lines)-1 {
			out.WriteByte('\n')
		}
	}
	out.WriteString("\x1b[J")
	fmt.Print(out.String())
}

// splitKeys parses all complete keystrokes and CSI escape sequences from buf,
// returning emitted keys and any trailing incomplete escape prefix.
func splitKeys(buf []byte) ([][]byte, []byte) {
	var keys [][]byte
	i := 0
	for i < len(buf) {
		if buf[i] != 27 {
			keys = append(keys, []byte{buf[i]})
			i++
			continue
		}
		// ESC at end of buffer: treat as lone ESC (most terminals send CSI in one write)
		if i+1 >= len(buf) {
			keys = append(keys, []byte{27})
			i++
			break
		}
		if buf[i+1] != '[' {
			keys = append(keys, []byte{27})
			i++
			continue
		}
		// CSI sequence: ESC [ <params/intermediates> <final byte 0x40..0x7e>
		j := i + 2
		for j < len(buf) && (buf[j] < 0x40 || buf[j] > 0x7e) {
			j++
		}
		if j >= len(buf) {
			// Incomplete CSI sequence; keep remainder for next read.
			rem := make([]byte, len(buf)-i)
			copy(rem, buf[i:])
			return keys, rem
		}
		seq := make([]byte, j-i+1)
		copy(seq, buf[i:j+1])
		keys = append(keys, seq)
		i = j + 1
	}
	return keys, nil
}

func formatDurationMS(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.2fs", ms/1000.0)
	}
	return fmt.Sprintf("%.1fms", ms)
}

func windowStart(cursor, total, visible int) int {
	if total <= visible {
		return 0
	}
	start := max(0, cursor-visible/2)
	if start+visible > total {
		start = max(0, total-visible)
	}
	return start
}

func clampIdx(v, n int) int {
	if n <= 0 {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v >= n {
		return n - 1
	}
	return v
}

func currentCount(level explorerLevel, s []model.ServiceRow, e []model.ExceptionRow, t []model.Trace, q string) int {
	switch level {
	case levelServices:
		return len(filterServices(s, q))
	case levelExceptions:
		return len(filterExceptions(e, q))
	case levelTraceList:
		return len(filterTraces(t, q))
	default:
		return 0
	}
}

func filterServices(in []model.ServiceRow, q string) []model.ServiceRow {
	if q == "" {
		return in
	}
	lq := strings.ToLower(q)
	var out []model.ServiceRow
	for _, r := range in {
		if strings.Contains(strings.ToLower(r.Service), lq) || strings.Contains(strings.ToLower(r.Env), lq) {
			out = append(out, r)
		}
	}
	return out
}

func filterExceptions(in []model.ExceptionRow, q string) []model.ExceptionRow {
	if q == "" {
		return in
	}
	lq := strings.ToLower(q)
	var out []model.ExceptionRow
	for _, r := range in {
		if strings.Contains(strings.ToLower(r.ServiceName), lq) ||
			strings.Contains(strings.ToLower(r.ExceptionType), lq) ||
			strings.Contains(strings.ToLower(r.SpanName), lq) {
			out = append(out, r)
		}
	}
	return out
}

func filterTraces(in []model.Trace, q string) []model.Trace {
	if q == "" {
		return in
	}
	lq := strings.ToLower(q)
	var out []model.Trace
	for _, tr := range in {
		if strings.Contains(strings.ToLower(tr.RootSpan), lq) || strings.Contains(strings.ToLower(tr.TraceID), lq) {
			out = append(out, tr)
		}
	}
	return out
}
