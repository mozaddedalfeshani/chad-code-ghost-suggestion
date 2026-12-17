<p>
  <img src="./logo.png" width="72" height="72" alt="OpenRouter Ghost logo" />
</p>

# OpenRouter Ghost

Chad plugin: grey ghost-text code suggestions from any [OpenRouter](https://openrouter.ai) model. Tab accepts.

Needs Chad 0.8.69+. Nothing else: the program is a small native Go binary (macOS, Linux, Windows).

## Install

```sh
chad plugin install openrouter-ghost
```

Then type in any file: Chad asks once for your OpenRouter API key (get one at openrouter.ai/keys).
Or run **OpenRouter Ghost: Set API key** from the command palette. `OPENROUTER_API_KEY` in the environment works too.

The status bar shows the model in use (spinner while it thinks, a warning when the key is missing or a request fails). Click it for a menu: the recommended models (✓ on the one in use, one click switches), **All OpenRouter models…** (every model OpenRouter lists, searchable, loaded from its public model list, plus a custom id) and **Turn inline suggestions off / on**. The pick is remembered across projects and restarts; changing `model` in Settings later takes over again. (Chad's own ✦ item next to it only turns suggestions off / on: that's Chad's, a plugin can't change it.)

Keys: Tab accepts, ⌥\\ asks now, ⌥] / ⌥[ next / previous, Esc dismisses.

For development: clone, build (below), then `chad plugin install . --link` and `:PluginReload` after edits.

## Settings (`:Settings` → OpenRouter Ghost plugin)

| Key | Default | |
|---|---|---|
| `model` | `qwen/qwen3-coder-30b-a3b-instruct` | Pick from the list. Small, fast coder models feel best for ghost text. Only read from your own config. |
| `custom_model` | `""` | Any OpenRouter model id, used when `model` is **Custom**. |
| `automatic` | `true` | `false`: only when you press ⌥\\ (saves quota). |
| `prefetch` | `true` | While a suggestion shows, the next one (as if you pressed Tab) is asked for in the background, so it appears at once after Tab. Up to twice the requests; `false` saves quota. |
| `max_tokens` | `128` | |
| `lines_before` / `lines_after` | `80` / `30` | How much of the file is sent. |

Models in the list: Qwen3 Coder 30B A3B (default), Codestral, Qwen3 Coder Flash, DeepSeek V4.1 Flash,
Gemini 3.1 Flash Lite, GPT-4.1 nano, Claude Haiku 5.5, Qwen 2.5 Coder 32B (the 0.1 default).
Reasoning models work but are slow for ghost text.

## What leaves your machine

On each pause in typing, up to `lines_before + lines_after` lines around the cursor and the file name go to OpenRouter (and the model's provider).
Files like `.env*`, `*.pem`, `*.key`, `id_rsa`, `.npmrc`, `credentials.json` are never sent.
The key is kept in Chad's secret store, never in settings or logs.

## Build and test

Needs Go 1.24+. No dependencies outside the standard library.

```sh
cd process
go vet ./... && go test -race ./...                       # unit tests
go build -o ../bin/macos-aarch64/openrouter-ghost .       # your platform: bin/<os>-<arch>/
cd .. && chad plugin check . && chad plugin test .         # manifest check + program contract test
```

Releases cross-compile all five platforms in one GitHub Actions job (`.github/workflows/release.yml`).

## License

MIT
