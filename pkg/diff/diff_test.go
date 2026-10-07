package diff

import (
	"strings"
	"testing"
)

func render(ops []Op) []string {
	out := make([]string, 0, len(ops))
	for _, op := range ops {
		prefix := " "
		if op.Op == "ADD" {
			prefix = "+ "
		} else if op.Op == "DEL" {
			prefix = "- "
		}
		out = append(out, prefix+op.Text)
	}
	return out
}

func TestLinesIdentical(t *testing.T) {
	ops, adds, dels := Lines("a\nb\nc", "a\nb\nc")
	if adds != 0 || dels != 0 {
		t.Fatalf("adds=%d dels=%d, want 0/0", adds, dels)
	}
	if len(ops) != 3 {
		t.Fatalf("got %d ops, want 3", len(ops))
	}
	for i, op := range ops {
		if op.Op != "SAME" || op.From != i+1 || op.To != i+1 {
			t.Fatalf("op[%d] = %+v, want SAME %d", i, op, i+1)
		}
	}
}

func TestLinesInsertLine(t *testing.T) {
	ops, adds, dels := Lines("a\nb\nc", "a\nX\nb\nc")
	if adds != 1 || dels != 0 {
		t.Fatalf("adds=%d dels=%d, want 1/0", adds, dels)
	}
	want := []string{" a", "+ X", " b", " c"}
	got := render(ops)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLinesDeleteLine(t *testing.T) {
	ops, adds, dels := Lines("a\nb\nc", "a\nc")
	if adds != 0 || dels != 1 {
		t.Fatalf("adds=%d dels=%d, want 0/1", adds, dels)
	}
	got := render(ops)
	if strings.Join(got, "\n") != " a\n- b\n c" {
		t.Fatalf("got:\n%s", strings.Join(got, "\n"))
	}
}

func TestLinesModifyLine(t *testing.T) {
	ops, adds, dels := Lines("header\nold\nfooter", "header\nnew\nfooter")
	if adds != 1 || dels != 1 {
		t.Fatalf("adds=%d dels=%d, want 1/1", adds, dels)
	}
	got := strings.Join(render(ops), "\n")
	if got != " header\n- old\n+ new\n footer" {
		t.Fatalf("got:\n%s", got)
	}
}

func TestLineNumbersAreAbsolute(t *testing.T) {
	ops, _, _ := Lines("a\nb\nc\nd", "a\nb\nX\nd")
	var add Op
	for _, op := range ops {
		if op.Op == "ADD" {
			add = op
		}
	}
	if add.To != 3 {
		t.Fatalf("ADD to-line = %d, want 3", add.To)
	}
	if add.From != 0 {
		t.Fatalf("ADD from-line = %d, want 0", add.From)
	}
}

func TestLinesEmptyToContent(t *testing.T) {
	ops, adds, dels := Lines("", "hello")
	if adds != 1 || dels != 0 {
		t.Fatalf("adds=%d dels=%d, want 1/0", adds, dels)
	}
	if len(ops) != 1 || ops[0].Op != "ADD" {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestOversizedWindowFallsBackToBlockReplace(t *testing.T) {
	var oldLines, newLines []string
	for i := 0; i < MaxWindow; i++ {
		oldLines = append(oldLines, "old")
		newLines = append(newLines, "new")
	}
	_, adds, dels := Lines(strings.Join(oldLines, "\n"), strings.Join(newLines, "\n"))
	if adds != MaxWindow || dels != MaxWindow {
		t.Fatalf("adds=%d dels=%d, want %d/%d", adds, dels, MaxWindow, MaxWindow)
	}
}
