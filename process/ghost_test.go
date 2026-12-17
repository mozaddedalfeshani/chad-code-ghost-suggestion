package main

import (
	"strings"
	"testing"
)

func TestSplitCutsTheTextAtLineAndCol(t *testing.T) {
	prefix, suffix := splitAtCursor("a = 1\nprint(a)\nb = 2\n", 1, 5, 100, 100)
	assertEqual(t, prefix, "a = 1\nprint")
	assertEqual(t, suffix, "(a)\nb = 2\n")
}

func TestSplitCountsCharactersNotBytes(t *testing.T) {
	prefix, suffix := splitAtCursor("x = '😀b'", 0, 6, 10, 10)
	assertEqual(t, prefix, "x = '😀")
	assertEqual(t, suffix, "b'")
}

func TestSplitKeepsOnlyTheNearestLines(t *testing.T) {
	prefix, suffix := splitAtCursor("l0\nl1\nl2\nl3\nl4", 2, 1, 1, 1)
	assertEqual(t, prefix, "l1\nl")
	assertEqual(t, suffix, "2\nl3")
}

func TestSplitClampsACursorPastTheEnd(t *testing.T) {
	prefix, suffix := splitAtCursor("ab", 5, 9, 10, 10)
	assertEqual(t, prefix, "ab")
	assertEqual(t, suffix, "")
}

func TestSplitClampsANegativeCursor(t *testing.T) {
	prefix, suffix := splitAtCursor("ab", -1, -4, 10, 10)
	assertEqual(t, prefix, "")
	assertEqual(t, suffix, "ab")
}

func TestMessagesWrapPrefixAndSuffixAroundACursorMarker(t *testing.T) {
	messages := buildMessages("def f(", "):", "python", "/p/a.py")
	assertEqual(t, messages[0].Role, "system")
	for _, want := range []string{"def f(<CURSOR>):", "python", "File: a.py"} {
		if !strings.Contains(messages[1].Content, want) {
			t.Errorf("user message misses %q", want)
		}
	}
}

func TestMessagesAskTheModelToRepeatTheCurrentLineFirst(t *testing.T) {
	system := strings.ToLower(buildMessages("x", "", "python", "a.py")[0].Content)
	if !strings.Contains(system, "start by repeating the current line") {
		t.Error("system prompt does not ask to repeat the current line")
	}
}

func TestCleanSuggestion(t *testing.T) {
	cases := []struct {
		name, raw, prefix, suffix, want string
	}{
		{"strips code fences", "```python\nreturn a\n```", "", "", "return a"},
		{"keeps text that only looks like a fence", "```", "", "", "```"},
		{"drops a repeated prefix line", "def add(a, b):\n    return a + b", "def add(", "", "a, b):\n    return a + b"},
		{"drops text already after the cursor", "a, b)", "f(", ")", "a, b"},
		{"removes an echoed cursor marker", "<CURSOR>x + 1", "", "", "x + 1"},
		{"keeps the newline when a finished line is repeated", "    print(\"Welcome!\")\n    return \"Greeted\"", "def greet():\n    print(\"Welcome!\")", "", "\n    return \"Greeted\""},
		{"drops extra indent on a blank indented line", "    return 1", "def f():\n    ", "", "return 1"},
		{"drops several repeated lines", "def add(a, b):\n    return a + b", "def add(a, b):\n    return a ", "", "+ b"},
		{"drops a repeated block on a blank indented line", "def greet():\n    print(\"hi\")\n    return \"greeted\"", "def greet():\n    print(\"hi\")\n    ", "", "return \"greeted\""},
		{"is empty for whitespace", "   \n", "", "", ""},
		// Right after Enter (the cursor on a new, empty or indented line):
		{"keeps the model's indent on an empty new line", "  Widget build() {}", "class MyApp {\n", "\n}", "  Widget build() {}"},
		{"adds only the indent the new line doesn't have yet", "    return 1", "def f():\n  ", "", "  return 1"},
		{"is empty when the model only repeats the line above", "class MyApp {", "class MyApp {\n  ", "\n}", ""},
		{"drops the line above and its newline when repeated", "class MyApp {\n  Widget build() {}", "class MyApp {\n  ", "\n}", "Widget build() {}"},
		{"adds no blank line on a new line", "\n  Widget build() {}", "class MyApp {\n  ", "\n}", "Widget build() {}"},
		{"drops a closing line that is already below", "  int x = 1;\n}", "class A {\n  ", "\n}", "int x = 1;"},
		{"keeps a closing line that isn't below", "  int x = 1;\n}", "class A {\n  ", "", "int x = 1;\n}"},
		// Seen from real models: stop where the cursor's block ends.
		{"stops at the end of the cursor's block", "@override\n  Widget build(BuildContext context) {\n    return const Text('hi');\n  }\n}\n\nvoid main() {\n  runApp(const MyApp());", "class MyApp extends StatelessWidget {\n  ", "\n}\n\nvoid main() {\n  runApp(const MyApp());\n}\n", "@override\n  Widget build(BuildContext context) {\n    return const Text('hi');\n  }"},
		{"stops before a closing brace that ends the block", "return lo;\n  }", "function clamp(x, lo, hi) {\n  if (x < lo) {\n    ", "\n  }\n}\n", "return lo;"},
		{"keeps a block opened in the suggestion", "if x:\n        return 1\n    return 2", "def f(x):\n    ", "", "if x:\n        return 1\n    return 2"},
		{"drops an echoed prompt header and the echoed file", "Language: dart\nFile: main.dart\n\nclass MyApp extends StatelessWidget {\n  @override\n  Widget build(BuildContext context) => const Text('hi');\n}", "class MyApp extends StatelessWidget {\n  ", "\n}\n", "@override\n  Widget build(BuildContext context) => const Text('hi');"},
		{"drops a stray closing fence", "return a + b\n```", "def add(a, b):\n    ", "", "return a + b"},
		{"drops a stray opening fence", "```python\nreturn a + b", "def add(a, b):\n    ", "", "return a + b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertEqual(t, cleanSuggestion(c.raw, c.prefix, c.suffix), c.want)
		})
	}
}

func TestCacheReturnsValuesAndEvictsTheOldest(t *testing.T) {
	cache := newCache(2)
	cache.set("a", "1")
	cache.set("b", "2")
	cache.set("c", "3")
	if _, found := cache.get("a"); found {
		t.Error("oldest entry was kept")
	}
	value, _ := cache.get("c")
	assertEqual(t, value, "3")
}

func TestSensitivePathsAreFlaggedAndNormalCodeIsNot(t *testing.T) {
	secret := []string{
		"/p/.env", "/p/.env.local", "/p/id_rsa", "/p/certs/server.pem", "/p/a.key", "/p/.npmrc",
		"/p/credentials.json", `C:\p\.env.production`, "/p/secrets.yaml", "/p/ID_RSA",
	}
	for _, path := range secret {
		if !isSensitivePath(path) {
			t.Errorf("%s should be sensitive", path)
		}
	}
	for _, path := range []string{"/p/src/env.ts", "/p/main.py", "/p/keyboard.js", "/p/README.md", "/p/secrets.go"} {
		if isSensitivePath(path) {
			t.Errorf("%s should not be sensitive", path)
		}
	}
}

func assertEqual[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %#v, want %#v", got, want)
	}
}
