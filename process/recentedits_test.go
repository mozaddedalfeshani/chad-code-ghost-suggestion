package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiffLinesFindsTheChangedLines(t *testing.T) {
	change, changed := diffLines("a\nb\nc\nd", "a\nB\nB2\nc\nd")
	assertEqual(t, changed, true)
	assertEqual(t, change.line, 1)
	assertEqual(t, strings.Join(change.old, "|"), "b")
	assertEqual(t, strings.Join(change.new, "|"), "B|B2")

	_, changed = diffLines("a\nb", "a\nb")
	assertEqual(t, changed, false)
}

func TestTypingOnOneLineIsOneRecentEdit(t *testing.T) {
	recent := newRecentEdits()
	recent.see("/p/a.go", "x := 1\ny := 2\n")
	recent.see("/p/a.go", "xx := 1\ny := 2\n")
	recent.see("/p/a.go", "xxx := 1\ny := 2\n")
	edits := recent.of("/p/a.go")
	assertEqual(t, len(edits), 1)
	assertEqual(t, edits[0].old[0], "x := 1")
	assertEqual(t, edits[0].new[0], "xxx := 1")
}

func TestEditsInDifferentPlacesAreKeptApart(t *testing.T) {
	recent := newRecentEdits()
	recent.see("/p/a.go", "a\nb\nc\nd\ne")
	recent.see("/p/a.go", "A\nb\nc\nd\ne")
	recent.see("/p/a.go", "A\nb\nc\nd\nE")
	assertEqual(t, len(recent.of("/p/a.go")), 2)
}

func TestTypingAnEditBackLeavesNoRecentEdit(t *testing.T) {
	recent := newRecentEdits()
	recent.see("/p/a.go", "a\nb")
	recent.see("/p/a.go", "a2\nb")
	recent.see("/p/a.go", "a\nb")
	assertEqual(t, len(recent.of("/p/a.go")), 0)
}

func TestOnlyTheLatestEditsAreKept(t *testing.T) {
	recent := newRecentEdits()
	lines := strings.Split(strings.Repeat("x\n", 60), "\n")
	recent.see("/p/a.go", strings.Join(lines, "\n"))
	for i := 0; i < 10; i++ {
		lines[i*5] = "changed"
		recent.see("/p/a.go", strings.Join(lines, "\n"))
	}
	assertEqual(t, len(recent.of("/p/a.go")), keepEdits)
}

// A branch switch or a big paste says nothing about what the user is doing.
func TestAHugeChangeStartsOver(t *testing.T) {
	recent := newRecentEdits()
	recent.see("/p/a.go", "a\nb")
	recent.see("/p/a.go", "a2\nb")
	recent.see("/p/a.go", strings.Repeat("new\n", maxEditLines+5))
	assertEqual(t, len(recent.of("/p/a.go")), 0)
}

// Chad first asks after the first edit: the saved file says what it was before.
func TestTheSavedFileIsTheStartingPoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.go")
	os.WriteFile(path, []byte("a\r\nb\r\n"), 0o600)
	recent := newRecentEdits()
	assertEqual(t, recent.see(path, "a2\nb\n"), true)
	edits := recent.of(path)
	assertEqual(t, len(edits), 1)
	assertEqual(t, edits[0].old[0], "a")
}

func TestSeeSaysWhetherTheTextChanged(t *testing.T) {
	recent := newRecentEdits()
	assertEqual(t, recent.see("/p/a.go", "a"), false) // nothing to compare with
	assertEqual(t, recent.see("/p/a.go", "a"), false)
	assertEqual(t, recent.see("/p/a.go", "b"), true)
}

func TestOnlyAFewFilesAreRemembered(t *testing.T) {
	recent := newRecentEdits()
	for i := 0; i < keepFiles+10; i++ {
		recent.see("/p/"+strings.Repeat("a", i+1), "text")
	}
	assertEqual(t, len(recent.files), keepFiles)
}
