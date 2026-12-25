package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultSocketDir returns the per-user directory holding per-pane rex-telemetry sockets.
func DefaultSocketDir() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("rex-telemetry-%d", os.Getuid()))
}

// InstanceSocketPath returns a unique socket path for the current pane/process.
func InstanceSocketPath() string {
	if explicit := strings.TrimSpace(os.Getenv("REX_TELEMETRY_SOCKET")); explicit != "" {
		return explicit
	}
	dir := DefaultSocketDir()
	tag := fmt.Sprintf("pid-%d", os.Getpid())
	if blk := strings.TrimSpace(os.Getenv("REX_BLOCK")); blk != "" {
		clean := strings.NewReplacer(":", "_", "/", "_").Replace(blk)
		tag = clean
	}
	return filepath.Join(dir, tag+".sock")
}

// ResolveClientSocket picks an explicit socket, REX_TELEMETRY_SOCKET, or the single active socket
// in DefaultSocketDir (returning an error if multiple viewers are running without disambiguation).
func ResolveClientSocket(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if env := strings.TrimSpace(os.Getenv("REX_TELEMETRY_SOCKET")); env != "" {
		return env, nil
	}
	dir := DefaultSocketDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("no running rex-block-telemetry viewer found (dir %s: %w)", dir, err)
	}
	var live []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".sock") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if conn, err := net.DialTimeout("unix", p, 200*time.Millisecond); err == nil {
			_ = conn.Close()
			live = append(live, p)
		}
	}
	sort.Strings(live)
	switch len(live) {
	case 0:
		return "", fmt.Errorf("no running rex-block-telemetry viewer found in %s", dir)
	case 1:
		return live[0], nil
	default:
		return "", fmt.Errorf("multiple viewers running (%s); pass --socket PATH or set REX_TELEMETRY_SOCKET", strings.Join(live, ", "))
	}
}

type Request struct {
	Method  string `json:"method"`
	View    string `json:"view,omitempty"`
	Service string `json:"service,omitempty"`
	TraceID string `json:"trace_id,omitempty"`
	SpanID  string `json:"span_id,omitempty"`
}

// ServeSocket exposes BlockState methods over a per-pane Unix socket without clobbering
// any other running viewer's socket.
func ServeSocket(ctx context.Context, sockPath string, state *BlockState) error {
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o700); err != nil {
		return fmt.Errorf("mkdir socket dir: %w", err)
	}
	// Never unlink a socket owned by another live viewer.
	if conn, err := net.DialTimeout("unix", sockPath, 200*time.Millisecond); err == nil {
		_ = conn.Close()
		return fmt.Errorf("socket %s is already active in another viewer", sockPath)
	}
	_ = os.Remove(sockPath)

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return fmt.Errorf("listen %s: %w", sockPath, err)
	}
	_ = os.Chmod(sockPath, 0o600)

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
		_ = json.NewEncoder(conn).Encode(map[string]any{"ok": false, "error": err.Error()})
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
			resp = map[string]any{"ok": false, "error": err.Error()}
		} else {
			resp = wf
		}
	case "focus":
		replyCh := make(chan FocusResult, 1)
		cmd := FocusCommand{
			View:    req.View,
			Service: req.Service,
			TraceID: req.TraceID,
			SpanID:  req.SpanID,
			Reply:   replyCh,
		}
		if err := state.RequestFocus(cmd); err != nil {
			resp = map[string]any{"ok": false, "error": err.Error()}
		} else {
			select {
			case res := <-replyCh:
				if !res.OK {
					resp = map[string]any{"ok": false, "error": res.Error}
				} else {
					resp = map[string]any{"ok": true, "applied": true, "focused": cmd}
				}
			case <-time.After(20 * time.Second):
				resp = map[string]any{"ok": false, "error": "timed out waiting for explorer to apply focus"}
			}
		}
	default:
		resp = map[string]any{"ok": false, "error": "unknown method: " + req.Method}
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
