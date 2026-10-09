package main

import (
	"strings"

	"filevault/pkg/diff"
)

// Three-way line merge in the style of diff3: changes made by only one
// side are applied; overlapping different changes become conflict markers.

type hunk struct{ bs, be, ss, se int }

// toHunks turns a diff script into change hunks over base indices.
func toHunks(ops []diff.Op) []hunk {
	b, s := 0, 0
	var out []hunk
	for i := 0; i < len(ops); {
		if ops[i].Op == "SAME" {
			b++
			s++
			i++
			continue
		}
		h := hunk{bs: b, ss: s}
		for i < len(ops) && ops[i].Op != "SAME" {
			if ops[i].Op == "DEL" {
				b++
			} else {
				s++
			}
			i++
		}
		h.be, h.se = b, s
		out = append(out, h)
	}
	return out
}

// overlaps reports whether a hunk intersects the closed base range [rs, re].
func overlaps(h hunk, rs, re int) bool {
	return h.bs <= re && h.be >= rs
}

// sideSegment returns the side's lines covering base[rs:re).
func sideSegment(side []string, hunks []hunk, rs, re int, seg []string) []string {
	if len(hunks) == 0 {
		return seg
	}
	start := hunks[0].ss - (hunks[0].bs - rs)
	end := hunks[len(hunks)-1].se + (re - hunks[len(hunks)-1].be)
	if start < 0 || end > len(side) || start > end {
		return seg
	}
	return side[start:end]
}

func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ThreeWayMerge merges current and incoming against base.
// When the merge is conflict-free the result contains no markers.
func ThreeWayMerge(base, current, incoming string) (merged string, clean bool) {
	b := diff.SplitLines(base)
	c := diff.SplitLines(current)
	m := diff.SplitLines(incoming)

	currentOps, _, _ := diff.Lines(base, current)
	incomingOps, _, _ := diff.Lines(base, incoming)
	hc := toHunks(currentOps)
	hi := toHunks(incomingOps)

	var out []string
	basePos, ia, ib := 0, 0, 0
	clean = true
	// lastFrom tracks which side supplied the final line when a change
	// touches the end of the base, so the trailing-newline state can be
	// reproduced faithfully.
	lastFrom := ""

	for ia < len(hc) || ib < len(hi) {
		rs := len(b)
		if ia < len(hc) && hc[ia].bs < rs {
			rs = hc[ia].bs
		}
		if ib < len(hi) && hi[ib].bs < rs {
			rs = hi[ib].bs
		}
		if rs < basePos {
			rs = basePos
		}
		out = append(out, b[basePos:rs]...)

		re := rs
		var ga, gb []hunk
		for grown := true; grown; {
			grown = false
			for ia < len(hc) && overlaps(hc[ia], rs, re) {
				ga = append(ga, hc[ia])
				if hc[ia].be > re {
					re = hc[ia].be
				}
				ia++
				grown = true
			}
			for ib < len(hi) && overlaps(hi[ib], rs, re) {
				gb = append(gb, hi[ib])
				if hi[ib].be > re {
					re = hi[ib].be
				}
				ib++
				grown = true
			}
		}

		seg := b[rs:re]
		curSeg := sideSegment(c, ga, rs, re, seg)
		incSeg := sideSegment(m, gb, rs, re, seg)

		switch {
		case equalLines(curSeg, seg):
			out = append(out, incSeg...)
			if re == len(b) {
				lastFrom = "incoming"
			}
		case equalLines(incSeg, seg):
			out = append(out, curSeg...)
			if re == len(b) {
				lastFrom = "current"
			}
		case equalLines(curSeg, incSeg):
			out = append(out, curSeg...)
			if re == len(b) {
				lastFrom = "current"
			}
		default:
			clean = false
			out = append(out, "<<<<<<< ours")
			out = append(out, curSeg...)
			out = append(out, "||||||| base")
			out = append(out, seg...)
			out = append(out, "=======")
			out = append(out, incSeg...)
			out = append(out, ">>>>>>> theirs")
			if re == len(b) {
				lastFrom = "conflict"
			}
		}
		basePos = re
	}
	out = append(out, b[basePos:]...)

	merged = strings.Join(out, "\n")
	// Determine the trailing newline from whichever content actually ends
	// the merged result: an unchanged base tail, or the side that produced
	// the final changed line.
	switch {
	case basePos < len(b):
		if strings.HasSuffix(base, "\n") {
			merged += "\n"
		}
	case lastFrom == "current":
		if strings.HasSuffix(current, "\n") {
			merged += "\n"
		}
	case lastFrom == "incoming":
		if strings.HasSuffix(incoming, "\n") {
			merged += "\n"
		}
	case lastFrom == "conflict":
		if strings.HasSuffix(current, "\n") || strings.HasSuffix(incoming, "\n") {
			merged += "\n"
		}
	default:
		if strings.HasSuffix(base, "\n") {
			merged += "\n"
		}
	}
	return merged, clean
}
