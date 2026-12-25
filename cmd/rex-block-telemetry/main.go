package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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

func runInteractiveWithRPC(state *rpc.BlockState) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = rpc.ServeSocket(ctx, rpc.DefaultSocketPath, state) }()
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
  %s mcp overview
  %s mcp profile <service> [cpu|alloc|wall]
  %s mcp trace   <trace_id>
  %s selected
  %s context
  %s promql  <promql-expression>
`, bin, bin, bin, bin, bin, bin, bin, bin, bin)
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
		go func() { _ = rpc.ServeSocket(ctx, rpc.DefaultSocketPath, state) }()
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
		case "overview":
			text, err := client.WorkspaceOverview(context.Background())
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println(text)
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
		raw, err := rpc.QuerySocket(rpc.DefaultSocketPath, os.Args[1])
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
