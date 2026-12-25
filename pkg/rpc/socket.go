package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
)

const DefaultSocketPath = "/tmp/rex-telemetry.sock"

type Request struct {
	Method  string `json:"method"`
	View    string `json:"view,omitempty"`
	Service string `json:"service,omitempty"`
	TraceID string `json:"trace_id,omitempty"`
	SpanID  string `json:"span_id,omitempty"`
}

// ServeSocket exposes BlockState methods over a local Unix socket so agents in adjacent
// Rex panes can query live selection/context and drive the explorer's focus.
func ServeSocket(ctx context.Context, sockPath string, state *BlockState) error {
	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return fmt.Errorf("listen %s: %w", sockPath, err)
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
		_ = os.Remove(sockPath)
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		go handleConn(conn, state)
	}
}

func handleConn(conn net.Conn, state *BlockState) {
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		return
	}
	var req Request
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		_ = json.NewEncoder(conn).Encode(map[string]any{"error": err.Error()})
		return
	}

	var resp any
	switch req.Method {
	case "selected":
		resp = state.Selected()
	case "selection":
		resp = state.Selection()
	case "context":
		resp = state.Context()
	case "trace_waterfall":
		wf, err := state.TraceWaterfall(req.TraceID)
		if err != nil {
			resp = map[string]any{"error": err.Error()}
		} else {
			resp = wf
		}
	case "focus":
		cmd := FocusCommand{
			View:    req.View,
			Service: req.Service,
			TraceID: req.TraceID,
			SpanID:  req.SpanID,
		}
		state.RequestFocus(cmd)
		resp = map[string]any{"ok": true, "focused": cmd}
	default:
		resp = map[string]any{"error": "unknown method: " + req.Method}
	}
	_ = json.NewEncoder(conn).Encode(resp)
}

// QuerySocket calls a method on a running rex-block-telemetry view/explore instance.
func QuerySocket(sockPath, method string) ([]byte, error) {
	return CallSocket(sockPath, Request{Method: method})
}

// CallSocket sends a full Request payload over the local Unix socket.
func CallSocket(sockPath string, req Request) ([]byte, error) {
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("connect %s (is rex-block-telemetry explore/view running?): %w", sockPath, err)
	}
	defer conn.Close()
	payload, _ := json.Marshal(req)
	_, _ = conn.Write(append(payload, '\n'))
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return nil, err
	}
	return line, nil
}
