package main

import (
	"strings"
	"testing"
)

func TestMergeNoChanges(t *testing.T) {
	merged, clean := ThreeWayMerge("a\nb\n", "a\nb\n", "a\nb\n")
	if !clean {
		t.Fatal("expected clean merge")
	}
	if merged != "a\nb\n" {
		t.Fatalf("merged = %q", merged)
	}
}

func TestMergeOneSideOnly(t *testing.T) {
	base := "one\ntwo\nthree\n"
	cur := "one\nTWO\nthree\n"       // current changed line 2
	inc := "one\ntwo\nthree\nFOUR\n" // incoming appended

	merged, clean := ThreeWayMerge(base, cur, inc)
	if !clean {
		t.Fatal("disjoint changes should merge cleanly")
	}
	want := "one\nTWO\nthree\nFOUR\n"
	if merged != want {
		t.Fatalf("merged = %q, want %q", merged, want)
	}
}

func TestMergeIdenticalChangeBothSides(t *testing.T) {
	base := "a\nb\nc\n"
	both := "a\nCHANGED\nc\n"
	merged, clean := ThreeWayMerge(base, both, both)
	if !clean {
		t.Fatal("identical changes should merge cleanly")
	}
	if merged != both {
		t.Fatalf("merged = %q, want %q", merged, both)
	}
}

func TestMergeConflictingChange(t *testing.T) {
	base := "a\nb\nc\n"
	merged, clean := ThreeWayMerge(base, "a\nours\nc\n", "a\ntheirs\nc\n")
	if clean {
		t.Fatal("overlapping different changes must conflict")
	}
	for _, marker := range []string{"<<<<<<< ours", "ours", "||||||| base", "b", "=======", "theirs", ">>>>>>> theirs"} {
		if !contains(merged, marker) {
			t.Fatalf("merged %q missing %q", merged, marker)
		}
	}
}

func TestMergeDeleteVsModify(t *testing.T) {
	base := "keep\ngone\nkeep2\n"
	merged, clean := ThreeWayMerge(base, "keep\nkeep2\n", "keep\nmodified\nkeep2\n")
	if clean {
		t.Fatal("delete vs modify of the same line must conflict")
	}
	if !contains(merged, ">>>>>>> theirs") {
		t.Fatalf("merged = %q, want conflict markers", merged)
	}
}

func TestMergeModifyVsAppendNoConflict(t *testing.T) {
	base := "x\ny\n"
	merged, clean := ThreeWayMerge(base, "x!\ny\n", "x\ny\nz\n")
	if !clean {
		t.Fatalf("disjoint edits should merge, got %q", merged)
	}
	if merged != "x!\ny\nz\n" {
		t.Fatalf("merged = %q, want %q", merged, "x!\ny\nz\n")
	}
}

func TestMergeEmptyBaseBothAdd(t *testing.T) {
	merged, clean := ThreeWayMerge("", "", "hello\n")
	if !clean {
		t.Fatalf("adding to empty file should merge, got %q", merged)
	}
	if merged != "hello\n" {
		t.Fatalf("merged = %q", merged)
	}
}

func TestMergeBothAddDifferentContent(t *testing.T) {
	_, clean := ThreeWayMerge("", "mine\n", "theirs\n")
	if clean {
		t.Fatal("different additions to an empty file must conflict")
	}
}

func TestMergeDeleteBothSidesSame(t *testing.T) {
	base := "a\nb\nc\n"
	merged, clean := ThreeWayMerge(base, "a\nc\n", "a\nc\n")
	if !clean {
		t.Fatalf("same deletion should merge, got %q", merged)
	}
	if merged != "a\nc\n" {
		t.Fatalf("merged = %q", merged)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
