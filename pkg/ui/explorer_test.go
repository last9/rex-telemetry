package ui

import (
	"bytes"
	"testing"
)

func TestSplitKeysCoalescedAndPartialCSI(t *testing.T) {
	// Two PageDown sequences in a single 8-byte read must produce 2 keys.
	keys, rem := splitKeys([]byte("\x1b[6~\x1b[6~"))
	if len(keys) != 2 || len(rem) != 0 {
		t.Fatalf("expected 2 keys and 0 remainder, got %d keys, rem=%q", len(keys), rem)
	}
	if !bytes.Equal(keys[0], []byte("\x1b[6~")) || !bytes.Equal(keys[1], []byte("\x1b[6~")) {
		t.Fatalf("unexpected keys: %q", keys)
	}

	// Partial CSI sequence at end of read must be retained and completed on next read.
	keys, rem = splitKeys([]byte("j\x1b[6"))
	if len(keys) != 1 || !bytes.Equal(keys[0], []byte("j")) || !bytes.Equal(rem, []byte("\x1b[6")) {
		t.Fatalf("unexpected partial split: keys=%q rem=%q", keys, rem)
	}
	keys, rem = splitKeys(append(rem, '~'))
	if len(keys) != 1 || !bytes.Equal(keys[0], []byte("\x1b[6~")) || len(rem) != 0 {
		t.Fatalf("unexpected completed split: keys=%q rem=%q", keys, rem)
	}
}
