"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const { makeProvider } = require("../src/provider");

const settings = { model: "m/1", max_tokens: 64, lines_before: 50, lines_after: 20, automatic: true };

function makeDeps(overrides = {}) {
  const calls = { complete: 0, missingKey: 0, badKey: 0 };
  const deps = {
    settings: () => settings,
    getKey: async () => "sk-test",
    complete: async () => {
      calls.complete += 1;
      return "b)";
    },
    onMissingKey: () => calls.missingKey++,
    onBadKey: () => calls.badKey++,
    ...overrides,
  };
  return { deps, calls };
}

const params = (extra = {}) => ({
  path: "/p/a.py",
  languageId: "python",
  version: 1,
  text: "print(a, )\n",
  position: { line: 0, col: 9 },
  context: { triggerKind: "automatic" },
  ...extra,
});

test("provide returns the cleaned suggestion as an item at the cursor", async () => {
  const { deps } = makeDeps();
  const result = await makeProvider(deps).provide(params());
  assert.deepEqual(result, { items: [{ insertText: "b" }] });
});

test("provide asks the model once for the same spot", async () => {
  const { deps, calls } = makeDeps();
  const provider = makeProvider(deps);
  await provider.provide(params());
  await provider.provide(params({ version: 2 }));
  assert.equal(calls.complete, 1);
});

test("provide returns null and reports a missing key", async () => {
  const { deps, calls } = makeDeps({ getKey: async () => null });
  assert.equal(await makeProvider(deps).provide(params()), null);
  assert.equal(calls.missingKey, 1);
  assert.equal(calls.complete, 0);
});

test("provide returns null without text (document not sent)", async () => {
  const { deps, calls } = makeDeps();
  assert.equal(await makeProvider(deps).provide(params({ text: undefined })), null);
  assert.equal(calls.complete, 0);
});

test("provide skips automatic requests when automatic is off", async () => {
  const { deps, calls } = makeDeps({ settings: () => ({ ...settings, automatic: false }) });
  const provider = makeProvider(deps);
  assert.equal(await provider.provide(params()), null);
  await provider.provide(params({ context: { triggerKind: "invoked" } }));
  assert.equal(calls.complete, 1);
});

test("provide reports a refused key and returns null", async () => {
  const { deps, calls } = makeDeps({
    complete: async () => {
      throw Object.assign(new Error("OpenRouter 401: bad"), { badKey: true });
    },
  });
  assert.equal(await makeProvider(deps).provide(params()), null);
  assert.equal(calls.badKey, 1);
});

test("provide rethrows other errors so they reach the log", async () => {
  const { deps } = makeDeps({
    complete: async () => {
      throw new Error("OpenRouter 429: slow down");
    },
  });
  await assert.rejects(makeProvider(deps).provide(params()), /429/);
});

test("provide does not cache an empty answer", async () => {
  const { deps, calls } = makeDeps({
    complete: async () => {
      calls.complete += 1;
      return "";
    },
  });
  const provider = makeProvider(deps);
  assert.equal(await provider.provide(params()), null);
  await provider.provide(params());
  assert.equal(calls.complete, 2);
});

test("provide never sends secret files to the model", async () => {
  const { deps, calls } = makeDeps();
  assert.equal(await makeProvider(deps).provide(params({ path: "/p/.env", text: "API_KEY=sk-live-" })), null);
  assert.equal(calls.complete, 0);
});
