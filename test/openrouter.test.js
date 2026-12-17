"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const { complete } = require("../src/openrouter");

const messages = [{ role: "user", content: "hi" }];

function fakeFetch(status, body, seen = {}) {
  return async (url, init) => {
    seen.url = url;
    seen.init = init;
    return { ok: status === 200, status, json: async () => body };
  };
}

test("complete posts model, messages and the bearer key", async () => {
  const seen = {};
  const fetch = fakeFetch(200, { choices: [{ message: { content: "x + 1" } }] }, seen);
  const text = await complete({ apiKey: "sk-test", model: "m/1", messages, maxTokens: 64, fetch });
  assert.equal(text, "x + 1");
  assert.equal(seen.url, "https://openrouter.ai/api/v1/chat/completions");
  assert.equal(seen.init.headers.Authorization, "Bearer sk-test");
  const body = JSON.parse(seen.init.body);
  assert.equal(body.model, "m/1");
  assert.equal(body.max_tokens, 64);
  assert.equal(body.stream, false);
});

test("complete returns null when the model sends no choice", async () => {
  const text = await complete({ apiKey: "k", model: "m", messages, fetch: fakeFetch(200, { choices: [] }) });
  assert.equal(text, null);
});

test("complete marks a 401 as a bad key and never puts the key in the message", async () => {
  const fetch = fakeFetch(401, { error: { message: "No auth credentials found" } });
  await assert.rejects(complete({ apiKey: "sk-secret", model: "m", messages, fetch }), (error) => {
    assert.equal(error.badKey, true);
    assert.doesNotMatch(error.message, /sk-secret/);
    return true;
  });
});

test("complete reports other HTTP errors with the status", async () => {
  const fetch = fakeFetch(429, { error: { message: "Rate limited" } });
  await assert.rejects(complete({ apiKey: "k", model: "m", messages, fetch }), /429.*Rate limited/);
});

test("complete gives up after the timeout", async () => {
  const fetch = (url, init) =>
    new Promise((resolve, reject) => init.signal.addEventListener("abort", () => reject(init.signal.reason)));
  await assert.rejects(complete({ apiKey: "k", model: "m", messages, fetch, timeoutMs: 20 }));
});

test("complete stops when the caller aborts", async () => {
  const controller = new AbortController();
  const fetch = (url, init) =>
    new Promise((resolve, reject) => init.signal.addEventListener("abort", () => reject(init.signal.reason)));
  const pending = complete({ apiKey: "k", model: "m", messages, fetch, signal: controller.signal });
  controller.abort();
  await assert.rejects(pending);
});
