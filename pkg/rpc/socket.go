package rpc

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const maxUnixSocketPathBytes = 100 // Darwin sun_path is 104 bytes including NUL

// DefaultSocketDir returns a short per-user directory under /tmp so Unix socket paths
// always stay well under Darwin's 104-byte sun_path limit.
func DefaultSocketDir() string {
	return filepath.Join("/tmp", fmt.Sprintf("rxt-%d", os.Getuid()))
}

// SocketPathForBlock maps a Rex block ID to a deterministic short socket path.
func SocketPathForBlock(blockID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(blockID)))
	return filepath.Join(DefaultSocketDir(), "b-"+hex.EncodeToString(sum[:6])+".sock")
}

// InstanceSocketPath returns a unique, short socket path for the current pane/process.
func InstanceSocketPath() string {
	if explicit := strings.TrimSpace(os.Getenv("REX_TELEMETRY_SOCKET")); explicit != "" {
		return explicit
	}
	if blk := strings.TrimSpace(os.Getenv("REX_BLOCK")); blk != "" {
		return SocketPathForBlock(blk)
	}
	return filepath.Join(DefaultSocketDir(), fmt.Sprintf("p-%d.sock", os.Getpid()))
}

// ResolveClientSocket picks an explicit socket path, a specific Rex block ID,
// REX_TELEMETRY_SOCKET, or the single live socket in DefaultSocketDir.
func ResolveClientSocket(explicit, blockID string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if blockID != "" {
		return SocketPathForBlock(blockID), nil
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
		return "", fmt.Errorf("multiple viewers running (%s); pass --block, --socket, or set REX_TELEMETRY_SOCKET", strings.Join(live, ", "))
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
// non-socket files or any other live viewer's socket.
func ServeSocket(ctx context.Context, sockPath string, state *BlockState) error {
	if len(sockPath) >= maxUnixSocketPathBytes {
		return fmt.Errorf("socket path too long (%d bytes >= %d): %s", len(sockPath), maxUnixSocketPathBytes, sockPath)
	}
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o700); err != nil {
		return fmt.Errorf("mkdir socket dir: %w", err)
	}

	if info, err := os.Lstat(sockPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("refusing to remove non-socket path: %s", sockPath)
		}
		conn, derr := net.DialTimeout("unix", sockPath, 200*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			return fmt.Errorf("socket %s is already active in another viewer", sockPath)
		}
		if !errors.Is(derr, syscall.ECONNREFUSED) {
			return fmt.Errorf("refusing to remove socket %s (%v)", sockPath, derr)
		}
		if rerr := os.Remove(sockPath); rerr != nil {
			return fmt.Errorf("remove stale socket %s: %w", sockPath, rerr)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat %s: %w", sockPath, err)
	}

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return fmt.Errorf("listen %s: %w", sockPath, err)
	}
	_ = os.Chmod(sockPath, 0o600)

	go func() {
		<-ctx.Done()
		// UnixListener unlinks its own socket once on Close().
		_ = ln.Close()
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
		deadline := time.Now().Add(20 * time.Second)
		cmd := FocusCommand{
			View:     req.View,
			Service:  req.Service,
			TraceID:  req.TraceID,
			SpanID:   req.SpanID,
			Deadline: deadline,
			Reply:    replyCh,
		}
		if err := state.RequestFocus(cmd); err != nil {
			resp = map[string]any{"ok": false, "error": err.Error()}
		} else {
			timer := time.NewTimer(time.Until(deadline))
			defer timer.Stop()
			select {
			case res := <-replyCh:
				if !res.OK {
					resp = map[string]any{"ok": false, "error": res.Error}
				} else {
					resp = map[string]any{"ok": true, "applied": true, "focused": cmd}
				}
			case <-timer.C:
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
