"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const { splitAtCursor, buildMessages, cleanSuggestion, makeCache } = require("../src/ghost");

test("splitAtCursor cuts the text at line/col", () => {
  const text = "a = 1\nprint(a)\nb = 2\n";
  const { prefix, suffix } = splitAtCursor(text, { line: 1, col: 5 }, 100, 100);
  assert.equal(prefix, "a = 1\nprint");
  assert.equal(suffix, "(a)\nb = 2\n");
});

test("splitAtCursor counts characters, not UTF-16 units", () => {
  const { prefix, suffix } = splitAtCursor("x = '😀b'", { line: 0, col: 6 }, 10, 10);
  assert.equal(prefix, "x = '😀");
  assert.equal(suffix, "b'");
});

test("splitAtCursor keeps only the nearest lines", () => {
  const text = "l0\nl1\nl2\nl3\nl4";
  const { prefix, suffix } = splitAtCursor(text, { line: 2, col: 1 }, 1, 1);
  assert.equal(prefix, "l1\nl");
  assert.equal(suffix, "2\nl3");
});

test("splitAtCursor clamps a cursor past the end", () => {
  const { prefix, suffix } = splitAtCursor("ab", { line: 5, col: 9 }, 10, 10);
  assert.equal(prefix, "ab");
  assert.equal(suffix, "");
});

test("buildMessages wraps prefix and suffix around a cursor marker", () => {
  const messages = buildMessages({ prefix: "def f(", suffix: "):", languageId: "python", path: "/p/a.py" });
  assert.equal(messages[0].role, "system");
  assert.match(messages[1].content, /def f\(<CURSOR>\):/);
  assert.match(messages[1].content, /python/);
});

test("cleanSuggestion strips code fences", () => {
  assert.equal(cleanSuggestion("```python\nreturn a\n```", "", ""), "return a");
});

test("cleanSuggestion drops a repeated prefix line", () => {
  assert.equal(cleanSuggestion("def add(a, b):\n    return a + b", "def add(", ""), "a, b):\n    return a + b");
});

test("cleanSuggestion drops text that is already after the cursor", () => {
  assert.equal(cleanSuggestion("a, b)", "f(", ")"), "a, b");
});

test("cleanSuggestion returns null for empty or whitespace", () => {
  assert.equal(cleanSuggestion("   \n", "", ""), null);
  assert.equal(cleanSuggestion(null, "", ""), null);
});

test("cleanSuggestion removes a <CURSOR> marker the model echoed", () => {
  assert.equal(cleanSuggestion("<CURSOR>x + 1", "", ""), "x + 1");
});

test("makeCache returns stored values and evicts the oldest", () => {
  const cache = makeCache(2);
  cache.set("a", "1");
  cache.set("b", "2");
  cache.set("c", "3");
  assert.equal(cache.get("a"), undefined);
  assert.equal(cache.get("c"), "3");
});

test("isSensitivePath flags secret files and keeps normal code", () => {
  const { isSensitivePath } = require("../src/ghost");
  for (const path of ["/p/.env", "/p/.env.local", "/p/id_rsa", "/p/certs/server.pem", "/p/a.key", "/p/.npmrc", "/p/credentials.json", "C:\\p\\.env.production"]) {
    assert.equal(isSensitivePath(path), true, path);
  }
  for (const path of ["/p/src/env.ts", "/p/main.py", "/p/keyboard.js", "/p/README.md"]) {
    assert.equal(isSensitivePath(path), false, path);
  }
});

test("cleanSuggestion keeps the newline when the model repeats a finished line", () => {
  const prefix = 'def greet():\n    print("Welcome!")';
  const raw = '    print("Welcome!")\n    return "Greeted"';
  assert.equal(cleanSuggestion(raw, prefix, ""), '\n    return "Greeted"');
});

test("cleanSuggestion drops extra indent on a blank indented line", () => {
  assert.equal(cleanSuggestion("    return 1", "def f():\n    ", ""), "return 1");
});

test("buildMessages asks the model to repeat the current line first", () => {
  const [system] = buildMessages({ prefix: "x", suffix: "", languageId: "python", path: "a.py" });
  assert.match(system.content, /start by repeating the current line/i);
});

test("cleanSuggestion drops several repeated lines before the cursor", () => {
  const prefix = "def add(a, b):\n    return a ";
  assert.equal(cleanSuggestion("def add(a, b):\n    return a + b", prefix, ""), "+ b");
});

test("cleanSuggestion drops a repeated block on a blank indented line", () => {
  const prefix = 'def greet():\n    print("hi")\n    ';
  const raw = 'def greet():\n    print("hi")\n    return "greeted"';
  assert.equal(cleanSuggestion(raw, prefix, ""), 'return "greeted"');
});
