package main

// Two speed-ups that need no network:
//   - typedThrough: the user typed what a suggestion says, so the rest of it is
//     still right: show it at once instead of asking the model again.
//   - enough: while the reply streams in, say when the cursor's block is closed,
//     so the request can stop early (cleanSuggestion would cut the rest anyway).

import "strings"

// shiftedTail is how much of the old prefix must be found again when the
// prefix window moved (a newline pushed its first line out).
const shiftedTail = 400

// typedThrough returns what is left of `suggestion` (asked at oldPrefix) now
// that the cursor is at newPrefix; ok is false when it doesn't fit.
func typedThrough(oldPrefix, suggestion, newPrefix string) (rest string, ok bool) {
	typed, found := typedSince(oldPrefix, newPrefix)
	if !found || typed == "" || !strings.HasPrefix(suggestion, typed) {
		return "", false
	}
	rest = suggestion[len(typed):]
	if strings.TrimSpace(rest) == "" {
		return "", false
	}
	return rest, true
}

// typedSince is the text added at the end of oldPrefix to make newPrefix.
func typedSince(oldPrefix, newPrefix string) (string, bool) {
	if strings.HasPrefix(newPrefix, oldPrefix) {
		return newPrefix[len(oldPrefix):], true
	}
	// The window starts lines_before lines up: after a newline its first line drops out.
	tail := oldPrefix[max(0, len(oldPrefix)-shiftedTail):]
	at := strings.LastIndex(newPrefix, tail)
	if len(tail) < len(oldPrefix) && at >= 0 && strings.Contains(newPrefix[at+len(tail):], "\n") {
		return newPrefix[at+len(tail):], true
	}
	return "", false
}

// enough says whether the reply so far (raw, still streaming) already closes
// the cursor's block. Only finished lines count, and never while the model
// may still be repeating the lines before the cursor.
func enough(raw, prefix string) bool {
	cut := strings.LastIndex(raw, "\n")
	if cut < 0 {
		return false
	}
	text := echoedHeader.ReplaceAllString(dropStrayFences(raw[:cut]), "")
	text = dropEchoedPrefix(strings.ReplaceAll(text, cursorMarker, ""), prefix)
	if startsWithAPrefixLine(text, prefix) {
		return false
	}
	return stopAtBlockEnd(text, prefix) != text
}

// startsWithAPrefixLine: the first non-blank line of text is one of the lines
// before the cursor (the model is echoing them, its indentation means nothing yet).
func startsWithAPrefixLine(text, prefix string) bool {
	first := ""
	for _, line := range strings.Split(text, "\n") {
		if first = strings.TrimSpace(line); first != "" {
			break
		}
	}
	if first == "" {
		return false
	}
	lines := strings.Split(prefix, "\n")
	for _, line := range lines[max(0, len(lines)-20):] {
		if strings.TrimSpace(line) == first {
			return true
		}
	}
	return false
}
