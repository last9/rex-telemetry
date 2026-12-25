package parsers

import (
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"sort"

	"github.com/last9/rex-telemetry/pkg/model"
)

// ParsePprof decodes a standard pprof protobuf (raw or gzipped) using stdlib only
// and returns top functions sorted by cumulative percentage.
func ParsePprof(r io.Reader) ([]model.ProfileNode, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read pprof: %w", err)
	}
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, err := gzip.NewReader(bytesReader(raw))
		if err != nil {
			return nil, fmt.Errorf("gunzip pprof: %w", err)
		}
		defer gz.Close()
		raw, err = io.ReadAll(gz)
		if err != nil {
			return nil, fmt.Errorf("decompress pprof: %w", err)
		}
	}

	type rawSample struct {
		locIDs []uint64
		values []int64
	}
	type rawLine struct {
		funcID uint64
		line   int64
	}
	type rawLoc struct {
		id    uint64
		lines []rawLine
	}
	type rawFunc struct {
		id       uint64
		nameIdx  int64
		fileIdx  int64
		startRow int64
	}

	var (
		samples []rawSample
		locs    = make(map[uint64]rawLoc)
		funcs   = make(map[uint64]rawFunc)
		strings []string
	)

	// Top-level Profile message (google/pprof/proto/profile.proto):
	// 2: repeated Sample sample
	// 4: repeated Location location
	// 5: repeated Function function
	// 6: repeated string string_table
	pos := 0
	for pos < len(raw) {
		tag, n := binary.Uvarint(raw[pos:])
		if n <= 0 {
			return nil, fmt.Errorf("invalid pprof protobuf tag at %d", pos)
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 7

		switch wireType {
		case 0: // varint
			_, vn := binary.Uvarint(raw[pos:])
			if vn <= 0 {
				return nil, fmt.Errorf("invalid varint at %d", pos)
			}
			pos += vn
		case 1: // 64-bit
			pos += 8
		case 5: // 32-bit
			pos += 4
		case 2: // length-delimited
			l, ln := binary.Uvarint(raw[pos:])
			if ln <= 0 || pos+ln+int(l) > len(raw) {
				return nil, fmt.Errorf("invalid length-delimited field at %d", pos)
			}
			pos += ln
			sub := raw[pos : pos+int(l)]
			pos += int(l)

			switch fieldNum {
			case 2: // Sample: 1=repeated uint64 location_id, 2=repeated int64 value
				s := rawSample{}
				sp := 0
				for sp < len(sub) {
					st, sn := binary.Uvarint(sub[sp:])
					if sn <= 0 {
						break
					}
					sp += sn
					sf, sw := st>>3, st&7
					if sf == 1 && sw == 0 {
						v, vn := binary.Uvarint(sub[sp:])
						sp += vn
						s.locIDs = append(s.locIDs, v)
					} else if sf == 1 && sw == 2 {
						pl, pln := binary.Uvarint(sub[sp:])
						sp += pln
						end := sp + int(pl)
						for sp < end {
							v, vn := binary.Uvarint(sub[sp:])
							sp += vn
							s.locIDs = append(s.locIDs, v)
						}
					} else if sf == 2 && sw == 0 {
						v, vn := binary.Uvarint(sub[sp:])
						sp += vn
						s.values = append(s.values, int64(v))
					} else if sf == 2 && sw == 2 {
						pl, pln := binary.Uvarint(sub[sp:])
						sp += pln
						end := sp + int(pl)
						for sp < end {
							v, vn := binary.Uvarint(sub[sp:])
							sp += vn
							s.values = append(s.values, int64(v))
						}
					} else {
						sp = skipField(sub, sp, sw)
					}
				}
				samples = append(samples, s)

			case 4: // Location: 1=uint64 id, 4=repeated Line line (1=uint64 function_id, 2=int64 line)
				loc := rawLoc{}
				lp := 0
				for lp < len(sub) {
					lt, ln2 := binary.Uvarint(sub[lp:])
					if ln2 <= 0 {
						break
					}
					lp += ln2
					lf, lw := lt>>3, lt&7
					if lf == 1 && lw == 0 {
						v, vn := binary.Uvarint(sub[lp:])
						lp += vn
						loc.id = v
					} else if lf == 4 && lw == 2 {
						ll, lln := binary.Uvarint(sub[lp:])
						lp += lln
						lsub := sub[lp : lp+int(ll)]
						lp += int(ll)
						rl := rawLine{}
						rp := 0
						for rp < len(lsub) {
							rt, rn := binary.Uvarint(lsub[rp:])
							if rn <= 0 {
								break
							}
							rp += rn
							rf, rw := rt>>3, rt&7
							if rf == 1 && rw == 0 {
								v, vn := binary.Uvarint(lsub[rp:])
								rp += vn
								rl.funcID = v
							} else if rf == 2 && rw == 0 {
								v, vn := binary.Uvarint(lsub[rp:])
								rp += vn
								rl.line = int64(v)
							} else {
								rp = skipField(lsub, rp, rw)
							}
						}
						loc.lines = append(loc.lines, rl)
					} else {
						lp = skipField(sub, lp, lw)
					}
				}
				locs[loc.id] = loc

			case 5: // Function: 1=uint64 id, 2=int64 name, 4=int64 filename, 5=int64 start_line
				fn := rawFunc{}
				fp := 0
				for fp < len(sub) {
					ft, fn2 := binary.Uvarint(sub[fp:])
					if fn2 <= 0 {
						break
					}
					fp += fn2
					ff, fw := ft>>3, ft&7
					if fw == 0 {
						v, vn := binary.Uvarint(sub[fp:])
						fp += vn
						switch ff {
						case 1:
							fn.id = v
						case 2:
							fn.nameIdx = int64(v)
						case 4:
							fn.fileIdx = int64(v)
						case 5:
							fn.startRow = int64(v)
						}
					} else {
						fp = skipField(sub, fp, fw)
					}
				}
				funcs[fn.id] = fn

			case 6: // string_table
				strings = append(strings, Sanitize(string(sub)))
			}
		default:
			return nil, fmt.Errorf("unsupported pprof wire type %d", wireType)
		}
	}

	getStr := func(idx int64) string {
		if idx >= 0 && int(idx) < len(strings) {
			return strings[idx]
		}
		return ""
	}

	type agg struct {
		fn   string
		file string
		line int
		flat int64
		cum  int64
	}
	byFunc := make(map[string]*agg)
	var total int64

	for _, s := range samples {
		if len(s.values) == 0 || len(s.locIDs) == 0 {
			continue
		}
		val := s.values[len(s.values)-1]
		if val <= 0 {
			val = s.values[0]
		}
		total += val
		seen := make(map[string]bool)
		for i, locID := range s.locIDs {
			loc, ok := locs[locID]
			if !ok {
				continue
			}
			for _, ln := range loc.lines {
				fn, ok := funcs[ln.funcID]
				if !ok {
					continue
				}
				name := getStr(fn.nameIdx)
				if name == "" {
					name = fmt.Sprintf("func_%d", fn.id)
				}
				entry, ok := byFunc[name]
				if !ok {
					row := int(ln.line)
					if row == 0 {
						row = int(fn.startRow)
					}
					entry = &agg{fn: name, file: getStr(fn.fileIdx), line: row}
					byFunc[name] = entry
				}
				if i == 0 {
					entry.flat += val
				}
				if !seen[name] {
					entry.cum += val
					seen[name] = true
				}
			}
		}
	}

	if total == 0 {
		total = 1
	}
	nodes := make([]model.ProfileNode, 0, len(byFunc))
	for _, a := range byFunc {
		nodes = append(nodes, model.ProfileNode{
			Function: a.fn,
			File:     a.file,
			Line:     a.line,
			FlatPct:  float64(a.flat) * 100.0 / float64(total),
			CumPct:   float64(a.cum) * 100.0 / float64(total),
		})
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].CumPct != nodes[j].CumPct {
			return nodes[i].CumPct > nodes[j].CumPct
		}
		return nodes[i].FlatPct > nodes[j].FlatPct
	})
	return nodes, nil
}

func skipField(b []byte, pos int, wireType uint64) int {
	switch wireType {
	case 0:
		_, n := binary.Uvarint(b[pos:])
		if n <= 0 {
			return len(b)
		}
		return pos + n
	case 1:
		return pos + 8
	case 5:
		return pos + 4
	case 2:
		l, n := binary.Uvarint(b[pos:])
		if n <= 0 {
			return len(b)
		}
		return pos + n + int(l)
	default:
		return len(b)
	}
}

type byteSliceReader struct {
	b []byte
	i int
}

func bytesReader(b []byte) *byteSliceReader { return &byteSliceReader{b: b} }

func (r *byteSliceReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}
