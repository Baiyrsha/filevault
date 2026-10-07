// Package diff computes line-oriented diffs. Common prefix/suffix are
// trimmed first so only the changed region goes through the LCS table,
// which keeps memory bounded for typical edits. Oversized changed regions
// fall back to a whole-block replacement.
package diff

// MaxWindow caps the LCS table size for the changed region.
const MaxWindow = 4000

// Op is a single diff line. Op is SAME, ADD or DEL; From is the 1-based
// line number in the old text (0 for ADD), To in the new text (0 for DEL).
type Op struct {
	Op   string
	From int
	To   int
	Text string
}

// Lines diffs two texts and returns the ops plus add/delete counts.
func Lines(old, new string) (ops []Op, additions, deletions int) {
	return Slices(splitLines(old), splitLines(new))
}

// Slices diffs two line slices.
func Slices(a, b []string) (ops []Op, additions, deletions int) {
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix &&
		a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	for i := 0; i < prefix; i++ {
		ops = append(ops, Op{Op: "SAME", From: i + 1, To: i + 1, Text: a[i]})
	}

	midA := a[prefix : len(a)-suffix]
	midB := b[prefix : len(b)-suffix]

	var mid []Op
	if len(midA)+len(midB) > MaxWindow {
		for i, line := range midA {
			mid = append(mid, Op{Op: "DEL", From: prefix + i + 1, Text: line})
			deletions++
		}
		for i, line := range midB {
			mid = append(mid, Op{Op: "ADD", To: prefix + i + 1, Text: line})
			additions++
		}
	} else {
		mid = lcsDiff(midA, midB, prefix)
		for _, op := range mid {
			switch op.Op {
			case "ADD":
				additions++
			case "DEL":
				deletions++
			}
		}
	}
	ops = append(ops, mid...)

	for i := 0; i < suffix; i++ {
		ops = append(ops, Op{
			Op:   "SAME",
			From: len(a) - suffix + i + 1,
			To:   len(b) - suffix + i + 1,
			Text: a[len(a)-suffix+i],
		})
	}
	return ops, additions, deletions
}

// lcsDiff diffs the trimmed middle region; offset is the number of lines
// consumed by the common prefix so line numbers stay absolute.
func lcsDiff(a, b []string, offset int) []Op {
	n, m := len(a), len(b)
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var ops []Op
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, Op{Op: "SAME", From: offset + i + 1, To: offset + j + 1, Text: a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			ops = append(ops, Op{Op: "DEL", From: offset + i + 1, Text: a[i]})
			i++
		default:
			ops = append(ops, Op{Op: "ADD", To: offset + j + 1, Text: b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, Op{Op: "DEL", From: offset + i + 1, Text: a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, Op{Op: "ADD", To: offset + j + 1, Text: b[j]})
	}
	return ops
}

// SplitLines splits text into lines, ignoring one trailing newline.
func SplitLines(s string) []string { return splitLines(s) }

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	if s[len(s)-1] == '\n' {
		s = s[:len(s)-1]
	}
	lines := make([]string, 0, 16)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	return append(lines, s[start:])
}
