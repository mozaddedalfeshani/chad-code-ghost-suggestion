package main

// Pure helpers: no network, no Chad messages.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const cursorMarker = "<CURSOR>"

const systemPrompt = `You are a code completion engine inside a text editor.
The user's file is given with <CURSOR> where the cursor is.
Reply with ONLY code: no explanation, no markdown, no code fences.
Start by repeating the current line from its first character up to <CURSOR>, then continue from there.
If the current line is finished, continue on a new line with the right indentation. Never stop after only the repeated line.
If the cursor is on an empty line (the user just pressed Enter), write the code that belongs on that line and the next few, with the right indentation; do not repeat the line above.
Do not repeat code that is after the cursor.
Keep it short: finish the current line or the current small block.
If nothing useful fits, reply with an empty message.`

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// splitAtCursor cuts the document at the cursor. col counts characters (code points), as Chad does.
func splitAtCursor(text string, line, col, linesBefore, linesAfter int) (prefix, suffix string) {
	lines := strings.Split(text, "\n")
	line, col = max(line, 0), max(col, 0)
	if line >= len(lines) {
		line = len(lines) - 1
		col = int(^uint(0) >> 1)
	}
	chars := []rune(lines[line])
	col = min(col, len(chars))

	before := lines[max(0, line-linesBefore):line]
	after := lines[line+1 : min(len(lines), line+1+max(linesAfter, 0))]
	prefix = strings.Join(append(slices.Clone(before), string(chars[:col])), "\n")
	suffix = strings.Join(append([]string{string(chars[col:])}, after...), "\n")
	return prefix, suffix
}

func fileName(path string) string {
	return path[strings.LastIndexAny(path, `/\`)+1:]
}

var sensitiveNames = []string{
	".env", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", ".npmrc", ".pypirc", ".netrc", "credentials", "credentials.json",
	"secret.json", "secrets.json", "secret.yml", "secrets.yml", "secret.yaml", "secrets.yaml", "secret.toml", "secrets.toml",
}

var keyEndings = []string{".pem", ".key", ".p12", ".pfx", ".keystore", ".jks"}

// isSensitivePath: files whose text must never leave the machine.
func isSensitivePath(path string) bool {
	name := strings.ToLower(fileName(path))
	if slices.Contains(sensitiveNames, name) || strings.HasPrefix(name, ".env.") {
		return true
	}
	return slices.ContainsFunc(keyEndings, func(ending string) bool { return strings.HasSuffix(name, ending) })
}

func buildMessages(prefix, suffix, languageID, path string) []message {
	user := fmt.Sprintf("Language: %s\nFile: %s\n\n%s%s%s", languageID, fileName(path), prefix, cursorMarker, suffix)
	return []message{{Role: "system", Content: systemPrompt}, {Role: "user", Content: user}}
}

func stripFences(text string) string {
	trimmed := strings.TrimSpace(text)
	newline := strings.Index(trimmed, "\n")
	fenceEnd := len(trimmed) - 3
	if newline < 0 || !strings.HasPrefix(trimmed, "```") || !strings.HasSuffix(trimmed, "```") || newline+1 > fenceEnd {
		return text
	}
	return strings.TrimSuffix(trimmed[newline+1:fenceEnd], "\n")
}

// dropEchoedPrefix: models often repeat the lines before the cursor; Chad inserts at the cursor, so drop the repeat.
func dropEchoedPrefix(text, prefix string) string {
	lines := strings.Split(prefix, "\n")
	cursorLine := lines[len(lines)-1]
	// Right after Enter: the cursor is on a new line that is empty or only indented.
	newLine := strings.TrimSpace(cursorLine) == "" && len(lines) > 1
	reply := strings.TrimLeft(text, " \t\r\n")
	// Longest repeat first: from up to 20 lines back down to the current line.
	for first := max(0, len(lines)-20); first < len(lines); first++ {
		repeated := strings.TrimLeft(strings.Join(lines[first:], "\n"), " \t\r\n")
		if newLine {
			// The echo may stop at the end of the line above.
			repeated = strings.TrimRight(repeated, " \t\r\n")
		}
		if repeated != "" && strings.HasPrefix(reply, repeated) {
			text = reply[len(repeated):]
			break
		}
	}
	if newLine || strings.TrimSpace(cursorLine) == "" {
		return dropTypedIndent(text, cursorLine)
	}
	return text
}

// dropTypedIndent: on a new line the cursor is already past `indent`, so the
// suggestion starts on this line (no leading newline) and adds only the indent
// the line doesn't have yet.
func dropTypedIndent(text, indent string) string {
	text = strings.TrimLeft(text, "\r\n")
	for _, char := range indent {
		if !strings.HasPrefix(text, string(char)) {
			break
		}
		text = text[len(string(char)):]
	}
	return text
}

// dropExistingSuffix: text the editor already has after the cursor (an auto-closed `)`,
// or the closing `}` on the line below) must not be added twice.
func dropExistingSuffix(text, suffix string) string {
	suffixLines := strings.Split(suffix, "\n")
	rest := strings.TrimSpace(suffixLines[0])
	trimmed := strings.TrimRight(text, " \t\r\n")
	if rest != "" {
		if strings.HasSuffix(trimmed, rest) {
			return strings.TrimSuffix(trimmed, rest)
		}
		return text
	}
	// Nothing after the cursor on its line: a last line that is the next line below
	// (indentation included) is dropped.
	below := ""
	for _, line := range suffixLines[1:] {
		if strings.TrimSpace(line) != "" {
			below = strings.TrimRight(line, " \t\r")
			break
		}
	}
	cut := strings.LastIndex(trimmed, "\n")
	if below != "" && cut >= 0 && trimmed[cut+1:] == below {
		return trimmed[:cut]
	}
	return text
}

// strayFence is a lone "```" or "```lang" line.
var strayFence = regexp.MustCompile("^```[\\w+#.-]*$")

// dropStrayFences: a lone fence line some models add first or last.
func dropStrayFences(text string) string {
	lines := strings.Split(text, "\n")
	if len(lines) > 1 && strayFence.MatchString(strings.TrimSpace(lines[0])) {
		lines = lines[1:]
	}
	if last := len(lines) - 1; last > 0 && strayFence.MatchString(strings.TrimSpace(lines[last])) {
		lines = lines[:last]
	}
	return strings.Join(lines, "\n")
}

// indentWidth counts the spaces and tabs a line starts with.
func indentWidth(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

// stopAtBlockEnd keeps the suggestion inside the cursor's block: it ends before
// the first later line indented less than the cursor's line (where that block closes).
func stopAtBlockEnd(text, prefix string) string {
	cursorLine := prefix[strings.LastIndex(prefix, "\n")+1:]
	limit := indentWidth(cursorLine)
	lines := strings.Split(text, "\n")
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" || indentWidth(lines[i]) >= limit {
			continue
		}
		if closesBlock(lines[i]) {
			i++ // the line closing the block is part of it (dropped later if it's already below)
		}
		return strings.Join(lines[:i], "\n")
	}
	return text
}

// closesBlock: a line that only closes brackets (`}`, `});`, `]`) or a block (`end`).
func closesBlock(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed == "end" || (trimmed != "" && strings.Trim(trimmed, "})];,") == "")
}

// echoedHeader is buildMessages' "Language: …" / "File: …" lines, which some models repeat.
var echoedHeader = regexp.MustCompile(`^\s*Language: [^\n]*\n(?:File: [^\n]*\n)?`)

// cleanSuggestion returns "" when nothing useful is left.
func cleanSuggestion(raw, prefix, suffix string) string {
	text := echoedHeader.ReplaceAllString(dropStrayFences(stripFences(raw)), "")
	text = strings.ReplaceAll(text, cursorMarker, "")
	text = stopAtBlockEnd(dropEchoedPrefix(text, prefix), prefix)
	text = strings.TrimRight(dropExistingSuffix(text, suffix), " \t\r\n")
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

// cache is a small least-recently-set cache, so the same spot doesn't cost a second request.
type cache struct {
	limit   int
	keys    []string
	entries map[string]string
}

func newCache(limit int) *cache {
	return &cache{limit: limit, entries: map[string]string{}}
}

func (c *cache) get(key string) (string, bool) {
	value, found := c.entries[key]
	return value, found
}

func (c *cache) set(key, value string) {
	c.keys = slices.DeleteFunc(c.keys, func(k string) bool { return k == key })
	c.keys = append(c.keys, key)
	c.entries[key] = value
	if len(c.keys) > c.limit {
		delete(c.entries, c.keys[0])
		c.keys = c.keys[1:]
	}
}
