package main

import (
	"strconv"
	"strings"
	"testing"
)

const renamedFile = "func load(count int) {\n\tprint(n)\n\n\tfor i := range n {\n\t\tuse(n)\n\t}\n}"

func renameAsk() nextEditAsk {
	return nextEditAsk{
		model: "m/1", languageID: "go", path: "/p/secret-dir/a.go", text: renamedFile, cursorLine: 0,
		linesAround: 50, recent: []lineChange{{line: 0, old: []string{"func load(n int) {"}, new: []string{"func load(count int) {"}}},
	}
}

func TestNextEditPromptShowsTheEditsAndTheNumberedFile(t *testing.T) {
	user := nextEditMessages(renameAsk())[1].Content
	for _, want := range []string{"-func load(n int) {\n+func load(count int) {", "2|\tprint(n)", "File: a.go", "cursor is on line 1"} {
		if !strings.Contains(user, want) {
			t.Errorf("prompt misses %q in\n%s", want, user)
		}
	}
	if strings.Contains(user, "secret-dir") {
		t.Error("only the file name may be sent, not its folder")
	}
}

func TestNextEditPromptSendsOnlyTheLinesAround(t *testing.T) {
	ask := renameAsk()
	ask.cursorLine, ask.linesAround = 3, 1
	user := nextEditMessages(ask)[1].Content
	for _, far := range []string{"2|", "6|", "7|"} {
		if strings.Contains(user, "\n"+far) {
			t.Errorf("line %s is outside the window", far)
		}
	}
}

func applyEdits(text string, edits []textEdit) string {
	// Last first, so earlier positions stay right.
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		lines := strings.SplitAfter(text, "\n")
		offset := func(line, col int) int {
			at := 0
			for _, l := range lines[:line] {
				at += len(l)
			}
			if line == len(lines) {
				return at
			}
			return at + len(string([]rune(lines[line])[:col]))
		}
		text = text[:offset(e.Range.Start.Line, e.Range.Start.Col)] + e.Text + text[offset(e.Range.End.Line, e.Range.End.Col):]
	}
	return text
}

func TestParseNextEdits(t *testing.T) {
	cases := []struct {
		name, reply, want string
		count             int
	}{
		{"several places", "@@ 2\n-\tprint(n)\n+\tprint(count)\n@@ 4\n-\tfor i := range n {\n+\tfor i := range count {", "func load(count int) {\n\tprint(count)\n\n\tfor i := range count {\n\t\tuse(n)\n\t}\n}", 2},
		{"in a fence, with unified headers", "```diff\n@@ -5,1 +5,1 @@\n-\t\tuse(n)\n+\t\tuse(count)\n```", strings.Replace(renamedFile, "use(n)", "use(count)", 1), 1},
		{"a wrong line number, when the text is there once", "@@ 3\n-\t\tuse(n)\n+\t\tuse(count)", strings.Replace(renamedFile, "use(n)", "use(count)", 1), 1},
		{"repeated line numbers", "@@ 5\n-5|\t\tuse(n)\n+5|\t\tuse(count)", strings.Replace(renamedFile, "use(n)", "use(count)", 1), 1},
		{"an added line", "@@ 2\n-\tprint(n)\n+\tprint(n)\n+\tprint(count)", strings.Replace(renamedFile, "print(n)", "print(n)\n\tprint(count)", 1), 1},
		{"a removed line", "@@ 2\n-\tprint(n)", strings.Replace(renamedFile, "\tprint(n)\n", "", 1), 1},
		{"context lines", "@@ 4\n \tfor i := range n {\n-\t\tuse(n)\n+\t\tuse(count)\n \t}", strings.Replace(renamedFile, "use(n)", "use(count)", 1), 1},
		// Seen from real models: the right change with its indentation lost or made up.
		{"indentation left out", "@@ 2\n-print(n)\n+print(count)", strings.Replace(renamedFile, "print(n)", "print(count)", 1), 1},
		{"too much indentation", "@@ 5\n-\t\t\t\tuse(n)\n+\t\t\t\tuse(count)", strings.Replace(renamedFile, "use(n)", "use(count)", 1), 1},
		{"a block with its indentation left out", "@@ 4\n-for i := range n {\n-\tuse(n)\n+for i := range count {\n+\tuse(count)", "func load(count int) {\n\tprint(n)\n\n\tfor i := range count {\n\t\tuse(count)\n\t}\n}", 1},
		{"only the indentation changes", "@@ 2\n-print(n)\n+\tprint(n)", strings.Replace(renamedFile, "\tprint(n)", "\t\tprint(n)", 1), 1},
		{"none", "NONE", renamedFile, 0},
		{"empty", "", renamedFile, 0},
		{"prose", "Everything looks fine!", renamedFile, 0},
		{"text that isn't in the file", "@@ 2\n-\tprintln(n)\n+\tprintln(count)", renamedFile, 0},
		{"no change", "@@ 2\n-\tprint(n)\n+\tprint(n)", renamedFile, 0},
		{"the cursor's own line is ghost text's", "@@ 1\n-func load(count int) {\n+func load(count, m int) {", renamedFile, 0},
		{"undoing what was just typed", "@@ 1\n-func load(count int) {\n+func load(n int) {", renamedFile, 0},
		{"the same place twice", "@@ 2\n-\tprint(n)\n+\tprint(count)\n@@ 2\n-\tprint(n)\n+\tprint(m)", strings.Replace(renamedFile, "print(n)", "print(count)", 1), 1},
		{"a line number past the end", "@@ 999999999999999999999\n-nope\n+x", renamedFile, 0},
		{"only added lines have no known place", "@@ 2\n+\tprint(count)", renamedFile, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			edits := parseNextEdits(c.reply, renameAsk())
			assertEqual(t, len(edits), c.count)
			assertEqual(t, applyEdits(renamedFile, edits), c.want)
		})
	}
}

func TestUndoingARecentEditElsewhereIsDropped(t *testing.T) {
	ask := renameAsk()
	ask.cursorLine = 4
	assertEqual(t, len(parseNextEdits("@@ 1\n-func load(count int) {\n+func load(n int) {", ask)), 0)
}

func TestAnAmbiguousPlaceIsDropped(t *testing.T) {
	ask := nextEditAsk{text: "a\nx\nb\nx\nc", cursorLine: 0, linesAround: 50}
	assertEqual(t, len(parseNextEdits("@@ 3\n-x\n+y", ask)), 0)
}

func TestOnlyAFewNextEditsAreProposed(t *testing.T) {
	var reply strings.Builder
	for i := 2; i < 30; i++ {
		reply.WriteString("@@ " + strconv.Itoa(i) + "\n-x\n+y\n")
	}
	ask := nextEditAsk{text: strings.Repeat("x\n", 40), cursorLine: 0, linesAround: 50}
	assertEqual(t, len(parseNextEdits(reply.String(), ask)), maxNextEdits)
}

// The diff Chad draws marks the changed words, not the whole line; columns
// are characters, and letters outside ASCII are never cut in half.
func TestAnEditCoversOnlyTheChangedWords(t *testing.T) {
	edit := changedWords(3, []string{"  é = total + 1"}, []string{"  é = totals + 1"})
	assertEqual(t, edit, textEdit{Range: textRange{Start: textPosition{3, 6}, End: textPosition{3, 11}}, Text: "totals"})

	edit = changedWords(0, []string{"e\u0301x"}, []string{"ex"})
	assertEqual(t, edit.Range.Start.Col, 0)
}
