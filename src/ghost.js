"use strict";

// Pure helpers: no network, no Chad messages. Tested in test/ghost.test.js.

const CURSOR = "<CURSOR>";

const SYSTEM_PROMPT = [
  "You are a code completion engine inside a text editor.",
  `The user's file is given with ${CURSOR} where the cursor is.`,
  "Reply with ONLY code: no explanation, no markdown, no code fences.",
  `Start by repeating the current line from its first character up to ${CURSOR}, then continue from there.`,
  "If the current line is finished, continue on a new line with the right indentation. Never stop after only the repeated line.",
  "Do not repeat code that is after the cursor.",
  "Keep it short: finish the current line or the current small block.",
  "If nothing useful fits, reply with an empty message.",
].join("\n");

// Cut the document at the cursor. `col` counts characters (code points), as Chad does.
function splitAtCursor(text, position, linesBefore, linesAfter) {
  const lines = String(text).split("\n");
  let line = Math.max(0, position.line);
  let col = Math.max(0, position.col);
  if (line >= lines.length) {
    line = lines.length - 1;
    col = Infinity;
  }
  const chars = Array.from(lines[line]);
  col = Math.min(col, chars.length);

  const before = lines.slice(Math.max(0, line - linesBefore), line);
  const after = lines.slice(line + 1, line + 1 + linesAfter);
  const prefix = [...before, chars.slice(0, col).join("")].join("\n");
  const suffix = [chars.slice(col).join(""), ...after].join("\n");
  return { prefix, suffix };
}

const SENSITIVE_FILE = /^(\.env(\..*)?|id_(rsa|dsa|ecdsa|ed25519)|\.npmrc|\.pypirc|\.netrc|credentials(\.json)?|secrets?\.(json|ya?ml|toml)|.*\.(pem|key|p12|pfx|keystore|jks))$/i;

// Files whose text must never leave the machine.
function isSensitivePath(path) {
  const fileName = String(path || "").split(/[\\/]/).pop();
  return SENSITIVE_FILE.test(fileName);
}

function buildMessages({ prefix, suffix, languageId, path }) {
  const fileName = String(path || "").split(/[\\/]/).pop();
  const user = `Language: ${languageId}\nFile: ${fileName}\n\n${prefix}${CURSOR}${suffix}`;
  return [
    { role: "system", content: SYSTEM_PROMPT },
    { role: "user", content: user },
  ];
}

function stripFences(text) {
  const fenced = /^\s*```[^\n]*\n([\s\S]*?)\n?```\s*$/.exec(text);
  return fenced ? fenced[1] : text;
}

// Models often repeat the lines before the cursor; Chad inserts at the cursor, so drop the repeat.
function dropEchoedPrefix(text, prefix) {
  const lines = prefix.split("\n");
  const reply = text.trimStart();
  // Longest repeat first: from up to 20 lines back down to the current line.
  for (let first = Math.max(0, lines.length - 20); first < lines.length; first++) {
    const repeated = lines.slice(first).join("\n").trimStart();
    if (repeated && reply.startsWith(repeated)) return reply.slice(repeated.length);
  }
  // Cursor already sits after the indentation: the model's own indent would be doubled.
  if (!lines[lines.length - 1].trim()) return text.replace(/^[ \t]+/, "");
  return text;
}

// Text the editor already has after the cursor (an auto-closed `)`) must not be added twice.
function dropExistingSuffix(text, suffix) {
  const rest = suffix.split("\n")[0].trim();
  if (rest && text.trimEnd().endsWith(rest)) return text.trimEnd().slice(0, -rest.length);
  return text;
}

function cleanSuggestion(raw, prefix, suffix) {
  if (typeof raw !== "string") return null;
  let text = stripFences(raw).split(CURSOR).join("");
  text = dropEchoedPrefix(text, prefix);
  text = dropExistingSuffix(text, suffix).trimEnd();
  return text.trim() ? text : null;
}

// Small least-recently-set cache, so the same spot doesn't cost a second request.
function makeCache(limit) {
  const map = new Map();
  return {
    get: (key) => map.get(key),
    set(key, value) {
      map.delete(key);
      map.set(key, value);
      if (map.size > limit) map.delete(map.keys().next().value);
    },
  };
}

module.exports = { splitAtCursor, isSensitivePath, buildMessages, cleanSuggestion, makeCache };
