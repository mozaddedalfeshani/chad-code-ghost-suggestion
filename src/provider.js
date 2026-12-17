"use strict";

// Answers one `provide/inlineCompletion`: cut the text, ask the model (or the cache), clean the reply.

const { splitAtCursor, isSensitivePath, buildMessages, cleanSuggestion, makeCache } = require("./ghost");

function makeProvider({ settings, getKey, complete, onMissingKey, onBadKey }) {
  const cache = makeCache(100);

  async function provide(params, signal) {
    const options = settings();
    const invoked = params.context?.triggerKind === "invoked";
    if (!invoked && options.automatic === false) return null;
    if (typeof params.text !== "string" || isSensitivePath(params.path)) return null;

    const { prefix, suffix } = splitAtCursor(params.text, params.position, options.lines_before, options.lines_after);
    const cacheKey = JSON.stringify([options.model, params.languageId, prefix, suffix]);
    let suggestion = cache.get(cacheKey);

    if (suggestion === undefined) {
      const apiKey = await getKey();
      if (!apiKey) {
        onMissingKey();
        return null;
      }
      const messages = buildMessages({ prefix, suffix, languageId: params.languageId, path: params.path });
      try {
        const raw = await complete({ apiKey, model: options.model, messages, maxTokens: options.max_tokens, signal });
        suggestion = cleanSuggestion(raw, prefix, suffix);
      } catch (error) {
        if (!error.badKey) throw error;
        onBadKey();
        return null;
      }
      if (suggestion) cache.set(cacheKey, suggestion);
    }

    return suggestion ? { items: [{ insertText: suggestion }] } : null;
  }

  return { provide };
}

module.exports = { makeProvider };
