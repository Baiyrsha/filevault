package main

import (
	"strings"
	"testing"
)

func render(ops []diffOp) []string {
	out := make([]string, 0, len(ops))
	for _, op := range ops {
		prefix := " "
		if op.op == "ADD" {
			prefix = "+ "
		} else if op.op == "DEL" {
			prefix = "- "
		}
		out = append(out, prefix+op.text)
	}
	return out
}

func TestDiffIdentical(t *testing.T) {
	ops, adds, dels := computeDiff("a\nb\nc", "a\nb\nc")
	if adds != 0 || dels != 0 {
		t.Fatalf("adds=%d dels=%d, want 0/0", adds, dels)
	}
	if len(ops) != 3 {
		t.Fatalf("got %d ops, want 3", len(ops))
	}
	for i, op := range ops {
		if op.op != "SAME" || op.from != i+1 || op.to != i+1 {
			t.Fatalf("op[%d] = %+v, want SAME %d", i, op, i+1)
		}
	}
}

func TestDiffInsertLine(t *testing.T) {
	ops, adds, dels := computeDiff("a\nb\nc", "a\nX\nb\nc")
	if adds != 1 || dels != 0 {
		t.Fatalf("adds=%d dels=%d, want 1/0", adds, dels)
	}
	want := []string{" a", "+ X", " b", " c"}
	got := render(ops)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDiffDeleteLine(t *testing.T) {
	ops, adds, dels := computeDiff("a\nb\nc", "a\nc")
	if adds != 0 || dels != 1 {
		t.Fatalf("adds=%d dels=%d, want 0/1", adds, dels)
	}
	got := render(ops)
	if strings.Join(got, "\n") != " a\n- b\n c" {
		t.Fatalf("got:\n%s", strings.Join(got, "\n"))
	}
}

func TestDiffModifyLine(t *testing.T) {
	ops, adds, dels := computeDiff("header\nold\nfooter", "header\nnew\nfooter")
	if adds != 1 || dels != 1 {
		t.Fatalf("adds=%d dels=%d, want 1/1", adds, dels)
	}
	got := strings.Join(render(ops), "\n")
	if got != " header\n- old\n+ new\n footer" {
		t.Fatalf("got:\n%s", got)
	}
}

func TestDiffLineNumbersAreAbsolute(t *testing.T) {
	ops, _, _ := computeDiff("a\nb\nc\nd", "a\nb\nX\nd")
	var add diffOp
	for _, op := range ops {
		if op.op == "ADD" {
			add = op
		}
	}
	if add.to != 3 {
		t.Fatalf("ADD to-line = %d, want 3", add.to)
	}
	if add.from != 0 {
		t.Fatalf("ADD from-line = %d, want 0", add.from)
	}
}

func TestDiffEmptyToContent(t *testing.T) {
	ops, adds, dels := computeDiff("", "hello")
	if adds != 1 || dels != 0 {
		t.Fatalf("adds=%d dels=%d, want 1/0", adds, dels)
	}
	if len(ops) != 1 || ops[0].op != "ADD" {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestDiffOversizedWindowFallsBackToBlockReplace(t *testing.T) {
	var oldLines, newLines []string
	for i := 0; i < maxDiffWindow; i++ {
		oldLines = append(oldLines, "old")
		newLines = append(newLines, "new")
	}
	_, adds, dels := computeDiff(strings.Join(oldLines, "\n"), strings.Join(newLines, "\n"))
	if adds != maxDiffWindow || dels != maxDiffWindow {
		t.Fatalf("adds=%d dels=%d, want %d/%d", adds, dels, maxDiffWindow, maxDiffWindow)
	}
}
