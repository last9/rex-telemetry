package ui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/last9/rex-telemetry/pkg/model"
	"github.com/last9/rex-telemetry/pkg/rpc"
)

const (
	reset   = "\x1b[0m"
	bold    = "\x1b[1m"
	dim     = "\x1b[2m"
	red     = "\x1b[38;5;203m"
	green   = "\x1b[38;5;78m"
	yellow  = "\x1b[38;5;221m"
	cyan    = "\x1b[38;5;81m"
	magenta = "\x1b[38;5;177m"
	gray    = "\x1b[38;5;244m"
	bgSel   = "\x1b[48;5;24m"
	bgHot   = "\x1b[48;5;52m"
	white   = "\x1b[38;5;255m"
)

func termSize() (int, int) {
	cmd := exec.Command("stty", "size")
	cmd.Stdin = os.Stdin
	out, err := cmd.Output()
	if err != nil {
		return 100, 32
	}
	parts := strings.Fields(strings.TrimSpace(string(out)))
	if len(parts) != 2 {
		return 100, 32
	}
	rows, err1 := strconv.Atoi(parts[0])
	cols, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || cols < 40 || rows < 12 {
		return 100, 32
	}
	return cols, rows
}

// FormatValue formats pprof values using their real unit (bytes, nanoseconds, count).
func FormatValue(val int64, unit string) string {
	u := strings.ToLower(unit)
	switch u {
	case "bytes":
		switch {
		case val >= 1<<30:
			return fmt.Sprintf("%.1fGB", float64(val)/float64(1<<30))
		case val >= 1<<20:
			return fmt.Sprintf("%.1fMB", float64(val)/float64(1<<20))
		case val >= 1<<10:
			return fmt.Sprintf("%.1fKB", float64(val)/float64(1<<10))
		default:
			return fmt.Sprintf("%dB", val)
		}
	case "nanoseconds":
		switch {
		case val >= 1_000_000_000:
			return fmt.Sprintf("%.2fs", float64(val)/1e9)
		case val >= 1_000_000:
			return fmt.Sprintf("%.1fms", float64(val)/1e6)
		case val >= 1_000:
			return fmt.Sprintf("%.1fµs", float64(val)/1e3)
		default:
			return fmt.Sprintf("%dns", val)
		}
	default:
		switch {
		case val >= 1_000_000:
			return fmt.Sprintf("%.1fM", float64(val)/1e6)
		case val >= 1_000:
			return fmt.Sprintf("%.1fk", float64(val)/1e3)
		default:
			return fmt.Sprintf("%d", val)
		}
	}
}

func truncRight(s string, maxLen int) string {
	if maxLen <= 1 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-1]) + "…"
}

func truncLeft(s string, maxLen int) string {
	if maxLen <= 1 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return "…" + string(r[len(r)-(maxLen-1):])
}

func readSourceSnippet(file string, line int, radius int) ([]string, int) {
	if file == "" || line <= 0 {
		return nil, 0
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, 0
	}
	defer f.Close()

	start := line - radius
	if start < 1 {
		start = 1
	}
	end := line + radius
	var out []string
	sc := bufio.NewScanner(f)
	cur := 0
	for sc.Scan() {
		cur++
		if cur > end {
			break
		}
		if cur >= start {
			out = append(out, sc.Text())
		}
	}
	return out, start
}

// RunInteractive launches a responsive, zero-dependency keyboard viewer over BlockState.
func RunInteractive(state *rpc.BlockState) error {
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
	showInspector := true
	filterMode := false
	filterInput := state.Query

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

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	for {
		render(state, showInspector, filterMode, filterInput)
		var b []byte
		select {
		case <-sigCh:
			return nil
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
			case b[0] == 27: // Esc cancels filter typing
				filterMode = false
				filterInput = state.Query
			case b[0] == '\r' || b[0] == '\n':
				state.SetFilter(filterInput, "")
				filterMode = false
			case b[0] == 127 || b[0] == 8: // Backspace
				if len(filterInput) > 0 {
					filterInput = filterInput[:len(filterInput)-1]
					state.SetFilter(filterInput, "")
				}
			case b[0] >= 32 && b[0] < 127:
				filterInput += string(b[0])
				state.SetFilter(filterInput, "")
			}
			continue
		}

		switch {
		case b[0] == 'q' || b[0] == 3: // q or Ctrl-C
			return nil
		case b[0] == 'j' || (n >= 3 && b[0] == 27 && b[1] == '[' && b[2] == 'B'):
			state.MoveSelection(1)
		case b[0] == 'k' || (n >= 3 && b[0] == 27 && b[1] == '[' && b[2] == 'A'):
			state.MoveSelection(-1)
		case b[0] == 4: // Ctrl-D
			state.MoveSelection(8)
		case b[0] == 21: // Ctrl-U
			state.MoveSelection(-8)
		case b[0] == 'g':
			state.JumpTo(false)
		case b[0] == 'G':
			state.JumpTo(true)
		case b[0] == 's':
			state.CycleSort()
		case b[0] == 'v' || b[0] == '\t':
			state.CycleSampleType()
		case b[0] == '/':
			filterMode = true
			filterInput = state.Query
		case b[0] == 'c':
			filterInput = ""
			state.SetFilter("", "")
		case b[0] == 'i':
			showInspector = !showInspector
		}
	}
}

func render(state *rpc.BlockState, showInspector, filterMode bool, filterInput string) {
	cols, rows := termSize()
	ctx := state.Context()
	sel := state.Selection()
	sep := gray + strings.Repeat("─", cols) + reset

	var lines []string
	baseName := filepath.Base(ctx.Source)

	// Header
	header := fmt.Sprintf("%s%sREX-TELEMETRY%s  %s[%s]%s  %s%s%s",
		bold, cyan, reset, yellow, ctx.View, reset, white, baseName, reset)
	if ctx.View == "profile" {
		if st := state.ActiveSampleType(); st != nil {
			header += fmt.Sprintf("  %s%s%s (%s)", magenta, st.Type, reset, FormatValue(st.Total, st.Unit))
		}
		header += fmt.Sprintf("  %ssort:%s%s", gray, ctx.SortBy, reset)
	}
	if ctx.Query != "" {
		header += fmt.Sprintf("  %sfilter:/%s/%s", yellow, ctx.Query, reset)
	}
	curIdx := state.SelectedIdx + 1
	if ctx.View == "traces" {
		curIdx = state.SelectedSpan + 1
	}
	if ctx.RowCount == 0 {
		curIdx = 0
	}
	header += fmt.Sprintf("  %s(%d/%d)%s", gray, curIdx, ctx.RowCount, reset)
	lines = append(lines, header, sep)

	// Reserve space for inspector + footer
	inspectorBudget := 0
	if showInspector {
		inspectorBudget = 12
		if rows < 24 {
			inspectorBudget = 8
		}
	}
	listRows := rows - len(lines) - inspectorBudget - 2
	if listRows < 4 {
		listRows = 4
	}

	switch ctx.View {
	case "traces":
		if tr, spanIdx := state.ActiveTrace(); tr != nil {
			maxDur := tr.DurationMS
			if maxDur <= 0 {
				maxDur = 1
			}
			barW := min(24, max(10, cols/4))
			nameW := max(14, cols-barW-30)
			start := windowStart(spanIdx, len(tr.Spans), listRows)
			for i := start; i < len(tr.Spans) && i < start+listRows; i++ {
				sp := tr.Spans[i]
				barLen := max(1, int((sp.DurationMS/maxDur)*float64(barW)))
				col := cyan
				if sp.Status == "ERROR" {
					col = red
				}
				bar := col + strings.Repeat("█", barLen) + gray + strings.Repeat("░", barW-barLen) + reset
				prefix, bg := "  ", ""
				if i == spanIdx {
					prefix, bg = "▸ ", bgSel
				}
				lines = append(lines, fmt.Sprintf("%s%s%-*s %s %s%7.1fms%s %s%s%s",
					bg, prefix, nameW, truncRight(sp.Name, nameW), bar, col, sp.DurationMS, reset, gray, truncRight(sp.Service, 14), reset))
			}
		}

	case "logs":
		logRows := state.FilteredLogs()
		start := max(0, state.SelectedIdx-listRows/2)
		if start+listRows > len(logRows) {
			start = max(0, len(logRows)-listRows)
		}
		msgW := max(20, cols-26)
		for i := start; i < len(logRows) && i < start+listRows; i++ {
			r := logRows[i]
			col := green
			if r.Level == "ERROR" {
				col = red
			} else if r.Level == "WARN" {
				col = yellow
			}
			prefix, bg := "  ", ""
			if i == state.SelectedIdx {
				prefix, bg = "▸ ", bgSel
			}
			lines = append(lines, fmt.Sprintf("%s%s%s%-5s%s %s%-14s%s %s%s%s",
				bg, prefix, col, r.Level, reset, gray, truncRight(r.Service, 14), reset, white, truncRight(r.Message, msgW), reset))
		}

	case "profile":
		nodes := state.FilteredProfile()
		// Column header
		barW := 14
		if cols < 95 {
			barW = 8
		}
		locW := min(28, max(16, cols/4))
		fnW := max(18, cols-barW-locW-34)

		lines = append(lines, fmt.Sprintf("%s  %-14s %-14s %-*s %-*s %s%s",
			dim, "FLAT", "CUM", barW, "COST", fnW, "FUNCTION", "LOCATION", reset))
		listRows--

		start := max(0, state.SelectedIdx-listRows/2)
		if start+listRows > len(nodes) {
			start = max(0, len(nodes)-listRows)
		}
		for i := start; i < len(nodes) && i < start+listRows; i++ {
			nd := nodes[i]
			flatLen := int((nd.FlatPct / 100.0) * float64(barW))
			cumLen := max(1, int((nd.CumPct/100.0)*float64(barW)))
			if flatLen > cumLen {
				flatLen = cumLen
			}
			bar := red + strings.Repeat("█", flatLen) + yellow + strings.Repeat("▓", cumLen-flatLen) + gray + strings.Repeat("░", barW-cumLen) + reset

			flatStr := fmt.Sprintf("%6s %4.0f%%", FormatValue(nd.FlatValue, nd.Unit), nd.FlatPct)
			cumStr := fmt.Sprintf("%6s %4.0f%%", FormatValue(nd.CumValue, nd.Unit), nd.CumPct)
			locStr := ""
			if nd.File != "" {
				locStr = fmt.Sprintf("%s:%d", nd.File, nd.Line)
			}

			prefix, bg := "  ", ""
			if i == state.SelectedIdx {
				prefix, bg = "▸ ", bgSel
			}
			lines = append(lines, fmt.Sprintf("%s%s%s%-14s%s %s%-14s%s %s %s%-*s%s %s%s%s",
				bg, prefix,
				yellow, flatStr, reset,
				red, cumStr, reset,
				bar,
				white, fnW, truncRight(nd.Function, fnW), reset,
				gray, truncLeft(locStr, locW), reset))
		}
	}

	// Inspector Panel
	if showInspector {
		lines = append(lines, sep)
		if sel.Kind == "profile_node" && sel.ProfileNode != nil {
			lines = append(lines, renderProfileInspector(sel.ProfileNode, cols, inspectorBudget-2)...)
		} else {
			lines = append(lines, fmt.Sprintf("%s%sINSPECTOR%s  %s(agent RPC: rex-block-telemetry selected)%s", bold, white, reset, dim, reset))
			raw, _ := json.MarshalIndent(sel, "  ", "  ")
			jlines := strings.Split(string(raw), "\n")
			limit := max(3, inspectorBudget-3)
			if len(jlines) > limit {
				jlines = append(jlines[:limit-1], "  …")
			}
			for _, jl := range jlines {
				lines = append(lines, dim+truncRight(jl, cols)+reset)
			}
		}
	}

	// Pad to bottom & draw footer
	for len(lines) < rows-1 {
		lines = append(lines, "")
	}
	if len(lines) > rows-1 {
		lines = lines[:rows-1]
	}

	var footer string
	if filterMode {
		footer = fmt.Sprintf("%s/%s%s%s  %s(Enter apply · Esc cancel)%s", yellow, white, filterInput, reset, dim, reset)
	} else if ctx.View == "profile" {
		footer = fmt.Sprintf("%sj/k move · g/G top/end · v sample type · s sort · / filter · c clear · i inspector · q quit%s", gray, reset)
	} else {
		footer = fmt.Sprintf("%sj/k move · g/G top/end · / filter · c clear · i inspector · q quit%s", gray, reset)
	}
	lines = append(lines, truncRight(footer, cols))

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

func renderProfileInspector(nd *model.ProfileNode, cols, maxLines int) []string {
	var out []string
	out = append(out, fmt.Sprintf("%s%s%s%s  %sflat=%s (%.1f%%) · cum=%s (%.1f%%)%s",
		bold, white, truncRight(nd.Function, max(20, cols-44)), reset,
		yellow, FormatValue(nd.FlatValue, nd.Unit), nd.FlatPct, FormatValue(nd.CumValue, nd.Unit), nd.CumPct, reset))

	if len(nd.Callers) > 0 || len(nd.Callees) > 0 {
		var parts []string
		if len(nd.Callers) > 0 {
			c := nd.Callers[0]
			parts = append(parts, fmt.Sprintf("%s← caller:%s %s (%.0f%%)", cyan, reset, truncRight(c.Function, 28), c.Pct))
		}
		if len(nd.Callees) > 0 {
			c := nd.Callees[0]
			parts = append(parts, fmt.Sprintf("%s→ callee:%s %s (%.0f%%)", magenta, reset, truncRight(c.Function, 28), c.Pct))
		}
		out = append(out, "  "+strings.Join(parts, "   "))
	}

	if nd.File != "" {
		out = append(out, fmt.Sprintf("  %s%s:%d%s", gray, truncLeft(nd.File, max(20, cols-10)), nd.Line, reset))
		snippet, startLine := readSourceSnippet(nd.File, nd.Line, 2)
		for idx, code := range snippet {
			if len(out) >= maxLines {
				break
			}
			clean := strings.TrimLeft(strings.ReplaceAll(code, "\t", "  "), " ")
			ln := startLine + idx
			if ln == nd.Line {
				out = append(out, fmt.Sprintf("%s  %4d │ %s%s", bgHot+white, ln, truncRight(clean, max(20, cols-12)), reset))
			} else {
				out = append(out, fmt.Sprintf("%s  %4d │ %s%s", dim, ln, truncRight(clean, max(20, cols-12)), reset))
			}
		}
	}
	return out
}
