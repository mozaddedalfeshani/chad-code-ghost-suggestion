<p>
  <img src="./logo.png" width="72" height="72" alt="OpenRouter Ghost logo" />
</p>

# OpenRouter Ghost

Chad plugin: grey ghost-text code suggestions from any [OpenRouter](https://openrouter.ai) model. Tab accepts.

Needs Chad 0.8.69+ and Node.js on your `PATH`.

## Install

```sh
chad plugin install openrouter-ghost
```

Then type in any file: Chad asks once for your OpenRouter API key (get one at openrouter.ai/keys).
Or run **OpenRouter Ghost: Set API key** from the command palette. `OPENROUTER_API_KEY` in the environment works too.

Keys: Tab accepts, ⌥\\ asks now, ⌥] / ⌥[ next / previous, Esc dismisses.

For development: clone, then `chad plugin install . --link` and `:PluginReload` after edits.

## Settings (`:Settings` → OpenRouter Ghost plugin)

| Key | Default | |
|---|---|---|
| `model` | `qwen/qwen-2.5-coder-32b-instruct` | Any OpenRouter model id. Only read from your own config. |
| `automatic` | `true` | `false`: only when you press ⌥\\ (saves quota). |
| `max_tokens` | `128` | |
| `lines_before` / `lines_after` | `80` / `30` | How much of the file is sent. |

## What leaves your machine

On each pause in typing, up to `lines_before + lines_after` lines around the cursor and the file name go to OpenRouter (and the model's provider).
Files like `.env*`, `*.pem`, `*.key`, `id_rsa`, `.npmrc`, `credentials.json` are never sent.
The key is kept in Chad's secret store, never in settings or logs.

## Tests

```sh
npm test            # unit tests (node:test, no dependencies)
npm run test:chad   # Chad's manifest check + program contract test
```

## License

MIT
