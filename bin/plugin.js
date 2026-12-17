#!/usr/bin/env node
// OpenRouter Ghost: Chad plugin program. JSON-RPC over stdin/stdout, LSP framing.
// Never write to stdout except through send(); stderr goes to the plugin's Output channel.
"use strict";

const { makeProvider } = require("../src/provider");
const { complete } = require("../src/openrouter");

const SECRET_NAME = "openrouter_api_key";
const state = { settings: {}, apiKey: undefined, warnedMissingKey: false };
const running = new Map(); // Chad's request id -> AbortController

// ---------------------------------------------------------------- framing

function send(message) {
  const body = Buffer.from(JSON.stringify({ jsonrpc: "2.0", ...message }), "utf8");
  process.stdout.write(`Content-Length: ${body.length}\r\n\r\n`);
  process.stdout.write(body);
}

let input = Buffer.alloc(0);
process.stdin.on("data", (chunk) => {
  input = Buffer.concat([input, chunk]);
  for (;;) {
    const end = input.indexOf("\r\n\r\n");
    if (end < 0) return;
    const match = /content-length:\s*(\d+)/i.exec(input.subarray(0, end).toString("ascii"));
    const length = match ? Number(match[1]) : 0;
    if (input.length < end + 4 + length) return;
    const body = input.subarray(end + 4, end + 4 + length).toString("utf8");
    input = input.subarray(end + 4 + length);
    if (!match) continue;
    try {
      handle(JSON.parse(body));
    } catch (error) {
      log(`bad message: ${error.message}`);
    }
  }
});
process.stdin.on("end", () => process.exit(0));

const log = (text) => console.error(`openrouter-ghost: ${text}`);
const notify = (method, params) => send({ method, params });
const respond = (id, result) => send({ id, result });
const respondError = (id, code, message) => send({ id, error: { code, message } });
const toast = (level, text) => notify("ui/notify", { level, text, transient: true });

// ------------------------------------------------------ requests to Chad

const pending = new Map();
let nextId = 0;

function request(method, params) {
  const id = ++nextId;
  send({ id, method, params });
  return new Promise((resolve, reject) => pending.set(id, { resolve, reject }));
}

function onResponse(message) {
  const waiter = pending.get(message.id);
  if (!waiter) return;
  pending.delete(message.id);
  if (message.error) waiter.reject(new Error(message.error.message));
  else waiter.resolve(message.result ?? null);
}

// ------------------------------------------------------------- the API key

async function getKey() {
  if (state.apiKey === undefined) {
    const saved = await request("secrets/get", { name: SECRET_NAME }).catch(() => null);
    state.apiKey = saved?.value || process.env.OPENROUTER_API_KEY || null;
  }
  return state.apiKey;
}

async function askForKey() {
  const answer = await request("secrets/prompt", {
    name: SECRET_NAME,
    title: "OpenRouter API key",
    purpose: "ghost-text code suggestions (openrouter.ai/keys)",
  });
  if (!answer?.value) return null;
  state.apiKey = answer.value;
  state.warnedMissingKey = false;
  toast("info", "OpenRouter key saved");
  return null;
}

async function forgetKey() {
  await request("secrets/delete", { name: SECRET_NAME });
  state.apiKey = null;
  toast("info", "OpenRouter key removed");
  return null;
}

function onMissingKey() {
  log("no API key: run \"OpenRouter Ghost: Set API key\"");
  if (state.warnedMissingKey) return;
  state.warnedMissingKey = true;
  // Ask once per session; Esc keeps it quiet until "Set API key" is run.
  askForKey().catch((error) => log(`key prompt failed: ${error.message}`));
}

function onBadKey() {
  state.apiKey = null;
  state.warnedMissingKey = true;
  toast("error", "OpenRouter refused the API key. Run \"OpenRouter Ghost: Set API key\" again.");
}

const provider = makeProvider({ settings: () => state.settings, getKey, complete, onMissingKey, onBadKey });

// ------------------------------------------------------------- dispatcher

function inlineCompletion(id, params) {
  const controller = new AbortController();
  running.set(id, controller);
  const where = `${params.languageId} ${params.position?.line}:${params.position?.col} (${params.context?.triggerKind})`;
  provider
    .provide(params, controller.signal)
    .then(
      (result) => {
        log(`${where}: ${result ? `suggested ${result.items[0].insertText.length} chars` : "no suggestion"}`);
        respond(id, result);
      },
      (error) => {
        if (!controller.signal.aborted) log(error.message);
        respond(id, null);
      },
    )
    .finally(() => running.delete(id));
}

const COMMANDS = {
  "openrouter-ghost.set_key": askForKey,
  "openrouter-ghost.forget_key": forgetKey,
};

function handle(message) {
  const { method, id } = message;
  const params = message.params || {};
  if (method === undefined) return onResponse(message);
  switch (method) {
    case "initialize":
      state.settings = params.settings || {};
      log(`started, model ${state.settings.model}`);
      return respond(id, { name: "openrouter-ghost", version: "0.1.0", api: "1.0", handles: { cancelRequest: true } });
    case "provide/inlineCompletion":
      return inlineCompletion(id, params);
    case "$/cancelRequest":
      running.get(params.id)?.abort();
      return;
    case "commands/execute": {
      const run = COMMANDS[params.command];
      if (!run) return respondError(id, -32601, `Unknown command ${params.command}`);
      run().then((result) => respond(id, result), (error) => respondError(id, -32000, error.message));
      return;
    }
    case "settings/didChange":
      state.settings = params.settings || {};
      return;
    case "shutdown":
      return respond(id, null);
    case "exit":
      return process.exit(0);
    default:
      if (id !== undefined && id !== null) respondError(id, -32601, `Unknown method ${method}`);
  }
}
