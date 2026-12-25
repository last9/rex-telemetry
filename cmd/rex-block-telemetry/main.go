package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/last9/rex-telemetry/pkg/parsers"
	"github.com/last9/rex-telemetry/pkg/rpc"
)

func main() {
	if len(os.Args) < 3 || os.Args[1] != "inspect" {
		fmt.Fprintf(os.Stderr, "Usage: %s inspect <file.otlp.json | file.jsonl>\n", filepath.Base(os.Args[0]))
		os.Exit(2)
	}

	path := os.Args[2]
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open %s: %v\n", path, err)
		os.Exit(1)
	}
	defer f.Close()

	state := &rpc.BlockState{
		Flavor: "io.last9.telemetry.viewer",
		Source: path,
	}

	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".jsonl") || strings.HasSuffix(lower, ".ndjson") {
		rows, err := parsers.ParseJSONL(f)
		if err != nil {
			fmt.Fprintf(os.Stderr, "parse jsonl: %v\n", err)
			os.Exit(1)
		}
		state.View = "logs"
		state.Logs = rows
	} else {
		traces, err := parsers.ParseOTLPJSON(f)
		if err != nil {
			fmt.Fprintf(os.Stderr, "parse otlp json: %v\n", err)
			os.Exit(1)
		}
		state.View = "traces"
		state.Traces = traces
	}

	out := map[string]any{
		"context":   state.Context(),
		"selection": state.Selection(),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}
