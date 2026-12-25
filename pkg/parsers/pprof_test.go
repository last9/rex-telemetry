package parsers

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"testing"
)

func appendVarintField(dst []byte, field uint64, val uint64) []byte {
	dst = binary.AppendUvarint(dst, (field<<3)|0)
	return binary.AppendUvarint(dst, val)
}

func appendBytesField(dst []byte, field uint64, val []byte) []byte {
	dst = binary.AppendUvarint(dst, (field<<3)|2)
	dst = binary.AppendUvarint(dst, uint64(len(val)))
	return append(dst, val...)
}

func TestParsePprofGzipped(t *testing.T) {
	// Build a minimal valid pprof protobuf with sample_type, 2 functions, and 1 sample.
	var profile []byte
	for _, s := range []string{"", "checkout.ProcessOrder", "checkout/order.go", "db.QueryInventory", "db/pool.go", "alloc_space", "bytes"} {
		profile = appendBytesField(profile, 6, []byte(s))
	}

	var vt []byte
	vt = appendVarintField(vt, 1, 5) // alloc_space
	vt = appendVarintField(vt, 2, 6) // bytes
	profile = appendBytesField(profile, 1, vt)

	var fn1 []byte
	fn1 = appendVarintField(fn1, 1, 1)
	fn1 = appendVarintField(fn1, 2, 1) // checkout.ProcessOrder
	fn1 = appendVarintField(fn1, 4, 2) // checkout/order.go
	profile = appendBytesField(profile, 5, fn1)

	var fn2 []byte
	fn2 = appendVarintField(fn2, 1, 2)
	fn2 = appendVarintField(fn2, 2, 3) // db.QueryInventory
	fn2 = appendVarintField(fn2, 4, 4) // db/pool.go
	profile = appendBytesField(profile, 5, fn2)

	var line1, loc1 []byte
	line1 = appendVarintField(line1, 1, 2)
	line1 = appendVarintField(line1, 2, 45)
	loc1 = appendVarintField(loc1, 1, 10)
	loc1 = appendBytesField(loc1, 4, line1)
	profile = appendBytesField(profile, 4, loc1)

	var line2, loc2 []byte
	line2 = appendVarintField(line2, 1, 1)
	line2 = appendVarintField(line2, 2, 18)
	loc2 = appendVarintField(loc2, 1, 11)
	loc2 = appendBytesField(loc2, 4, line2)
	profile = appendBytesField(profile, 4, loc2)

	var sample []byte
	sample = appendVarintField(sample, 1, 10) // leaf: db.QueryInventory
	sample = appendVarintField(sample, 1, 11) // caller: checkout.ProcessOrder
	sample = appendVarintField(sample, 2, 4096)
	profile = appendBytesField(profile, 2, sample)

	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	_, _ = gz.Write(profile)
	_ = gz.Close()

	pd, err := ParsePprofFull(&gzBuf)
	if err != nil {
		t.Fatalf("ParsePprofFull failed: %v", err)
	}
	if len(pd.SampleTypes) != 1 || pd.SampleTypes[0].Type != "alloc_space" || pd.SampleTypes[0].Unit != "bytes" || pd.SampleTypes[0].Total != 4096 {
		t.Fatalf("unexpected sample types: %+v", pd.SampleTypes)
	}
	nodes := pd.NodesByType[pd.ActiveType]
	if len(nodes) != 2 {
		t.Fatalf("expected 2 profile nodes, got %d: %+v", len(nodes), nodes)
	}
	if nodes[0].Function != "db.QueryInventory" || nodes[0].FlatValue != 4096 || nodes[0].Line != 45 {
		t.Fatalf("unexpected top node: %+v", nodes[0])
	}
	if len(nodes[0].Callers) != 1 || nodes[0].Callers[0].Function != "checkout.ProcessOrder" {
		t.Fatalf("expected caller checkout.ProcessOrder, got %+v", nodes[0].Callers)
	}
	if len(nodes[1].Callees) != 1 || nodes[1].Callees[0].Function != "db.QueryInventory" {
		t.Fatalf("expected callee db.QueryInventory, got %+v", nodes[1].Callees)
	}
}

func TestParsePprofTruncatedErrors(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
	}{
		// Truncated packed location_id varint (0x80 continuation bit with no next byte)
		{name: "packed_varint", raw: appendBytesField(nil, 2, appendBytesField(nil, 1, []byte{0x80}))},
		// Declared length exceeds remaining bytes inside Location.line
		{name: "nested_slice", raw: appendBytesField(nil, 4, []byte{(4 << 3) | 2, 0x20, 0x01})},
		// Truncated 64-bit wire field
		{name: "fixed64", raw: []byte{(9 << 3) | 1, 0x01, 0x02}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParsePprofFull(bytes.NewReader(tc.raw)); err == nil {
				t.Fatalf("expected parse error for %s, got nil", tc.name)
			}
		})
	}
}
