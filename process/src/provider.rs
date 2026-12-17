// Answers one `provide/inlineCompletion`: cut the text, ask the model (or the cache), clean the reply.

use std::sync::Mutex;

use serde_json::{json, Value};

use crate::ghost::{build_messages, clean_suggestion, is_sensitive_path, split_at_cursor, Cache};
use crate::openrouter::CompleteError;

pub const DEFAULT_MODEL: &str = "qwen/qwen3-coder-30b-a3b-instruct";

/// What the provider needs from the outside world; tests pass fakes.
pub trait Deps {
    fn api_key(&self) -> Option<String>;
    fn complete(&self, api_key: &str, model: &str, messages: &Value, max_tokens: u64) -> Result<Option<String>, CompleteError>;
    fn on_missing_key(&self);
    fn on_bad_key(&self);
}

pub struct Provider {
    cache: Mutex<Cache>,
}

/// The dropdown's model, or the typed id when "Custom" is picked.
pub fn model_from(settings: &Value) -> String {
    let picked = settings["model"].as_str().unwrap_or("");
    let model = if picked == "custom" { settings["custom_model"].as_str().unwrap_or("") } else { picked };
    let model = model.trim();
    if model.is_empty() { DEFAULT_MODEL.to_string() } else { model.to_string() }
}

fn setting_u64(settings: &Value, key: &str, default: u64) -> u64 {
    settings[key].as_u64().unwrap_or(default)
}

impl Provider {
    pub fn new() -> Self {
        Provider { cache: Mutex::new(Cache::new(100)) }
    }

    pub fn provide(&self, params: &Value, settings: &Value, deps: &dyn Deps) -> Result<Option<Value>, String> {
        let invoked = params["context"]["triggerKind"] == "invoked";
        if !invoked && settings["automatic"] == false {
            return Ok(None);
        }
        let path = params["path"].as_str().unwrap_or("");
        let Some(text) = params["text"].as_str() else { return Ok(None) };
        if is_sensitive_path(path) {
            return Ok(None);
        }

        let model = &model_from(settings);
        let language_id = params["languageId"].as_str().unwrap_or("");
        let line = params["position"]["line"].as_i64().unwrap_or(0);
        let col = params["position"]["col"].as_i64().unwrap_or(0);
        let lines_before = setting_u64(settings, "lines_before", 80) as usize;
        let lines_after = setting_u64(settings, "lines_after", 30) as usize;
        let (prefix, suffix) = split_at_cursor(text, line, col, lines_before, lines_after);

        let cache_key = json!([model, language_id, prefix, suffix]).to_string();
        let cached = self.cache.lock().unwrap().get(&cache_key);
        let suggestion = match cached {
            Some(suggestion) => Some(suggestion),
            None => {
                let Some(api_key) = deps.api_key() else {
                    deps.on_missing_key();
                    return Ok(None);
                };
                let messages = build_messages(&prefix, &suffix, language_id, path);
                let max_tokens = setting_u64(settings, "max_tokens", 128);
                let raw = match deps.complete(&api_key, model, &messages, max_tokens) {
                    Ok(raw) => raw,
                    Err(error) if error.bad_key => {
                        deps.on_bad_key();
                        return Ok(None);
                    }
                    Err(error) => return Err(error.message),
                };
                let suggestion = clean_suggestion(raw.as_deref(), &prefix, &suffix);
                if let Some(suggestion) = &suggestion {
                    self.cache.lock().unwrap().set(cache_key, suggestion.clone());
                }
                suggestion
            }
        };

        Ok(suggestion.map(|insert_text| json!({ "items": [{ "insertText": insert_text }] })))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::{Cell, RefCell};

    struct FakeDeps {
        key: Option<String>,
        reply: RefCell<Result<Option<String>, CompleteError>>,
        completes: Cell<u32>,
        missing_key: Cell<u32>,
        bad_key: Cell<u32>,
    }

    fn fake(reply: Result<Option<String>, CompleteError>) -> FakeDeps {
        FakeDeps {
            key: Some("sk-test".into()),
            reply: RefCell::new(reply),
            completes: Cell::new(0),
            missing_key: Cell::new(0),
            bad_key: Cell::new(0),
        }
    }

    impl Deps for FakeDeps {
        fn api_key(&self) -> Option<String> {
            self.key.clone()
        }
        fn complete(&self, _: &str, _: &str, _: &Value, _: u64) -> Result<Option<String>, CompleteError> {
            self.completes.set(self.completes.get() + 1);
            match &*self.reply.borrow() {
                Ok(text) => Ok(text.clone()),
                Err(error) => Err(CompleteError { message: error.message.clone(), bad_key: error.bad_key }),
            }
        }
        fn on_missing_key(&self) {
            self.missing_key.set(self.missing_key.get() + 1);
        }
        fn on_bad_key(&self) {
            self.bad_key.set(self.bad_key.get() + 1);
        }
    }

    fn settings() -> Value {
        json!({ "model": "m/1", "max_tokens": 64, "lines_before": 50, "lines_after": 20, "automatic": true })
    }

    fn params() -> Value {
        json!({
            "path": "/p/a.py", "languageId": "python", "version": 1, "text": "print(a, )\n",
            "position": { "line": 0, "col": 9 }, "context": { "triggerKind": "automatic" },
        })
    }

    #[test]
    fn returns_the_cleaned_suggestion_as_an_item() {
        let deps = fake(Ok(Some("b)".into())));
        let result = Provider::new().provide(&params(), &settings(), &deps).unwrap();
        assert_eq!(result, Some(json!({ "items": [{ "insertText": "b" }] })));
    }

    #[test]
    fn asks_the_model_once_for_the_same_spot() {
        let deps = fake(Ok(Some("b)".into())));
        let provider = Provider::new();
        provider.provide(&params(), &settings(), &deps).unwrap();
        let mut newer = params();
        newer["version"] = json!(2);
        provider.provide(&newer, &settings(), &deps).unwrap();
        assert_eq!(deps.completes.get(), 1);
    }

    #[test]
    fn reports_a_missing_key() {
        let mut deps = fake(Ok(Some("b)".into())));
        deps.key = None;
        assert_eq!(Provider::new().provide(&params(), &settings(), &deps).unwrap(), None);
        assert_eq!(deps.missing_key.get(), 1);
        assert_eq!(deps.completes.get(), 0);
    }

    #[test]
    fn returns_none_without_text() {
        let deps = fake(Ok(Some("b)".into())));
        let mut no_text = params();
        no_text.as_object_mut().unwrap().remove("text");
        assert_eq!(Provider::new().provide(&no_text, &settings(), &deps).unwrap(), None);
        assert_eq!(deps.completes.get(), 0);
    }

    #[test]
    fn skips_automatic_requests_when_automatic_is_off() {
        let deps = fake(Ok(Some("b)".into())));
        let mut manual = settings();
        manual["automatic"] = json!(false);
        let provider = Provider::new();
        assert_eq!(provider.provide(&params(), &manual, &deps).unwrap(), None);
        let mut invoked = params();
        invoked["context"]["triggerKind"] = json!("invoked");
        provider.provide(&invoked, &manual, &deps).unwrap();
        assert_eq!(deps.completes.get(), 1);
    }

    #[test]
    fn reports_a_refused_key() {
        let deps = fake(Err(CompleteError { message: "OpenRouter 401: bad".into(), bad_key: true }));
        assert_eq!(Provider::new().provide(&params(), &settings(), &deps).unwrap(), None);
        assert_eq!(deps.bad_key.get(), 1);
    }

    #[test]
    fn passes_other_errors_on_for_the_log() {
        let deps = fake(Err(CompleteError { message: "OpenRouter 429: slow down".into(), bad_key: false }));
        let error = Provider::new().provide(&params(), &settings(), &deps).unwrap_err();
        assert!(error.contains("429"));
    }

    #[test]
    fn does_not_cache_an_empty_answer() {
        let deps = fake(Ok(Some(String::new())));
        let provider = Provider::new();
        assert_eq!(provider.provide(&params(), &settings(), &deps).unwrap(), None);
        provider.provide(&params(), &settings(), &deps).unwrap();
        assert_eq!(deps.completes.get(), 2);
    }

    #[test]
    fn model_comes_from_the_dropdown() {
        assert_eq!(model_from(&json!({ "model": "mistralai/codestral-2508" })), "mistralai/codestral-2508");
    }

    #[test]
    fn custom_model_uses_the_typed_id() {
        let settings = json!({ "model": "custom", "custom_model": "  anthropic/claude-haiku-5.5 " });
        assert_eq!(model_from(&settings), "anthropic/claude-haiku-5.5");
    }

    #[test]
    fn missing_or_blank_model_falls_back_to_the_default() {
        assert_eq!(model_from(&json!({})), DEFAULT_MODEL);
        assert_eq!(model_from(&json!({ "model": "custom", "custom_model": "  " })), DEFAULT_MODEL);
    }

    #[test]
    fn never_sends_secret_files() {
        let deps = fake(Ok(Some("b)".into())));
        let mut secret = params();
        secret["path"] = json!("/p/.env");
        secret["text"] = json!("API_KEY=sk-live-");
        assert_eq!(Provider::new().provide(&secret, &settings(), &deps).unwrap(), None);
        assert_eq!(deps.completes.get(), 0);
    }
}
