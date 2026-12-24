package main

// Next edits, the pure part: the question for the model ("after these edits,
// what else must change?") and its reply turned into edits. No network, no
// Chad messages.

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxNextEdits      = 5
	nextEditMaxTokens = 400
)

const nextEditPrompt = `You predict the next edit inside a text editor.
You get the user's recent edits as a diff, and the file as it is now, each line as "number|text".
Find the other lines that must change because of the recent edits: uses of something renamed, calls whose arguments changed, code left inconsistent.
Reply with ONLY the changes, each in this form:
@@ <line number>
-<the line exactly as it is now, without its number>
+<the new line>
Rules:
- Only changes the recent edits clearly call for. No cleanups, no style changes, no comments.
- Keep the indentation exactly.
- Never undo the recent edits, and never change the line the cursor is on.
- At most 5 changes, the nearest to the cursor first.
- If nothing else must change, reply NONE. That is the usual answer.`

// nextEditAsk is what one question is about.
type nextEditAsk struct {
	model, languageID, path string
	text                    string
	cursorLine              int
	linesAround             int // sent before and after the cursor's line
	recent                  []lineChange
}

// textPosition and textRange are Chad's: 0-based, columns in characters.
type textPosition struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}

type textRange struct {
	Start textPosition `json:"start"`
	End   textPosition `json:"end"`
}

type textEdit struct {
	Range textRange `json:"range"`
	Text  string    `json:"text"`
}

func nextEditMessages(ask nextEditAsk) []message {
	var user strings.Builder
	fmt.Fprintf(&user, "Language: %s\nFile: %s\n\nRecent edits, oldest first:\n", ask.languageID, fileName(ask.path))
	for _, edit := range ask.recent {
		fmt.Fprintf(&user, "@@ %d\n", edit.line+1)
		for _, line := range edit.old {
			user.WriteString("-" + line + "\n")
		}
		for _, line := range edit.new {
			user.WriteString("+" + line + "\n")
		}
	}
	fmt.Fprintf(&user, "\nThe file now (the cursor is on line %d):\n", ask.cursorLine+1)
	lines := strings.Split(ask.text, "\n")
	first, end := ask.window(len(lines))
	for i := first; i < end; i++ {
		fmt.Fprintf(&user, "%d|%s\n", i+1, lines[i])
	}
	return []message{{Role: "system", Content: nextEditPrompt}, {Role: "user", Content: user.String()}}
}

// window is the lines sent to the model: [first, end).
func (ask nextEditAsk) window(lineCount int) (first, end int) {
	cursor := min(max(ask.cursorLine, 0), lineCount-1)
	return max(0, cursor-ask.linesAround), min(lineCount, cursor+ask.linesAround+1)
}

// changeHeader is "@@ 12", or a unified diff's "@@ -12,1 +12,1 @@".
var changeHeader = regexp.MustCompile(`^@@\s*-?(\d+)`)

// lineNumber is the "12|" some models copy from the file.
var lineNumber = regexp.MustCompile(`^\d+\|`)

// parseNextEdits reads the model's reply. A change is kept only when the lines
// it replaces are really there; edits come sorted from the top of the file.
func parseNextEdits(reply string, ask nextEditAsk) []textEdit {
	lines := strings.Split(ask.text, "\n")
	var kept []lineChange
	for _, change := range parseChanges(reply) {
		change, found := locate(change, lines, ask)
		if !found {
			continue
		}
		change = trimCommonLines(change)
		if len(change.old) == 0 && len(change.new) == 0 || atCursor(change, ask.cursorLine) || undoes(change, ask.recent) {
			continue
		}
		if slices.ContainsFunc(kept, func(other lineChange) bool { return overlap(other, change) }) {
			continue
		}
		if kept = append(kept, change); len(kept) == maxNextEdits {
			break
		}
	}
	slices.SortFunc(kept, func(a, b lineChange) int { return a.line - b.line })
	edits := make([]textEdit, 0, len(kept))
	for _, change := range kept {
		edits = append(edits, toTextEdit(change, lines))
	}
	return edits
}

// parseChanges splits the reply at its "@@" headers; anything else is ignored.
func parseChanges(reply string) []lineChange {
	var changes []lineChange
	for _, line := range strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n") {
		if header := changeHeader.FindStringSubmatch(line); header != nil {
			number, err := strconv.Atoi(header[1])
			if err != nil {
				number = 0 // absurdly long: found by its text, or not at all
			}
			changes = append(changes, lineChange{line: number - 1})
			continue
		}
		if len(changes) == 0 || line == "" {
			continue
		}
		change := &changes[len(changes)-1]
		text := line[1:]
		switch line[0] {
		case '-':
			change.old = append(change.old, text)
		case '+':
			change.new = append(change.new, text)
		case ' ':
			change.old, change.new = append(change.old, text), append(change.new, text)
		}
	}
	return changes
}

// locate finds the lines a change replaces: where it says, else the only other
// place among the lines sent that has them. The lines must be the same; only
// their indentation may be off, and then the file's is used.
func locate(change lineChange, lines []string, ask nextEditAsk) (lineChange, bool) {
	if len(change.old) == 0 {
		return change, false
	}
	first, end := ask.window(len(lines))
	plain := withoutLineNumbers(change)
	for _, candidate := range []lineChange{change, plain} {
		if found, ok := placeOf(candidate, lines, first, end, lineChange.sameAs); ok {
			return found, true
		}
	}
	return placeOf(plain, lines, first, end, lineChange.indentedAs)
}

// placeOf tries `fit` at the change's own line, then everywhere in [first, end).
func placeOf(change lineChange, lines []string, first, end int, fit func(lineChange, []string) (lineChange, bool)) (lineChange, bool) {
	fitAt := func(at int) (lineChange, bool) {
		if at < first || at+len(change.old) > end {
			return change, false
		}
		fitted, ok := fit(change, lines[at:at+len(change.old)])
		fitted.line = at
		return fitted, ok
	}
	if fitted, ok := fitAt(change.line); ok {
		return fitted, true
	}
	var found []lineChange
	for at := first; at < end; at++ {
		if fitted, ok := fitAt(at); ok {
			found = append(found, fitted)
		}
	}
	if len(found) != 1 {
		return change, false
	}
	return found[0], true
}

func (c lineChange) sameAs(actual []string) (lineChange, bool) {
	return c, slices.Equal(c.old, actual)
}

// indentedAs moves the change to the indentation of the actual lines; ok when
// its old lines are then the actual ones.
func (c lineChange) indentedAs(actual []string) (lineChange, bool) {
	wrong, right := c.old[0][:indentWidth(c.old[0])], actual[0][:indentWidth(actual[0])]
	if strings.TrimSpace(actual[0]) == "" {
		return c, false
	}
	move := func(lines []string) []string {
		moved := make([]string, len(lines))
		for i, line := range lines {
			moved[i] = line
			if rest, ok := strings.CutPrefix(line, wrong); ok && line != "" {
				moved[i] = right + rest
			}
		}
		return moved
	}
	c.old, c.new = move(c.old), move(c.new)
	return c.sameAs(actual)
}

func withoutLineNumbers(change lineChange) lineChange {
	strip := func(lines []string) []string {
		stripped := make([]string, len(lines))
		for i, line := range lines {
			stripped[i] = lineNumber.ReplaceAllString(line, "")
		}
		return stripped
	}
	return lineChange{line: change.line, old: strip(change.old), new: strip(change.new)}
}

// atCursor: on the cursor's line, or a new line right below it: ghost text's place.
func atCursor(change lineChange, cursorLine int) bool {
	if len(change.old) == 0 {
		return change.line == cursorLine+1
	}
	return change.line <= cursorLine && cursorLine < change.line+len(change.old)
}

// undoes: the change puts back what the user just replaced.
func undoes(change lineChange, recent []lineChange) bool {
	return slices.ContainsFunc(recent, func(edit lineChange) bool {
		return slices.Equal(edit.new, change.old) && slices.Equal(edit.old, change.new)
	})
}

func overlap(a, b lineChange) bool {
	if a.line == b.line {
		return true
	}
	return a.line < b.line+len(b.old) && b.line < a.line+len(a.old)
}

// toTextEdit turns whole lines into the edit Chad makes.
func toTextEdit(change lineChange, lines []string) textEdit {
	end := change.line + len(change.old)
	lineEnd := func(line int) textPosition { return textPosition{line, len([]rune(lines[line]))} }
	switch {
	case len(change.old) > 0 && len(change.new) > 0:
		return changedWords(change.line, change.old, change.new)
	case end < len(lines): // lines added before `end`, or removed with their line breaks
		text := ""
		if len(change.new) > 0 {
			text = strings.Join(change.new, "\n") + "\n"
		}
		return textEdit{Range: textRange{textPosition{change.line, 0}, textPosition{end, 0}}, Text: text}
	case change.line == 0: // the whole file removed
		return textEdit{Range: textRange{textPosition{0, 0}, lineEnd(len(lines) - 1)}}
	default: // at the end of the file: the line break before goes or comes too
		text := ""
		if len(change.new) > 0 {
			text = "\n" + strings.Join(change.new, "\n")
		}
		return textEdit{Range: textRange{lineEnd(change.line - 1), lineEnd(len(lines) - 1)}, Text: text}
	}
}

// changedWords is the edit from `oldLines` (starting at line `line`) to
// `newLines` without the words they start and end with alike.
func changedWords(line int, oldLines, newLines []string) textEdit {
	before, after := []rune(strings.Join(oldLines, "\n")), []rune(strings.Join(newLines, "\n"))
	start, shortest := 0, min(len(before), len(after))
	for start < shortest && before[start] == after[start] {
		start++
	}
	for start > 0 && (cutsWord(before, start) || cutsWord(after, start)) {
		start--
	}
	tail := 0
	for tail < shortest-start && before[len(before)-1-tail] == after[len(after)-1-tail] {
		tail++
	}
	for tail > 0 && (cutsWord(before, len(before)-tail) || cutsWord(after, len(after)-tail)) {
		tail--
	}
	position := func(at int) textPosition {
		text := string(before[:at])
		return textPosition{line + strings.Count(text, "\n"), len([]rune(text[strings.LastIndex(text, "\n")+1:]))}
	}
	return textEdit{Range: textRange{position(start), position(len(before) - tail)}, Text: string(after[start : len(after)-tail])}
}

// cutsWord: a cut at `at` would split a word, or a letter from its accents
// (everything outside ASCII counts as part of a word).
func cutsWord(text []rune, at int) bool {
	return at > 0 && at < len(text) && isWordRune(text[at-1]) && isWordRune(text[at])
}

func isWordRune(r rune) bool {
	return r == '_' || r > 127 || '0' <= r && r <= '9' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
}
