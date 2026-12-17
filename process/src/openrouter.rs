// One OpenRouter chat completion, with a deadline. Request building and reply parsing are pure, so tests need no network.

use std::time::Duration;

use serde_json::{json, Value};

pub const ENDPOINT: &str = "https://openrouter.ai/api/v1/chat/completions";
const TIMEOUT: Duration = Duration::from_secs(4);

#[derive(Debug)]
pub struct CompleteError {
    pub message: String,
    pub bad_key: bool,
}

pub fn request_body(model: &str, messages: &Value, max_tokens: u64) -> Value {
    json!({ "model": model, "messages": messages, "max_tokens": max_tokens, "temperature": 0.2, "stream": false })
}

/// Turn OpenRouter's answer into the suggestion text. Never puts the key in an error.
pub fn parse_reply(status: u16, body: &str) -> Result<Option<String>, CompleteError> {
    let body: Value = serde_json::from_str(body).unwrap_or(Value::Null);
    if !(200..300).contains(&status) {
        let reason = body["error"]["message"].as_str().unwrap_or("request failed");
        return Err(CompleteError { message: format!("OpenRouter {status}: {reason}"), bad_key: status == 401 });
    }
    Ok(body["choices"][0]["message"]["content"].as_str().map(str::to_string))
}

pub fn complete(api_key: &str, model: &str, messages: &Value, max_tokens: u64) -> Result<Option<String>, CompleteError> {
    let agent: ureq::Agent = ureq::Agent::config_builder()
        .timeout_global(Some(TIMEOUT))
        .http_status_as_error(false)
        .build()
        .into();
    let network_error = |error: ureq::Error| CompleteError { message: format!("OpenRouter request failed: {error}"), bad_key: false };

    let mut response = agent
        .post(ENDPOINT)
        .header("Authorization", &format!("Bearer {api_key}"))
        .header("Content-Type", "application/json")
        .header("X-Title", "Chad OpenRouter Ghost")
        .send(request_body(model, messages, max_tokens).to_string())
        .map_err(network_error)?;
    let status = response.status().as_u16();
    let body = response.body_mut().read_to_string().unwrap_or_default();
    parse_reply(status, &body)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn body_has_model_messages_and_limits() {
        let messages = json!([{ "role": "user", "content": "hi" }]);
        let body = request_body("m/1", &messages, 64);
        assert_eq!(body["model"], "m/1");
        assert_eq!(body["max_tokens"], 64);
        assert_eq!(body["stream"], false);
        assert_eq!(body["messages"], messages);
    }

    #[test]
    fn reply_text_is_the_first_choice() {
        let reply = parse_reply(200, r#"{"choices":[{"message":{"content":"x + 1"}}]}"#).unwrap();
        assert_eq!(reply.as_deref(), Some("x + 1"));
    }

    #[test]
    fn reply_is_none_without_a_choice() {
        assert_eq!(parse_reply(200, r#"{"choices":[]}"#).unwrap(), None);
        assert_eq!(parse_reply(200, "not json").unwrap(), None);
    }

    #[test]
    fn status_401_is_a_bad_key() {
        let error = parse_reply(401, r#"{"error":{"message":"No auth credentials found"}}"#).unwrap_err();
        assert!(error.bad_key);
        assert_eq!(error.message, "OpenRouter 401: No auth credentials found");
    }

    #[test]
    fn other_errors_keep_the_status() {
        let error = parse_reply(429, r#"{"error":{"message":"Rate limited"}}"#).unwrap_err();
        assert!(!error.bad_key);
        assert_eq!(error.message, "OpenRouter 429: Rate limited");
        assert_eq!(parse_reply(500, "").unwrap_err().message, "OpenRouter 500: request failed");
    }
}
