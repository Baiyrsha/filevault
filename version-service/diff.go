package main

// diff computes a line-oriented diff between two texts.
//
// Common prefix/suffix are trimmed first so that only the changed region
// goes through the LCS table, which keeps memory bounded for typical edits.
// If the changed region is still too large the region is reported as a
// whole-block replacement instead.

const maxDiffWindow = 4000

type diffOp struct {
	op   string // SAME, ADD, DEL
	from int    // 1-based line number in the old text (0 for ADD)
	to   int    // 1-based line number in the new text (0 for DEL)
	text string
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = trimTrailingNewline(s)
	return splitNonEmpty(s)
}

func trimTrailingNewline(s string) string {
	if len(s) > 0 && s[len(s)-1] == '\n' {
		return s[:len(s)-1]
	}
	return s
}

func splitNonEmpty(s string) []string {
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

func computeDiff(old, new string) (ops []diffOp, additions, deletions int) {
	a, b := splitLines(old), splitLines(new)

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
		ops = append(ops, diffOp{op: "SAME", from: i + 1, to: i + 1, text: a[i]})
	}

	midA := a[prefix : len(a)-suffix]
	midB := b[prefix : len(b)-suffix]

	var mid []diffOp
	if len(midA)+len(midB) > maxDiffWindow {
		for i, line := range midA {
			mid = append(mid, diffOp{op: "DEL", from: prefix + i + 1, text: line})
			deletions++
		}
		for i, line := range midB {
			mid = append(mid, diffOp{op: "ADD", to: prefix + i + 1, text: line})
			additions++
		}
	} else {
		mid = lcsDiff(midA, midB, prefix)
		for _, op := range mid {
			switch op.op {
			case "ADD":
				additions++
			case "DEL":
				deletions++
			}
		}
	}
	ops = append(ops, mid...)

	for i := 0; i < suffix; i++ {
		ops = append(ops, diffOp{
			op:   "SAME",
			from: len(a) - suffix + i + 1,
			to:   len(b) - suffix + i + 1,
			text: a[len(a)-suffix+i],
		})
	}
	return ops, additions, deletions
}

// lcsDiff diffs the trimmed middle region; offset is the number of lines
// consumed by the common prefix so line numbers stay absolute.
func lcsDiff(a, b []string, offset int) []diffOp {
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

	var rev []diffOp
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			rev = append(rev, diffOp{op: "SAME", from: offset + i + 1, to: offset + j + 1, text: a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			rev = append(rev, diffOp{op: "DEL", from: offset + i + 1, text: a[i]})
			i++
		default:
			rev = append(rev, diffOp{op: "ADD", to: offset + j + 1, text: b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		rev = append(rev, diffOp{op: "DEL", from: offset + i + 1, text: a[i]})
	}
	for ; j < m; j++ {
		rev = append(rev, diffOp{op: "ADD", to: offset + j + 1, text: b[j]})
	}

	ops := make([]diffOp, 0, len(rev))
	return append(ops, rev...)
}
