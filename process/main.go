// OpenRouter Ghost: Chad plugin program. JSON-RPC over stdin/stdout, LSP framing.
// Never print to stdout except through send; stderr goes to the plugin's Output channel.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
)

const (
	version    = "0.3.1"
	secretName = "openrouter_api_key"
)

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "openrouter-ghost: "+format+"\n", args...)
}

type incoming struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type answer struct {
	result json.RawMessage
	err    error
}

type app struct {
	outMu    sync.Mutex
	nextID   atomic.Int64
	pending  sync.Map // our request id -> chan answer
	running  sync.Map // Chad's request id -> context.CancelFunc
	provider *provider

	mu               sync.Mutex
	settings         settings
	keyLoaded        bool
	apiKeyValue      string
	warnedMissingKey bool
	inFlight         int
	problem          string
	problemDetail    string
}

// showStatus sends the status bar item for the current state.
func (a *app) showStatus() {
	a.mu.Lock()
	state := statusState{model: a.settings.model(), busy: a.inFlight > 0, problem: a.problem, detail: a.problemDetail}
	a.mu.Unlock()
	a.send(map[string]any{"method": "ui/status", "params": statusItem(state)})
}

func (a *app) setProblem(problem, detail string) {
	a.mu.Lock()
	a.problem, a.problemDetail = problem, detail
	a.mu.Unlock()
	a.showStatus()
}

func (a *app) changeInFlight(delta int) {
	a.mu.Lock()
	a.inFlight += delta
	a.mu.Unlock()
	a.showStatus()
}

func (a *app) send(message map[string]any) {
	message["jsonrpc"] = "2.0"
	a.outMu.Lock()
	defer a.outMu.Unlock()
	if err := writeMessage(os.Stdout, message); err != nil {
		logf("write failed: %v", err)
	}
}

func (a *app) respond(id json.RawMessage, result any) {
	a.send(map[string]any{"id": id, "result": result})
}

func (a *app) respondError(id json.RawMessage, code int, text string) {
	a.send(map[string]any{"id": id, "error": map[string]any{"code": code, "message": text}})
}

func (a *app) toast(level, text string) {
	a.send(map[string]any{"method": "ui/notify", "params": map[string]any{"level": level, "text": text, "transient": true}})
}

// request asks Chad something and waits for its answer (call from a goroutine, never the reader).
func (a *app) request(method string, params any) (json.RawMessage, error) {
	id := a.nextID.Add(1)
	reply := make(chan answer, 1)
	a.pending.Store(id, reply)
	a.send(map[string]any{"id": id, "method": method, "params": params})
	got := <-reply
	return got.result, got.err
}

func (a *app) onResponse(message incoming) {
	var id int64
	if json.Unmarshal(message.ID, &id) != nil {
		return
	}
	waiter, found := a.pending.LoadAndDelete(id)
	if !found {
		return
	}
	if message.Error != nil {
		waiter.(chan answer) <- answer{err: errors.New(message.Error.Message)}
		return
	}
	waiter.(chan answer) <- answer{result: message.Result}
}

func secretValue(raw json.RawMessage) string {
	var secret struct {
		Value string `json:"value"`
	}
	json.Unmarshal(raw, &secret)
	return secret.Value
}

func (a *app) setKey(key string) {
	a.mu.Lock()
	a.keyLoaded, a.apiKeyValue = true, key
	a.mu.Unlock()
}

func (a *app) askForKey() error {
	reply, err := a.request("secrets/prompt", map[string]any{
		"name": secretName, "title": "OpenRouter API key", "purpose": "ghost-text code suggestions (openrouter.ai/keys)",
	})
	if err != nil {
		return err
	}
	key := secretValue(reply)
	if key == "" {
		return nil
	}
	a.setKey(key)
	a.mu.Lock()
	a.warnedMissingKey = false
	a.mu.Unlock()
	a.setProblem(problemNone, "")
	a.toast("info", "OpenRouter key saved")
	return nil
}

func (a *app) forgetKey() error {
	if _, err := a.request("secrets/delete", map[string]any{"name": secretName}); err != nil {
		return err
	}
	a.setKey("")
	a.setProblem(problemNoKey, "")
	a.toast("info", "OpenRouter key removed")
	return nil
}

// requestDeps is the provider's view of the world for one request.
type requestDeps struct{ app *app }

func (d requestDeps) apiKey() string {
	a := d.app
	a.mu.Lock()
	loaded, key := a.keyLoaded, a.apiKeyValue
	a.mu.Unlock()
	if loaded {
		return key
	}
	saved, _ := a.request("secrets/get", map[string]any{"name": secretName})
	key = secretValue(saved)
	if key == "" {
		key = os.Getenv("OPENROUTER_API_KEY")
	}
	a.setKey(key)
	return key
}

func (d requestDeps) complete(ctx context.Context, apiKey, model string, messages []message, maxTokens int) (string, error) {
	a := d.app
	a.changeInFlight(1)
	text, err := defaultOpenRouter.complete(ctx, apiKey, model, messages, maxTokens)
	a.changeInFlight(-1)

	var failure *completeError
	switch {
	case err == nil:
		a.mu.Lock()
		hadError := a.problem == problemError
		a.mu.Unlock()
		if hadError {
			a.setProblem(problemNone, "")
		}
	case errors.As(err, &failure) && failure.badKey:
		// onBadKey shows it.
	case ctx.Err() == nil:
		a.setProblem(problemError, err.Error())
	}
	return text, err
}

func (d requestDeps) onMissingKey() {
	a := d.app
	logf(`no API key: run "OpenRouter Ghost: Set API key"`)
	a.setProblem(problemNoKey, "")
	a.mu.Lock()
	alreadyAsked := a.warnedMissingKey
	a.warnedMissingKey = true
	a.mu.Unlock()
	if alreadyAsked {
		return
	}
	// Ask once per session; Esc keeps it quiet until "Set API key" is run.
	go func() {
		if err := a.askForKey(); err != nil {
			logf("key prompt failed: %v", err)
		}
	}()
}

func (d requestDeps) onBadKey() {
	a := d.app
	a.setKey("")
	a.mu.Lock()
	a.warnedMissingKey = true
	a.mu.Unlock()
	a.setProblem(problemBadKey, "")
	a.toast("error", `OpenRouter refused the API key. Run "OpenRouter Ghost: Set API key" again.`)
}

func (a *app) inlineCompletion(id json.RawMessage, rawParams json.RawMessage) {
	var params completionParams
	json.Unmarshal(rawParams, &params)
	ctx, cancel := context.WithCancel(context.Background())
	a.running.Store(string(id), cancel)

	go func() {
		defer func() {
			a.running.Delete(string(id))
			cancel()
		}()
		a.mu.Lock()
		current := a.settings
		a.mu.Unlock()
		where := fmt.Sprintf("%s %d:%d (%s)", params.LanguageID, params.Position.Line, params.Position.Col, params.Context.TriggerKind)

		suggestion, err := a.provider.provide(ctx, params, current, requestDeps{app: a})
		switch {
		case err != nil:
			if ctx.Err() == nil {
				logf("%v", err)
			}
			a.respond(id, nil)
		case suggestion == "":
			logf("%s: no suggestion", where)
			a.respond(id, nil)
		default:
			logf("%s: suggested %d chars", where, len([]rune(suggestion)))
			a.respond(id, map[string]any{"items": []any{map[string]any{"insertText": suggestion}}})
		}
	}()
}

func (a *app) executeCommand(id json.RawMessage, command string) {
	commands := map[string]func() error{
		"openrouter-ghost.set_key":    a.askForKey,
		"openrouter-ghost.forget_key": a.forgetKey,
	}
	run, found := commands[command]
	if !found {
		a.respondError(id, -32601, "Unknown command "+command)
		return
	}
	go func() {
		if err := run(); err != nil {
			a.respondError(id, -32000, err.Error())
			return
		}
		a.respond(id, nil)
	}()
}

func (a *app) setSettings(rawParams json.RawMessage) {
	var params struct {
		Settings settings `json:"settings"`
	}
	json.Unmarshal(rawParams, &params)
	a.mu.Lock()
	a.settings = params.Settings
	a.mu.Unlock()
}

func (a *app) handle(message incoming) {
	if message.Method == "" {
		a.onResponse(message)
		return
	}
	switch message.Method {
	case "initialize":
		a.setSettings(message.Params)
		a.mu.Lock()
		logf("started, model %s", a.settings.model())
		a.mu.Unlock()
		a.respond(message.ID, map[string]any{
			"name": "openrouter-ghost", "version": version, "api": "1.0", "handles": map[string]any{"cancelRequest": true},
		})
		a.showStatus()
	case "provide/inlineCompletion":
		a.inlineCompletion(message.ID, message.Params)
	case "$/cancelRequest":
		var params struct {
			ID json.RawMessage `json:"id"`
		}
		json.Unmarshal(message.Params, &params)
		if cancel, found := a.running.Load(string(params.ID)); found {
			cancel.(context.CancelFunc)()
		}
	case "commands/execute":
		var params struct {
			Command string `json:"command"`
		}
		json.Unmarshal(message.Params, &params)
		a.executeCommand(message.ID, params.Command)
	case "settings/didChange":
		a.setSettings(message.Params)
		a.showStatus()
	case "shutdown":
		a.respond(message.ID, nil)
	case "exit":
		os.Exit(0)
	default:
		if len(message.ID) > 0 && string(message.ID) != "null" {
			a.respondError(message.ID, -32601, "Unknown method "+message.Method)
		}
	}
}

func main() {
	a := &app{provider: newProvider()}
	reader := bufio.NewReader(os.Stdin)
	for {
		body, err := readMessage(reader)
		if errors.Is(err, io.EOF) {
			os.Exit(0)
		}
		if err != nil {
			logf("read failed: %v", err)
			os.Exit(1)
		}
		var message incoming
		if err := json.Unmarshal(body, &message); err != nil {
			logf("bad message: %v", err)
			continue
		}
		a.handle(message)
	}
}
