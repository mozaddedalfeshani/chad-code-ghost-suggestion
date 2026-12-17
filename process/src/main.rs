// OpenRouter Ghost: Chad plugin program. JSON-RPC over stdin/stdout, LSP framing.
// Never print to stdout except through `send`; stderr goes to the plugin's Output channel.

mod ghost;
mod openrouter;
mod provider;
mod rpc;

use std::collections::HashMap;
use std::io::{self, BufReader};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{mpsc, Arc, Mutex};
use std::thread;

use serde_json::{json, Value};

use openrouter::CompleteError;
use provider::{Deps, Provider};

const SECRET_NAME: &str = "openrouter_api_key";

fn log(text: &str) {
    eprintln!("openrouter-ghost: {text}");
}

struct App {
    stdout: Mutex<io::Stdout>,
    pending: Mutex<HashMap<u64, mpsc::Sender<Result<Value, String>>>>,
    next_id: AtomicU64,
    settings: Mutex<Value>,
    // Outer None: not looked up yet. Inner None: no key.
    api_key: Mutex<Option<Option<String>>>,
    warned_missing_key: AtomicBool,
    running: Mutex<HashMap<String, Arc<AtomicBool>>>,
    provider: Provider,
}

impl App {
    fn send(&self, mut message: Value) {
        message["jsonrpc"] = json!("2.0");
        let mut stdout = self.stdout.lock().unwrap();
        if let Err(error) = rpc::write_message(&mut *stdout, &message) {
            log(&format!("write failed: {error}"));
        }
    }

    fn respond(&self, id: &Value, result: Value) {
        self.send(json!({ "id": id, "result": result }));
    }

    fn respond_error(&self, id: &Value, code: i64, message: &str) {
        self.send(json!({ "id": id, "error": { "code": code, "message": message } }));
    }

    fn toast(&self, level: &str, text: &str) {
        self.send(json!({ "method": "ui/notify", "params": { "level": level, "text": text, "transient": true } }));
    }

    /// Ask Chad something and wait for its answer (call from a worker thread, never the reader).
    fn request(&self, method: &str, params: Value) -> Result<Value, String> {
        let id = self.next_id.fetch_add(1, Ordering::SeqCst) + 1;
        let (sender, receiver) = mpsc::channel();
        self.pending.lock().unwrap().insert(id, sender);
        self.send(json!({ "id": id, "method": method, "params": params }));
        receiver.recv().unwrap_or_else(|_| Err("no answer".into()))
    }

    fn on_response(&self, message: &Value) {
        let Some(id) = message["id"].as_u64() else { return };
        let Some(waiter) = self.pending.lock().unwrap().remove(&id) else { return };
        let answer = match message["error"]["message"].as_str() {
            Some(error) => Err(error.to_string()),
            None => Ok(message["result"].clone()),
        };
        let _ = waiter.send(answer);
    }

    fn get_key(&self) -> Option<String> {
        if let Some(key) = self.api_key.lock().unwrap().clone() {
            return key;
        }
        let saved = self.request("secrets/get", json!({ "name": SECRET_NAME })).unwrap_or(Value::Null);
        let key = saved["value"]
            .as_str()
            .map(str::to_string)
            .or_else(|| std::env::var("OPENROUTER_API_KEY").ok())
            .filter(|key| !key.is_empty());
        *self.api_key.lock().unwrap() = Some(key.clone());
        key
    }

    fn ask_for_key(&self) -> Result<Value, String> {
        let answer = self.request(
            "secrets/prompt",
            json!({ "name": SECRET_NAME, "title": "OpenRouter API key", "purpose": "ghost-text code suggestions (openrouter.ai/keys)" }),
        )?;
        let Some(key) = answer["value"].as_str().filter(|key| !key.is_empty()) else { return Ok(Value::Null) };
        *self.api_key.lock().unwrap() = Some(Some(key.to_string()));
        self.warned_missing_key.store(false, Ordering::SeqCst);
        self.toast("info", "OpenRouter key saved");
        Ok(Value::Null)
    }

    fn forget_key(&self) -> Result<Value, String> {
        self.request("secrets/delete", json!({ "name": SECRET_NAME }))?;
        *self.api_key.lock().unwrap() = Some(None);
        self.toast("info", "OpenRouter key removed");
        Ok(Value::Null)
    }
}

/// The provider's view of the world for one request.
struct RequestDeps {
    app: Arc<App>,
    cancelled: Arc<AtomicBool>,
}

impl Deps for RequestDeps {
    fn api_key(&self) -> Option<String> {
        self.app.get_key()
    }

    fn complete(&self, api_key: &str, model: &str, messages: &Value, max_tokens: u64) -> Result<Option<String>, CompleteError> {
        // Typing on cancels the old request: don't spend quota on it.
        if self.cancelled.load(Ordering::SeqCst) {
            return Err(CompleteError { message: "cancelled".into(), bad_key: false });
        }
        openrouter::complete(api_key, model, messages, max_tokens)
    }

    fn on_missing_key(&self) {
        log("no API key: run \"OpenRouter Ghost: Set API key\"");
        if self.app.warned_missing_key.swap(true, Ordering::SeqCst) {
            return;
        }
        // Ask once per session; Esc keeps it quiet until "Set API key" is run.
        let app = self.app.clone();
        thread::spawn(move || {
            if let Err(error) = app.ask_for_key() {
                log(&format!("key prompt failed: {error}"));
            }
        });
    }

    fn on_bad_key(&self) {
        *self.app.api_key.lock().unwrap() = Some(None);
        self.app.warned_missing_key.store(true, Ordering::SeqCst);
        self.app.toast("error", "OpenRouter refused the API key. Run \"OpenRouter Ghost: Set API key\" again.");
    }
}

fn inline_completion(app: Arc<App>, id: Value, params: Value) {
    let cancelled = Arc::new(AtomicBool::new(false));
    app.running.lock().unwrap().insert(id.to_string(), cancelled.clone());
    thread::spawn(move || {
        let settings = app.settings.lock().unwrap().clone();
        let deps = RequestDeps { app: app.clone(), cancelled: cancelled.clone() };
        let where_ = format!(
            "{} {}:{} ({})",
            params["languageId"].as_str().unwrap_or(""),
            params["position"]["line"],
            params["position"]["col"],
            params["context"]["triggerKind"].as_str().unwrap_or("")
        );
        let result = match app.provider.provide(&params, &settings, &deps) {
            Ok(Some(result)) => {
                let length = result["items"][0]["insertText"].as_str().map_or(0, |text| text.chars().count());
                log(&format!("{where_}: suggested {length} chars"));
                result
            }
            Ok(None) => {
                log(&format!("{where_}: no suggestion"));
                Value::Null
            }
            Err(error) => {
                if !cancelled.load(Ordering::SeqCst) {
                    log(&error);
                }
                Value::Null
            }
        };
        app.respond(&id, result);
        app.running.lock().unwrap().remove(&id.to_string());
    });
}

fn execute_command(app: Arc<App>, id: Value, command: String) {
    thread::spawn(move || {
        let outcome = match command.as_str() {
            "openrouter-ghost.set_key" => app.ask_for_key(),
            "openrouter-ghost.forget_key" => app.forget_key(),
            _ => return app.respond_error(&id, -32601, &format!("Unknown command {command}")),
        };
        match outcome {
            Ok(result) => app.respond(&id, result),
            Err(error) => app.respond_error(&id, -32000, &error),
        }
    });
}

fn handle(app: &Arc<App>, message: Value) {
    let Some(method) = message["method"].as_str() else { return app.on_response(&message) };
    let id = message["id"].clone();
    let params = message.get("params").cloned().unwrap_or_else(|| json!({}));
    match method {
        "initialize" => {
            *app.settings.lock().unwrap() = params["settings"].clone();
            log(&format!("started, model {}", provider::model_from(&params["settings"])));
            let info = json!({ "name": "openrouter-ghost", "version": env!("CARGO_PKG_VERSION"), "api": "1.0", "handles": { "cancelRequest": true } });
            app.respond(&id, info);
        }
        "provide/inlineCompletion" => inline_completion(app.clone(), id, params),
        "$/cancelRequest" => {
            if let Some(flag) = app.running.lock().unwrap().get(&params["id"].to_string()) {
                flag.store(true, Ordering::SeqCst);
            }
        }
        "commands/execute" => execute_command(app.clone(), id, params["command"].as_str().unwrap_or("").to_string()),
        "settings/didChange" => *app.settings.lock().unwrap() = params["settings"].clone(),
        "shutdown" => app.respond(&id, Value::Null),
        "exit" => std::process::exit(0),
        _ if !id.is_null() => app.respond_error(&id, -32601, &format!("Unknown method {method}")),
        _ => {}
    }
}

fn main() {
    let app = Arc::new(App {
        stdout: Mutex::new(io::stdout()),
        pending: Mutex::new(HashMap::new()),
        next_id: AtomicU64::new(0),
        settings: Mutex::new(json!({})),
        api_key: Mutex::new(None),
        warned_missing_key: AtomicBool::new(false),
        running: Mutex::new(HashMap::new()),
        provider: Provider::new(),
    });
    let mut stdin = BufReader::new(io::stdin());
    loop {
        match rpc::read_message(&mut stdin) {
            Ok(Some(body)) => match serde_json::from_str(&body) {
                Ok(message) => handle(&app, message),
                Err(error) => log(&format!("bad message: {error}")),
            },
            Ok(None) => std::process::exit(0),
            Err(error) => {
                log(&format!("read failed: {error}"));
                std::process::exit(1);
            }
        }
    }
}
