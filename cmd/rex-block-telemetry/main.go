package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/last9/rex-telemetry/pkg/last9"
	"github.com/last9/rex-telemetry/pkg/mcp"
	"github.com/last9/rex-telemetry/pkg/model"
	"github.com/last9/rex-telemetry/pkg/parsers"
	"github.com/last9/rex-telemetry/pkg/rpc"
	"github.com/last9/rex-telemetry/pkg/ui"
)

func loadFile(path string) (*rpc.BlockState, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	state := &rpc.BlockState{
		Flavor: "io.last9.telemetry.viewer",
		Source: path,
	}

	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".pprof") || strings.HasSuffix(lower, ".pb.gz"):
		pd, err := parsers.ParsePprofFull(f)
		if err != nil {
			return nil, err
		}
		state.View = "profile"
		state.ProfileData = pd
		if len(pd.NodesByType) > 0 {
			state.Profile = pd.NodesByType[pd.ActiveType]
		}
	case strings.HasSuffix(lower, ".jsonl") || strings.HasSuffix(lower, ".ndjson"):
		rows, err := parsers.ParseJSONL(f)
		if err != nil {
			return nil, err
		}
		state.View = "logs"
		state.Logs = rows
	default:
		traces, err := parsers.ParseOTLPJSON(f)
		if err != nil {
			return nil, err
		}
		state.View = "traces"
		state.Traces = traces
	}
	return state, nil
}

func startSocketOrWarn(ctx context.Context, state *rpc.BlockState) {
	sock := rpc.InstanceSocketPath()
	go func() {
		if err := rpc.ServeSocket(ctx, sock, state); err != nil {
			fmt.Fprintf(os.Stderr, "rex-telemetry socket warning: %v\n", err)
		}
	}()
}

func runInteractiveWithRPC(state *rpc.BlockState) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startSocketOrWarn(ctx, state)
	if err := ui.RunInteractive(state); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func usage() {
	bin := filepath.Base(os.Args[0])
	fmt.Fprintf(os.Stderr, `Usage:
  %s explore                                              # interactive Last9 MCP browser (Services -> Traces -> Waterfall)
  %s inspect <file.otlp.json | file.jsonl | file.pprof>
  %s view    <file.otlp.json | file.jsonl | file.pprof>
  %s mcp status [--json]                                  # check Last9 MCP connection & workspace health
  %s mcp profile <service> [cpu|alloc|wall]
  %s mcp trace   <trace_id>
  %s selected
  %s context
  %s focus   [--service <svc>] [--trace <id> [--span <id>]] [--view services|exceptions]
  %s promql  <promql-expression>
`, bin, bin, bin, bin, bin, bin, bin, bin, bin, bin)
}

func printMCPStatus(endpoint string, latency time.Duration, raw string) {
	const (
		reset  = "\x1b[0m"
		bold   = "\x1b[1m"
		dim    = "\x1b[2m"
		green  = "\x1b[38;5;78m"
		yellow = "\x1b[38;5;221m"
		red    = "\x1b[38;5;203m"
		cyan   = "\x1b[38;5;81m"
		gray   = "\x1b[38;5;244m"
	)

	var ov struct {
		Environments []string `json:"environments"`
		Telemetry    struct {
			Logs    bool `json:"logs"`
			Traces  bool `json:"traces"`
			Metrics bool `json:"metrics"`
		} `json:"telemetry"`
		ServiceCount     int `json:"service_count"`
		AlertGroupCount  int `json:"alert_group_count"`
		FiringAlertCount int `json:"firing_alert_count"`
	}
	_ = json.Unmarshal([]byte(raw), &ov)

	sig := func(name string, ok bool) string {
		if ok {
			return green + name + " ✓" + reset
		}
		return gray + name + " –" + reset
	}
	fireCol := green
	if ov.FiringAlertCount > 0 {
		fireCol = yellow
	}
	if ov.FiringAlertCount >= 5 {
		fireCol = red
	}

	fmt.Printf("%s%s● Last9 MCP Connected%s  %s(%s)%s\n", bold, green, reset, dim, latency, reset)
	fmt.Printf("  %sEndpoint%s      %s\n", gray, reset, endpoint)
	if len(ov.Environments) > 0 {
		fmt.Printf("  %sEnvironments%s  %s%s%s\n", gray, reset, cyan, strings.Join(ov.Environments, ", "), reset)
	}
	fmt.Printf("  %sSignals%s       %s   %s   %s\n",
		gray, reset,
		sig("logs", ov.Telemetry.Logs),
		sig("traces", ov.Telemetry.Traces),
		sig("metrics", ov.Telemetry.Metrics))
	fmt.Printf("  %sWorkspace%s     %d services · %d alert groups · %s%d firing%s\n",
		gray, reset, ov.ServiceCount, ov.AlertGroupCount, fireCol, ov.FiringAlertCount, reset)
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}

func main() {
	loadDotEnv(".env")
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "explore":
		client, err := mcp.NewFromEnv()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		state := &rpc.BlockState{
			Flavor: "io.last9.telemetry.explorer",
			View:   "services",
			Source: "last9-mcp://services",
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		startSocketOrWarn(ctx, state)
		if err := ui.RunExplorer(client, state); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

	case "inspect":
		if len(os.Args) < 3 {
			usage()
			os.Exit(2)
		}
		state, err := loadFile(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out := map[string]any{
			"context":   state.Context(),
			"selection": state.Selection(),
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)

	case "view":
		if len(os.Args) < 3 {
			usage()
			os.Exit(2)
		}
		state, err := loadFile(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		runInteractiveWithRPC(state)

	case "mcp":
		if len(os.Args) < 3 {
			usage()
			os.Exit(2)
		}
		client, err := mcp.NewFromEnv()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		switch os.Args[2] {
		case "status", "overview":
			wantJSON := len(os.Args) >= 4 && os.Args[3] == "--json"
			start := time.Now()
			text, err := client.WorkspaceOverview(context.Background())
			if err != nil {
				if wantJSON {
					_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"connected": false, "endpoint": client.Endpoint, "error": err.Error()})
				} else {
					fmt.Fprintf(os.Stderr, "\x1b[38;5;203m● Last9 MCP Disconnected\x1b[0m  (%s)\n  Error: %v\n", client.Endpoint, err)
				}
				os.Exit(1)
			}
			elapsed := time.Since(start).Round(time.Millisecond)
			if wantJSON {
				var parsed any
				if json.Unmarshal([]byte(text), &parsed) == nil {
					enc := json.NewEncoder(os.Stdout)
					enc.SetIndent("", "  ")
					_ = enc.Encode(parsed)
				} else {
					fmt.Println(text)
				}
				return
			}
			printMCPStatus(client.Endpoint, elapsed, text)
		case "profile":
			if len(os.Args) < 4 {
				usage()
				os.Exit(2)
			}
			svc := os.Args[3]
			ptype := "cpu"
			if len(os.Args) >= 5 {
				ptype = os.Args[4]
			}
			pd, err := client.TopFunctions(context.Background(), svc, ptype, 60)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			state := &rpc.BlockState{
				Flavor:      "io.last9.telemetry.explorer",
				View:        "profile",
				Source:      fmt.Sprintf("last9-mcp://profile/%s/%s", svc, ptype),
				Service:     svc,
				ProfileData: pd,
			}
			if len(pd.NodesByType) > 0 {
				state.Profile = pd.NodesByType[pd.ActiveType]
			}
			runInteractiveWithRPC(state)
		case "trace":
			if len(os.Args) < 4 {
				usage()
				os.Exit(2)
			}
			tr, err := client.TraceWaterfall(context.Background(), os.Args[3])
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			state := &rpc.BlockState{
				Flavor:  "io.last9.telemetry.explorer",
				View:    "traces",
				Source:  fmt.Sprintf("last9-mcp://trace/%s", tr.TraceID),
				Service: tr.Service,
				Traces:  []model.Trace{*tr},
			}
			runInteractiveWithRPC(state)
		default:
			usage()
			os.Exit(2)
		}

	case "selected", "context":
		fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
		sockFlag := fs.String("socket", "", "explicit rex-telemetry socket path")
		blockFlag := fs.String("block", "", "target Rex block ID")
		_ = fs.Parse(os.Args[2:])
		sock, err := rpc.ResolveClientSocket(*sockFlag, *blockFlag)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		raw, err := rpc.QuerySocket(sock, os.Args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		var v any
		if json.Unmarshal(raw, &v) == nil {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(v)
		} else {
			fmt.Print(string(raw))
		}

	case "focus":
		fs := flag.NewFlagSet("focus", flag.ExitOnError)
		sockFlag := fs.String("socket", "", "explicit rex-telemetry socket path")
		blockFlag := fs.String("block", "", "target Rex block ID")
		view := fs.String("view", "", "switch top-level view: services | exceptions")
		svc := fs.String("service", "", "drill into live traces for service")
		traceID := fs.String("trace", "", "open live trace waterfall by trace_id")
		spanID := fs.String("span", "", "highlight span_id inside trace waterfall")
		_ = fs.Parse(os.Args[2:])
		if *view == "" && *svc == "" && *traceID == "" {
			fmt.Fprintln(os.Stderr, "provide at least one of --service, --trace, or --view")
			os.Exit(2)
		}
		sock, err := rpc.ResolveClientSocket(*sockFlag, *blockFlag)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		raw, err := rpc.CallSocket(sock, rpc.Request{
			Method:  "focus",
			View:    *view,
			Service: *svc,
			TraceID: *traceID,
			SpanID:  *spanID,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		var parsed map[string]any
		if json.Unmarshal(raw, &parsed) == nil {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(parsed)
			if ok, exists := parsed["ok"].(bool); exists && !ok {
				os.Exit(1)
			}
		} else {
			fmt.Print(string(raw))
		}

	case "promql":
		if len(os.Args) < 3 {
			usage()
			os.Exit(2)
		}
		client, err := last9.NewFromEnv()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		rows, err := client.InstantQuery(context.Background(), os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rows)

	default:
		usage()
		os.Exit(2)
	}
}
