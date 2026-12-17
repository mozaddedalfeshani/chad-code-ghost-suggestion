package main

// Pure helpers: no network, no Chad messages.

import (
	"fmt"
	"slices"
	"strings"
)

const cursorMarker = "<CURSOR>"

const systemPrompt = `You are a code completion engine inside a text editor.
The user's file is given with <CURSOR> where the cursor is.
Reply with ONLY code: no explanation, no markdown, no code fences.
Start by repeating the current line from its first character up to <CURSOR>, then continue from there.
If the current line is finished, continue on a new line with the right indentation. Never stop after only the repeated line.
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
	reply := strings.TrimLeft(text, " \t\r\n")
	// Longest repeat first: from up to 20 lines back down to the current line.
	for first := max(0, len(lines)-20); first < len(lines); first++ {
		repeated := strings.TrimLeft(strings.Join(lines[first:], "\n"), " \t\r\n")
		if repeated != "" && strings.HasPrefix(reply, repeated) {
			return reply[len(repeated):]
		}
	}
	// Cursor already sits after the indentation: the model's own indent would be doubled.
	if strings.TrimSpace(lines[len(lines)-1]) == "" {
		return strings.TrimLeft(text, " \t")
	}
	return text
}

// dropExistingSuffix: text the editor already has after the cursor (an auto-closed `)`) must not be added twice.
func dropExistingSuffix(text, suffix string) string {
	rest := strings.TrimSpace(strings.SplitN(suffix, "\n", 2)[0])
	trimmed := strings.TrimRight(text, " \t\r\n")
	if rest != "" && strings.HasSuffix(trimmed, rest) {
		return strings.TrimSuffix(trimmed, rest)
	}
	return text
}

// cleanSuggestion returns "" when nothing useful is left.
func cleanSuggestion(raw, prefix, suffix string) string {
	text := strings.ReplaceAll(stripFences(raw), cursorMarker, "")
	text = dropEchoedPrefix(text, prefix)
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
