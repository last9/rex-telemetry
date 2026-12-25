package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/last9/rex-telemetry/pkg/last9"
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

func usage() {
	bin := filepath.Base(os.Args[0])
	fmt.Fprintf(os.Stderr, `Usage:
  %s inspect <file.otlp.json | file.jsonl | file.pprof>
  %s view    <file.otlp.json | file.jsonl | file.pprof>
  %s selected
  %s context
  %s promql  <promql-expression>
`, bin, bin, bin, bin, bin)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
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
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() { _ = rpc.ServeSocket(ctx, rpc.DefaultSocketPath, state) }()
		if err := ui.RunInteractive(state); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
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
