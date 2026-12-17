// Pure helpers: no network, no Chad messages.

use serde_json::{json, Value};

const CURSOR: &str = "<CURSOR>";

const SYSTEM_PROMPT: &str = "You are a code completion engine inside a text editor.
The user's file is given with <CURSOR> where the cursor is.
Reply with ONLY code: no explanation, no markdown, no code fences.
Start by repeating the current line from its first character up to <CURSOR>, then continue from there.
If the current line is finished, continue on a new line with the right indentation. Never stop after only the repeated line.
Do not repeat code that is after the cursor.
Keep it short: finish the current line or the current small block.
If nothing useful fits, reply with an empty message.";

/// Cut the document at the cursor. `col` counts characters (code points), as Chad does.
pub fn split_at_cursor(text: &str, line: i64, col: i64, lines_before: usize, lines_after: usize) -> (String, String) {
    let lines: Vec<&str> = text.split('\n').collect();
    let mut line = line.max(0) as usize;
    let mut col = col.max(0) as usize;
    if line >= lines.len() {
        line = lines.len() - 1;
        col = usize::MAX;
    }
    let chars: Vec<char> = lines[line].chars().collect();
    col = col.min(chars.len());

    let before = &lines[line.saturating_sub(lines_before)..line];
    let after_end = (line + 1 + lines_after).min(lines.len());
    let after = &lines[line + 1..after_end];

    let mut prefix_lines: Vec<String> = before.iter().map(|l| l.to_string()).collect();
    prefix_lines.push(chars[..col].iter().collect());
    let mut suffix_lines: Vec<String> = vec![chars[col..].iter().collect()];
    suffix_lines.extend(after.iter().map(|l| l.to_string()));
    (prefix_lines.join("\n"), suffix_lines.join("\n"))
}

fn file_name(path: &str) -> &str {
    path.rsplit(['/', '\\']).next().unwrap_or("")
}

/// Files whose text must never leave the machine.
pub fn is_sensitive_path(path: &str) -> bool {
    let name = file_name(path).to_lowercase();
    let exact = [
        ".env", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", ".npmrc", ".pypirc", ".netrc", "credentials", "credentials.json",
    ];
    let secret_files = ["json", "yml", "yaml", "toml"].iter().flat_map(|ext| [format!("secret.{ext}"), format!("secrets.{ext}")]);
    let key_endings = [".pem", ".key", ".p12", ".pfx", ".keystore", ".jks"];

    exact.contains(&name.as_str())
        || name.starts_with(".env.")
        || secret_files.into_iter().any(|secret| secret == name)
        || key_endings.iter().any(|ending| name.ends_with(ending))
}

pub fn build_messages(prefix: &str, suffix: &str, language_id: &str, path: &str) -> Value {
    let user = format!("Language: {language_id}\nFile: {}\n\n{prefix}{CURSOR}{suffix}", file_name(path));
    json!([
        { "role": "system", "content": SYSTEM_PROMPT },
        { "role": "user", "content": user },
    ])
}

fn strip_fences(text: &str) -> String {
    let trimmed = text.trim();
    let Some(newline) = trimmed.find('\n') else { return text.to_string() };
    let fence_end = trimmed.len().saturating_sub(3);
    if !trimmed.starts_with("```") || !trimmed.ends_with("```") || newline + 1 > fence_end {
        return text.to_string();
    }
    let inner = &trimmed[newline + 1..fence_end];
    inner.strip_suffix('\n').unwrap_or(inner).to_string()
}

/// Models often repeat the lines before the cursor; Chad inserts at the cursor, so drop the repeat.
fn drop_echoed_prefix(text: &str, prefix: &str) -> String {
    let lines: Vec<&str> = prefix.split('\n').collect();
    let reply = text.trim_start();
    // Longest repeat first: from up to 20 lines back down to the current line.
    for first in lines.len().saturating_sub(20)..lines.len() {
        let repeated = lines[first..].join("\n");
        let repeated = repeated.trim_start();
        if !repeated.is_empty() && reply.starts_with(repeated) {
            return reply[repeated.len()..].to_string();
        }
    }
    // Cursor already sits after the indentation: the model's own indent would be doubled.
    if lines.last().is_some_and(|last| last.trim().is_empty()) {
        return text.trim_start_matches([' ', '\t']).to_string();
    }
    text.to_string()
}

/// Text the editor already has after the cursor (an auto-closed `)`) must not be added twice.
fn drop_existing_suffix(text: &str, suffix: &str) -> String {
    let rest = suffix.split('\n').next().unwrap_or("").trim();
    let trimmed = text.trim_end();
    if !rest.is_empty() && trimmed.ends_with(rest) {
        return trimmed[..trimmed.len() - rest.len()].to_string();
    }
    text.to_string()
}

pub fn clean_suggestion(raw: Option<&str>, prefix: &str, suffix: &str) -> Option<String> {
    let text = strip_fences(raw?).replace(CURSOR, "");
    let text = drop_echoed_prefix(&text, prefix);
    let text = drop_existing_suffix(&text, suffix).trim_end().to_string();
    if text.trim().is_empty() {
        None
    } else {
        Some(text)
    }
}

/// Small least-recently-set cache, so the same spot doesn't cost a second request.
pub struct Cache {
    limit: usize,
    entries: Vec<(String, String)>,
}

impl Cache {
    pub fn new(limit: usize) -> Self {
        Cache { limit, entries: Vec::new() }
    }

    pub fn get(&self, key: &str) -> Option<String> {
        self.entries.iter().find(|(k, _)| k == key).map(|(_, v)| v.clone())
    }

    pub fn set(&mut self, key: String, value: String) {
        self.entries.retain(|(k, _)| *k != key);
        self.entries.push((key, value));
        if self.entries.len() > self.limit {
            self.entries.remove(0);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn clean(raw: &str, prefix: &str, suffix: &str) -> Option<String> {
        clean_suggestion(Some(raw), prefix, suffix)
    }

    #[test]
    fn split_cuts_the_text_at_line_and_col() {
        let (prefix, suffix) = split_at_cursor("a = 1\nprint(a)\nb = 2\n", 1, 5, 100, 100);
        assert_eq!(prefix, "a = 1\nprint");
        assert_eq!(suffix, "(a)\nb = 2\n");
    }

    #[test]
    fn split_counts_characters_not_bytes() {
        let (prefix, suffix) = split_at_cursor("x = '😀b'", 0, 6, 10, 10);
        assert_eq!(prefix, "x = '😀");
        assert_eq!(suffix, "b'");
    }

    #[test]
    fn split_keeps_only_the_nearest_lines() {
        let (prefix, suffix) = split_at_cursor("l0\nl1\nl2\nl3\nl4", 2, 1, 1, 1);
        assert_eq!(prefix, "l1\nl");
        assert_eq!(suffix, "2\nl3");
    }

    #[test]
    fn split_clamps_a_cursor_past_the_end() {
        let (prefix, suffix) = split_at_cursor("ab", 5, 9, 10, 10);
        assert_eq!(prefix, "ab");
        assert_eq!(suffix, "");
    }

    #[test]
    fn split_clamps_a_negative_cursor() {
        let (prefix, suffix) = split_at_cursor("ab", -1, -4, 10, 10);
        assert_eq!(prefix, "");
        assert_eq!(suffix, "ab");
    }

    #[test]
    fn messages_wrap_prefix_and_suffix_around_a_cursor_marker() {
        let messages = build_messages("def f(", "):", "python", "/p/a.py");
        assert_eq!(messages[0]["role"], "system");
        let user = messages[1]["content"].as_str().unwrap();
        assert!(user.contains("def f(<CURSOR>):"));
        assert!(user.contains("python"));
        assert!(user.contains("File: a.py"));
    }

    #[test]
    fn messages_ask_the_model_to_repeat_the_current_line_first() {
        let messages = build_messages("x", "", "python", "a.py");
        let system = messages[0]["content"].as_str().unwrap().to_lowercase();
        assert!(system.contains("start by repeating the current line"));
    }

    #[test]
    fn clean_strips_code_fences() {
        assert_eq!(clean("```python\nreturn a\n```", "", "").as_deref(), Some("return a"));
    }

    #[test]
    fn clean_keeps_text_that_only_looks_like_a_fence() {
        assert_eq!(clean("```", "", "").as_deref(), Some("```"));
    }

    #[test]
    fn clean_drops_a_repeated_prefix_line() {
        assert_eq!(clean("def add(a, b):\n    return a + b", "def add(", "").as_deref(), Some("a, b):\n    return a + b"));
    }

    #[test]
    fn clean_drops_text_already_after_the_cursor() {
        assert_eq!(clean("a, b)", "f(", ")").as_deref(), Some("a, b"));
    }

    #[test]
    fn clean_returns_none_for_empty_or_missing() {
        assert_eq!(clean("   \n", "", ""), None);
        assert_eq!(clean_suggestion(None, "", ""), None);
    }

    #[test]
    fn clean_removes_an_echoed_cursor_marker() {
        assert_eq!(clean("<CURSOR>x + 1", "", "").as_deref(), Some("x + 1"));
    }

    #[test]
    fn clean_keeps_the_newline_when_a_finished_line_is_repeated() {
        let prefix = "def greet():\n    print(\"Welcome!\")";
        let raw = "    print(\"Welcome!\")\n    return \"Greeted\"";
        assert_eq!(clean(raw, prefix, "").as_deref(), Some("\n    return \"Greeted\""));
    }

    #[test]
    fn clean_drops_extra_indent_on_a_blank_indented_line() {
        assert_eq!(clean("    return 1", "def f():\n    ", "").as_deref(), Some("return 1"));
    }

    #[test]
    fn clean_drops_several_repeated_lines() {
        let prefix = "def add(a, b):\n    return a ";
        assert_eq!(clean("def add(a, b):\n    return a + b", prefix, "").as_deref(), Some("+ b"));
    }

    #[test]
    fn clean_drops_a_repeated_block_on_a_blank_indented_line() {
        let prefix = "def greet():\n    print(\"hi\")\n    ";
        let raw = "def greet():\n    print(\"hi\")\n    return \"greeted\"";
        assert_eq!(clean(raw, prefix, "").as_deref(), Some("return \"greeted\""));
    }

    #[test]
    fn cache_returns_values_and_evicts_the_oldest() {
        let mut cache = Cache::new(2);
        cache.set("a".into(), "1".into());
        cache.set("b".into(), "2".into());
        cache.set("c".into(), "3".into());
        assert_eq!(cache.get("a"), None);
        assert_eq!(cache.get("c").as_deref(), Some("3"));
    }

    #[test]
    fn sensitive_paths_are_flagged_and_normal_code_is_not() {
        let secret = [
            "/p/.env", "/p/.env.local", "/p/id_rsa", "/p/certs/server.pem", "/p/a.key", "/p/.npmrc",
            "/p/credentials.json", "C:\\p\\.env.production", "/p/secrets.yaml", "/p/ID_RSA",
        ];
        for path in secret {
            assert!(is_sensitive_path(path), "{path}");
        }
        for path in ["/p/src/env.ts", "/p/main.py", "/p/keyboard.js", "/p/README.md", "/p/secrets.rs"] {
            assert!(!is_sensitive_path(path), "{path}");
        }
    }
}
