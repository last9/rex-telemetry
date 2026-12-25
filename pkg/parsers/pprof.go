package parsers

import (
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"sort"

	"github.com/last9/rex-telemetry/pkg/model"
)

// ParsePprof decodes a standard pprof protobuf (raw or gzipped) and returns nodes
// for the default (last non-zero) sample type.
func ParsePprof(r io.Reader) ([]model.ProfileNode, error) {
	pd, err := ParsePprofFull(r)
	if err != nil {
		return nil, err
	}
	if len(pd.NodesByType) == 0 {
		return nil, nil
	}
	return pd.NodesByType[pd.ActiveType], nil
}

// ParsePprofFull decodes all sample types, units, flat/cum totals, and caller/callee edges.
func ParsePprofFull(r io.Reader) (*model.ProfileData, error) {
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

	type rawValueType struct {
		typeIdx int64
		unitIdx int64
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
		sampleTypes []rawValueType
		samples     []rawSample
		locs        = make(map[uint64]rawLoc)
		funcs       = make(map[uint64]rawFunc)
		strTable    []string
	)

	// Top-level Profile message (google/pprof/proto/profile.proto):
	// 1: repeated ValueType sample_type (1=int64 type, 2=int64 unit)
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
		case 0:
			_, vn := binary.Uvarint(raw[pos:])
			if vn <= 0 {
				return nil, fmt.Errorf("invalid varint at %d", pos)
			}
			pos += vn
		case 1:
			pos += 8
		case 5:
			pos += 4
		case 2:
			l, ln := binary.Uvarint(raw[pos:])
			if ln <= 0 || pos+ln+int(l) > len(raw) {
				return nil, fmt.Errorf("invalid length-delimited field at %d", pos)
			}
			pos += ln
			sub := raw[pos : pos+int(l)]
			pos += int(l)

			switch fieldNum {
			case 1: // ValueType
				vt := rawValueType{}
				vp := 0
				for vp < len(sub) {
					vtag, vn := binary.Uvarint(sub[vp:])
					if vn <= 0 {
						break
					}
					vp += vn
					vf, vw := vtag>>3, vtag&7
					if vw == 0 {
						val, valn := binary.Uvarint(sub[vp:])
						vp += valn
						if vf == 1 {
							vt.typeIdx = int64(val)
						} else if vf == 2 {
							vt.unitIdx = int64(val)
						}
					} else {
						vp = skipField(sub, vp, vw)
					}
				}
				sampleTypes = append(sampleTypes, vt)

			case 2: // Sample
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

			case 4: // Location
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

			case 5: // Function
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
				strTable = append(strTable, Sanitize(string(sub)))
			}
		default:
			return nil, fmt.Errorf("unsupported pprof wire type %d", wireType)
		}
	}

	getStr := func(idx int64) string {
		if idx >= 0 && int(idx) < len(strTable) {
			return strTable[idx]
		}
		return ""
	}

	numTypes := len(sampleTypes)
	if numTypes == 0 {
		for _, s := range samples {
			if len(s.values) > numTypes {
				numTypes = len(s.values)
			}
		}
	}
	if numTypes == 0 {
		return &model.ProfileData{}, nil
	}

	out := &model.ProfileData{
		SampleTypes: make([]model.ProfileSampleType, numTypes),
		NodesByType: make([][]model.ProfileNode, numTypes),
	}

	for tIdx := 0; tIdx < numTypes; tIdx++ {
		stName, stUnit := fmt.Sprintf("sample_%d", tIdx), "count"
		if tIdx < len(sampleTypes) {
			if s := getStr(sampleTypes[tIdx].typeIdx); s != "" {
				stName = s
			}
			if u := getStr(sampleTypes[tIdx].unitIdx); u != "" {
				stUnit = u
			}
		}

		type agg struct {
			fn      string
			file    string
			line    int
			flat    int64
			cum     int64
			callers map[string]int64
			callees map[string]int64
		}
		byFunc := make(map[string]*agg)
		var total int64

		for _, s := range samples {
			if tIdx >= len(s.values) || len(s.locIDs) == 0 {
				continue
			}
			val := s.values[tIdx]
			if val <= 0 {
				continue
			}
			total += val

			// Build ordered stack frames from leaf (0) to root (n-1)
			type frame struct {
				name string
				file string
				line int
			}
			var stack []frame
			for _, locID := range s.locIDs {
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
					row := int(ln.line)
					if row == 0 {
						row = int(fn.startRow)
					}
					stack = append(stack, frame{name: name, file: getStr(fn.fileIdx), line: row})
				}
			}

			seen := make(map[string]bool)
			for i, fr := range stack {
				entry, ok := byFunc[fr.name]
				if !ok {
					entry = &agg{
						fn:      fr.name,
						file:    fr.file,
						line:    fr.line,
						callers: make(map[string]int64),
						callees: make(map[string]int64),
					}
					byFunc[fr.name] = entry
				}
				if i == 0 {
					entry.flat += val
				}
				if !seen[fr.name] {
					entry.cum += val
					seen[fr.name] = true
				}
				// In pprof, stack[i+1] calls stack[i]
				if i+1 < len(stack) && stack[i+1].name != fr.name {
					entry.callers[stack[i+1].name] += val
				}
				if i > 0 && stack[i-1].name != fr.name {
					entry.callees[stack[i-1].name] += val
				}
			}
		}

		out.SampleTypes[tIdx] = model.ProfileSampleType{
			Type:  stName,
			Unit:  stUnit,
			Total: total,
		}
		denom := total
		if denom == 0 {
			denom = 1
		}

		nodes := make([]model.ProfileNode, 0, len(byFunc))
		for _, a := range byFunc {
			nodes = append(nodes, model.ProfileNode{
				Function:  a.fn,
				File:      a.file,
				Line:      a.line,
				FlatValue: a.flat,
				CumValue:  a.cum,
				FlatPct:   float64(a.flat) * 100.0 / float64(denom),
				CumPct:    float64(a.cum) * 100.0 / float64(denom),
				Unit:      stUnit,
				Callers:   topEdges(a.callers, denom, 5),
				Callees:   topEdges(a.callees, denom, 5),
			})
		}
		sort.Slice(nodes, func(i, j int) bool {
			if nodes[i].CumValue != nodes[j].CumValue {
				return nodes[i].CumValue > nodes[j].CumValue
			}
			if nodes[i].FlatValue != nodes[j].FlatValue {
				return nodes[i].FlatValue > nodes[j].FlatValue
			}
			return nodes[i].Function < nodes[j].Function
		})
		out.NodesByType[tIdx] = nodes
		if total > 0 {
			out.ActiveType = tIdx
		}
	}

	return out, nil
}

func topEdges(m map[string]int64, total int64, limit int) []model.CallEdge {
	if len(m) == 0 {
		return nil
	}
	edges := make([]model.CallEdge, 0, len(m))
	for fn, v := range m {
		edges = append(edges, model.CallEdge{
			Function: fn,
			Value:    v,
			Pct:      float64(v) * 100.0 / float64(total),
		})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].Value != edges[j].Value {
			return edges[i].Value > edges[j].Value
		}
		return edges[i].Function < edges[j].Function
	})
	if len(edges) > limit {
		edges = edges[:limit]
	}
	return edges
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
