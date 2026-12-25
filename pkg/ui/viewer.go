package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/last9/rex-telemetry/pkg/rpc"
)

const (
	reset  = "\x1b[0m"
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	red    = "\x1b[38;5;203m"
	green  = "\x1b[38;5;78m"
	yellow = "\x1b[38;5;221m"
	cyan   = "\x1b[38;5;81m"
	gray   = "\x1b[38;5;244m"
	bgSel  = "\x1b[48;5;24m"
	white  = "\x1b[38;5;255m"
)

// RunInteractive launches a thin, zero-dependency keyboard-driven viewer (j/k, i, q)
// over BlockState. Swapped for Rex Block SDK rendering once the SDK is public.
func RunInteractive(state *rpc.BlockState) error {
	// Put terminal into raw cbreak mode via stty so we need zero external dependencies.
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
	buf := make([]byte, 3)

	for {
		render(state, showInspector)
		n, err := os.Stdin.Read(buf)
		if err != nil || n == 0 {
			return nil
		}
		b := buf[:n]
		switch {
		case b[0] == 'q' || b[0] == 3: // q or Ctrl-C
			return nil
		case b[0] == 'j' || (n == 3 && b[0] == 27 && b[1] == '[' && b[2] == 'B'):
			state.MoveSelection(1)
		case b[0] == 'k' || (n == 3 && b[0] == 27 && b[1] == '[' && b[2] == 'A'):
			state.MoveSelection(-1)
		case b[0] == 'i':
			showInspector = !showInspector
		}
	}
}

func render(state *rpc.BlockState, showInspector bool) {
	ctx := state.Context()
	sel := state.Selection()
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J")
	fmt.Fprintf(&b, "%s%sREX-TELEMETRY%s  %s[%s]%s  %s%s%s  %s(%d items)%s\n",
		bold, cyan, reset, yellow, ctx.View, reset, dim, ctx.Source, reset, gray, ctx.RowCount, reset)
	b.WriteString(gray + strings.Repeat("─", 92) + reset + "\n")

	switch ctx.View {
	case "traces":
		if len(state.Traces) > 0 {
			tr := state.Traces[state.SelectedIdx]
			maxDur := tr.DurationMS
			if maxDur <= 0 {
				maxDur = 1
			}
			for i, sp := range tr.Spans {
				barLen := int((sp.DurationMS / maxDur) * 24)
				if barLen < 1 {
					barLen = 1
				}
				col := cyan
				if sp.Status == "ERROR" {
					col = red
				}
				bar := col + strings.Repeat("█", barLen) + gray + strings.Repeat("░", 24-barLen) + reset
				prefix := "  "
				lineBg := ""
				if i == state.SelectedSpan {
					prefix = "▸ "
					lineBg = bgSel
				}
				fmt.Fprintf(&b, "%s%s%-36.36s %s %s%7.1fms%s  %s%s%s\n",
					lineBg, prefix, sp.Name, bar, col, sp.DurationMS, reset, gray, sp.Service, reset)
			}
		}
	case "logs":
		rows := state.FilteredLogs()
		start := 0
		if state.SelectedIdx > 14 {
			start = state.SelectedIdx - 14
		}
		for i := start; i < len(rows) && i < start+18; i++ {
			r := rows[i]
			col := green
			if r.Level == "ERROR" {
				col = red
			} else if r.Level == "WARN" {
				col = yellow
			}
			lineBg := ""
			prefix := "  "
			if i == state.SelectedIdx {
				lineBg = bgSel
				prefix = "▸ "
			}
			fmt.Fprintf(&b, "%s%s%s%-5s%s %s%-14.14s%s %s%.62s%s\n",
				lineBg, prefix, col, r.Level, reset, gray, r.Service, reset, white, r.Message, reset)
		}
	case "profile":
		for i, nd := range state.Profile {
			if i >= 18 {
				break
			}
			barLen := int((nd.CumPct / 100.0) * 20)
			if barLen < 1 {
				barLen = 1
			}
			lineBg := ""
			prefix := "  "
			if i == state.SelectedIdx {
				lineBg = bgSel
				prefix = "▸ "
			}
			fmt.Fprintf(&b, "%s%s%s%5.1f%%%s flat %s%5.1f%%%s cum  %s%s%s  %-34.34s %s%s:%d%s\n",
				lineBg, prefix, yellow, nd.FlatPct, reset, red, nd.CumPct, reset,
				red, strings.Repeat("█", barLen), reset, nd.Function, gray, nd.File, nd.Line, reset)
		}
	}

	if showInspector {
		b.WriteString("\n" + gray + strings.Repeat("─", 92) + reset + "\n")
		fmt.Fprintf(&b, "%s%sINSPECTOR%s  %s(live agent RPC: rex-block-telemetry selected)%s\n", bold, white, reset, dim, reset)
		raw, _ := json.MarshalIndent(sel, "  ", "  ")
		lines := strings.Split(string(raw), "\n")
		if len(lines) > 14 {
			lines = append(lines[:14], "  ...")
		}
		b.WriteString(dim + strings.Join(lines, "\n") + reset + "\n")
	}

	b.WriteString("\n" + gray + "j/k move  ·  i toggle inspector  ·  q quit" + reset)
	fmt.Print(b.String())
}
