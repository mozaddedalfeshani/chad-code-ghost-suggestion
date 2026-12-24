package main

// What the user changed lately in each file, worked out by comparing the texts
// Chad sends with every request. Next edits are guessed from it.

import (
	"io"
	"os"
	"slices"
	"strings"
)

const (
	keepEdits    = 5       // recent edits remembered per file
	keepFiles    = 20      // files remembered
	maxEditLines = 40      // a bigger change (a paste, a branch switch) says nothing
	maxFileBytes = 1 << 20 // bigger files are left alone
)

// lineChange is one change: the lines from `line` (0-based) that were `old` are now `new`.
type lineChange struct {
	line     int
	old, new []string
}

// diffLines is the smallest run of lines that differs between two texts.
func diffLines(before, after string) (lineChange, bool) {
	if before == after {
		return lineChange{}, false
	}
	return trimCommonLines(lineChange{old: strings.Split(before, "\n"), new: strings.Split(after, "\n")}), true
}

// trimCommonLines drops the lines a change starts and ends with on both sides.
func trimCommonLines(c lineChange) lineChange {
	for len(c.old) > 0 && len(c.new) > 0 && c.old[0] == c.new[0] {
		c.line, c.old, c.new = c.line+1, c.old[1:], c.new[1:]
	}
	for len(c.old) > 0 && len(c.new) > 0 && c.old[len(c.old)-1] == c.new[len(c.new)-1] {
		c.old, c.new = c.old[:len(c.old)-1], c.new[:len(c.new)-1]
	}
	return c
}

type fileEdits struct {
	text       string // the latest text
	beforeLast string // the text before the last edit in `edits`
	edits      []lineChange
}

// recentEdits is used from the reader goroutine only.
type recentEdits struct {
	files map[string]*fileEdits
	order []string // oldest first
}

func newRecentEdits() *recentEdits {
	return &recentEdits{files: map[string]*fileEdits{}}
}

// see takes a file's text now; true when it changed since the last time. A
// file seen first is compared with what's saved on disk.
func (r *recentEdits) see(path, text string) bool {
	file := r.files[path]
	if file == nil {
		saved, found := savedText(path)
		if !found {
			saved = text
		}
		file = &fileEdits{text: saved}
		r.files[path] = file
		r.order = append(r.order, path)
		if len(r.order) > keepFiles {
			delete(r.files, r.order[0])
			r.order = r.order[1:]
		}
	}
	return file.see(text)
}

func (r *recentEdits) of(path string) []lineChange {
	if file := r.files[path]; file != nil {
		return slices.Clone(file.edits)
	}
	return nil
}

func (f *fileEdits) see(text string) bool {
	change, changed := diffLines(f.text, text)
	if !changed {
		return false
	}
	before := f.text
	f.text = text
	if len(change.old) > maxEditLines || len(change.new) > maxEditLines {
		f.edits = nil
		return true
	}
	// Still typing at the same place: the last edit grows.
	if last := len(f.edits) - 1; last >= 0 && touches(f.edits[last], change) {
		f.edits = f.edits[:last]
		before = f.beforeLast
		if change, changed = diffLines(before, text); !changed {
			return true // typed back to what it was
		}
	}
	f.beforeLast = before
	f.edits = append(f.edits, change)
	f.edits = f.edits[max(0, len(f.edits)-keepEdits):]
	return true
}

// touches: `next` changes lines that `last` wrote, or right beside them.
func touches(last, next lineChange) bool {
	return next.line <= last.line+len(last.new) && next.line+len(next.old) >= last.line
}

// savedText reads a file from disk, its lines ending in \n as Chad's text does.
func savedText(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return "", false
	}
	file, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxFileBytes))
	if err != nil {
		return "", false
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n"), true
}

// splitLines returns lines first..last (0-based, both included) of text.
func splitLines(text string, first, last int) []string {
	lines := strings.Split(text, "\n")
	return lines[min(first, len(lines)):min(last+1, len(lines))]
}
