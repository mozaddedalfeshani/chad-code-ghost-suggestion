<p>
  <img src="./logo.png" width="72" height="72" alt="OpenRouter Ghost logo" />
</p>

# OpenRouter Ghost

Chad plugin: grey ghost-text code suggestions from any [OpenRouter](https://openrouter.ai) model. Tab accepts.

Needs Chad 0.8.84+. Nothing else: the program is a small native Go binary (macOS, Linux, Windows).

## Install

```sh
chad plugin install openrouter-ghost
```

Then type in any file: Chad asks once for your OpenRouter API key (get one at openrouter.ai/keys).
Or run **OpenRouter Ghost: Set API key** from the command palette. `OPENROUTER_API_KEY` in the environment works too.

The status bar shows the model in use as plain text (spinner while it thinks, a warning when the key is missing or a request fails: click the warning to set the key). Click Chad's ✦ inline-suggestions button next to it for the model menu: the recommended models (✓ on the one in use, one click switches), **All OpenRouter models…** (every model OpenRouter lists, searchable, loaded from its public model list, plus a custom id) and the suggestions on / off toggle. The pick is remembered across projects and restarts; changing `model` in Settings later takes over again.

Suggestions run only in folders you trust: in a restricted folder the program doesn't start, so no code is sent (turn that on per plugin with the plugin page's **r** toggle).

Keys: Tab accepts, ⌥\\ asks now, ⌥] / ⌥[ next / previous, Esc dismisses.

## Next edit

Change something, and the plugin looks for other places in the file that must change with it: the uses of a name you renamed, calls whose arguments changed. Each shows as a diff in place, or as a hint at the end of your line (`↓ 40  Next edit  Tab`) when it's off screen. **Tab jumps there, Tab again accepts**, and the next Tab goes to the next one. Ghost text at the cursor takes Tab first.

Reject with `<leader>ax` (Neovim style) or ⌘⇧Y (Standard style); a rejected edit isn't proposed again until the plugin restarts. At most 5 at a time. It runs in the background, so ghost text never waits for it. Turn it off with `next_edit = false`.

For development: clone, build (below), then `chad plugin install . --link` and `:PluginReload` after edits.

## Speed

- **Streams and stops early**: the reply is read as it comes, and the request closes as soon as the code block is finished. Supported providers stop generating (and billing) right there.
- **Typing through**: type what the grey text says and the rest stays, with no new request. A request cancelled by your next key keeps going for 400 ms, so the request after that key gets its answer instead of starting over.
- **Warm connection**: one HTTP/2 connection to OpenRouter is opened at start and kept alive, so no TLS handshake before a suggestion.
- **Fastest endpoint**: requests ask OpenRouter for the model's highest-throughput provider (`provider.sort = "throughput"`), with minimal reasoning. Ghost text needs the whole reply, so generation speed matters more than the first token.
- **Preload**: the suggestion after the one shown is asked for in the background (`prefetch`).
- **Quiet status bar**: the spinner shows only when a suggestion takes longer than 300 ms.

For an even quicker feel, lower Chad's pause before asking: `[editor] inline_suggestions_delay_ms = 50` in `:Config` (default 100).

## Settings (`:Settings` → OpenRouter Ghost plugin)

| Key | Default | |
|---|---|---|
| `model` | `qwen/qwen3-coder-30b-a3b-instruct` | Pick from the list. Small, fast coder models feel best for ghost text. Only read from your own config. |
| `custom_model` | `""` | Any OpenRouter model id, used when `model` is **Custom**. |
| `automatic` | `true` | `false`: only when you press ⌥\\ (saves quota). |
| `prefetch` | `true` | While a suggestion shows, the next one (as if you pressed Tab) is asked for in the background, so it appears at once after Tab. Up to twice the requests; `false` saves quota. |
| `next_edit` | `true` | After an edit, propose the other changes it calls for ([Next edit](#next-edit)). One more request per edit; `false` saves quota. |
| `max_tokens` | `128` | |
| `lines_before` / `lines_after` | `80` / `30` | How much of the file is sent. |

Models in the list: Qwen3 Coder 30B A3B (default), Codestral, Qwen3 Coder Flash, DeepSeek V4.1 Flash,
Gemini 3.1 Flash Lite, GPT-4.1 nano, Claude Haiku 5.5, Qwen 2.5 Coder 32B (the 0.1 default).
Reasoning models work but are slow for ghost text.

## What leaves your machine

On each pause in typing, up to `lines_before + lines_after` lines around the cursor and the file name go to OpenRouter (and the model's provider).
Files like `.env*`, `*.pem`, `*.key`, `id_rsa`, `.npmrc`, `credentials.json` are never sent.
With `next_edit` on, a second request after an edit carries up to `lines_before` lines on each side of the cursor and your last 5 changes in that file (their old and new lines). To know what changed first, the plugin reads the saved file from disk.
The key is kept in Chad's secret store, never in settings or logs.

## Build and test

Needs Go 1.24+. No dependencies outside the standard library.

```sh
cd process
go vet ./... && go test -race ./...                       # unit tests
go build -o ../bin/macos-aarch64/openrouter-ghost .       # your platform: bin/<os>-<arch>/
cd .. && chad plugin check . && chad plugin test .         # manifest check + program contract test
# live speed check against OpenRouter (a few cents): old vs new request, typing through
(cd process && OPENROUTER_API_KEY=... go test -tags live -run TestLiveSpeed -v .)
(cd process && OPENROUTER_API_KEY=... go test -tags live -run TestLiveNextEdit -v .)   # are next edits right?
chad plugin test . --script tests/chad/model-menu.chad      # scripted session: model menus, picks, permissions
```

Releases cross-compile all five platforms in one GitHub Actions job (`.github/workflows/release.yml`).

## License

MIT
