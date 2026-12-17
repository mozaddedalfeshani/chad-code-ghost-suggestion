"use strict";

// One OpenRouter chat completion, with a deadline. `fetch` is passed in so tests need no network.

const ENDPOINT = "https://openrouter.ai/api/v1/chat/completions";

async function complete({ apiKey, model, messages, maxTokens = 128, timeoutMs = 4000, signal, fetch = globalThis.fetch }) {
  const signals = [AbortSignal.timeout(timeoutMs), signal].filter(Boolean);
  const response = await fetch(ENDPOINT, {
    method: "POST",
    signal: AbortSignal.any(signals),
    headers: {
      Authorization: `Bearer ${apiKey}`,
      "Content-Type": "application/json",
      "X-Title": "Chad OpenRouter Ghost",
    },
    body: JSON.stringify({ model, messages, max_tokens: maxTokens, temperature: 0.2, stream: false }),
  });

  const body = await response.json().catch(() => ({}));
  if (!response.ok) {
    const reason = body?.error?.message || "request failed";
    const error = new Error(`OpenRouter ${response.status}: ${reason}`);
    error.badKey = response.status === 401;
    throw error;
  }
  return body?.choices?.[0]?.message?.content ?? null;
}

module.exports = { complete };
