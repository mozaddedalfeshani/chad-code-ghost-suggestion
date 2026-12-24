package main

// Answers one `provide/inlineCompletion`: cut the text, ask the model (or the cache), clean the reply.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

const defaultModel = "qwen/qwen3-coder-30b-a3b-instruct"

type settings struct {
	Model       string `json:"model"`
	CustomModel string `json:"custom_model"`
	Automatic   *bool  `json:"automatic"`
	MaxTokens   *int   `json:"max_tokens"`
	LinesBefore *int   `json:"lines_before"`
	LinesAfter  *int   `json:"lines_after"`
	Prefetch    *bool  `json:"prefetch"`
	NextEdit    *bool  `json:"next_edit"`
}

// model is the dropdown's model, or the typed id when "Custom" is picked.
func (s settings) model() string {
	model := s.Model
	if model == "custom" {
		model = s.CustomModel
	}
	if model = strings.TrimSpace(model); model == "" {
		return defaultModel
	}
	return model
}

func orDefault(value *int, fallback int) int {
	if value == nil {
		return fallback
	}
	return *value
}

type completionParams struct {
	Path       string  `json:"path"`
	LanguageID string  `json:"languageId"`
	Version    int     `json:"version"`
	Text       *string `json:"text"`
	Position   struct {
		Line int `json:"line"`
		Col  int `json:"col"`
	} `json:"position"`
	Context struct {
		TriggerKind string `json:"triggerKind"`
	} `json:"context"`
}

// deps is what the provider needs from the outside world; tests pass fakes.
type deps interface {
	apiKey() string
	complete(ctx context.Context, apiKey, model string, messages []message, maxTokens int, enough func(string) bool) (string, error)
	onMissingKey()
	onBadKey()
}

type provider struct {
	mu       sync.Mutex
	cache    *cache
	recent   []answered         // the latest suggestions, newest last, for typing through
	inFlight map[string]*flight // calls still waiting for the model, by cache key

	preloads      sync.WaitGroup
	cancelPreload context.CancelFunc
}

// answered is one suggestion and where it was asked.
type answered struct {
	base, prefix, suggestion string
}

// keepRecent is how many suggestions typing through can reuse.
const keepRecent = 32

// grace is how long a call nobody waits for keeps going: Chad cancels a request
// on the next key, and the request after that key (about 100 ms later) often
// wants the same answer, typed through.
const grace = 400 * time.Millisecond

// flight is one call to the model that later requests join: for the same spot,
// or a spot the user reached by typing what it may suggest.
type flight struct {
	done         chan struct{}
	base, prefix string
	suggestion   string
	err          error
	waiters      int
	cancel       context.CancelFunc
}

// spot is what one suggestion is asked for.
type spot struct {
	model, languageID, path string
	prefix, suffix          string
	maxTokens               int
}

func (s spot) cacheKey() string {
	keyJSON, _ := json.Marshal([]string{s.model, s.languageID, s.prefix, s.suffix})
	return string(keyJSON)
}

// baseKey is the spot without the prefix: typing on a line keeps it.
func (s spot) baseKey() string {
	keyJSON, _ := json.Marshal([]string{s.model, s.languageID, s.path, s.suffix})
	return string(keyJSON)
}

func newProvider() *provider {
	return &provider{cache: newCache(100), inFlight: map[string]*flight{}}
}

// provide returns the suggestion, or "" for none. A suggestion also starts
// preloading the next one (the spot after it, as if accepted).
func (p *provider) provide(ctx context.Context, params completionParams, s settings, d deps) (string, error) {
	invoked := params.Context.TriggerKind == "invoked"
	if !invoked && s.Automatic != nil && !*s.Automatic {
		return "", nil
	}
	if params.Text == nil || isSensitivePath(params.Path) {
		return "", nil
	}
	if d.apiKey() == "" {
		d.onMissingKey()
		return "", nil
	}

	here := p.spotAt(*params.Text, params.Position.Line, params.Position.Col, params, s)
	suggestion, err := p.ask(ctx, here, d)
	if err != nil || suggestion == "" {
		return suggestion, err
	}
	if s.Prefetch == nil || *s.Prefetch {
		text, line, col := afterAccepting(*params.Text, params.Position.Line, params.Position.Col, suggestion)
		p.preload(p.spotAt(text, line, col, params, s), d)
	}
	return suggestion, nil
}

func (p *provider) spotAt(text string, line, col int, params completionParams, s settings) spot {
	prefix, suffix := splitAtCursor(text, line, col, orDefault(s.LinesBefore, 80), orDefault(s.LinesAfter, 30))
	return spot{model: s.model(), languageID: params.LanguageID, path: params.Path, prefix: prefix, suffix: suffix, maxTokens: orDefault(s.MaxTokens, 128)}
}

// ask answers from memory (the same spot, or one typed through), joins a call
// already asking, or asks the model.
func (p *provider) ask(ctx context.Context, at spot, d deps) (string, error) {
	key, base := at.cacheKey(), at.baseKey()
	p.mu.Lock()
	if cached, found := p.cache.get(key); found {
		p.mu.Unlock()
		return cached, nil
	}
	if rest, found := p.typedThroughRecent(base, at.prefix); found {
		p.mu.Unlock()
		return rest, nil
	}
	call := p.inFlight[key]
	if call == nil {
		call = p.flightTypedThrough(base, at.prefix)
	}
	if call == nil {
		call = p.startFlight(key, base, at, d)
	}
	call.waiters++
	p.mu.Unlock()

	select {
	case <-call.done:
	case <-ctx.Done():
		p.leave(call)
		return "", ctx.Err()
	}
	if errors.Is(call.err, context.Canceled) && ctx.Err() == nil {
		return p.ask(ctx, at, d) // it was given up just before we came: ask again
	}
	if call.err != nil || call.prefix == at.prefix {
		return call.suggestion, call.err
	}
	rest, _ := typedThrough(call.prefix, call.suggestion, at.prefix)
	return rest, nil
}

// typedThroughRecent finds a recent suggestion the user typed into (call with p.mu held).
func (p *provider) typedThroughRecent(base, prefix string) (string, bool) {
	for i := len(p.recent) - 1; i >= 0; i-- {
		if p.recent[i].base != base {
			continue
		}
		if rest, found := typedThrough(p.recent[i].prefix, p.recent[i].suggestion, prefix); found {
			return rest, true
		}
	}
	return "", false
}

// flightTypedThrough finds a call asked at an earlier spot on the way here (p.mu held).
func (p *provider) flightTypedThrough(base, prefix string) *flight {
	for _, call := range p.inFlight {
		if typed, found := typedSince(call.prefix, prefix); call.base == base && found && typed != "" {
			return call
		}
	}
	return nil
}

// startFlight asks the model in the background (p.mu held). The call has its own
// context: it ends when nobody has waited for it for `grace`, or when it's done.
func (p *provider) startFlight(key, base string, at spot, d deps) *flight {
	ctx, cancel := context.WithCancel(context.Background())
	call := &flight{done: make(chan struct{}), base: base, prefix: at.prefix, cancel: cancel}
	p.inFlight[key] = call
	go func() {
		suggestion, err := p.askModel(ctx, at, d)
		cancel()
		p.mu.Lock()
		call.suggestion, call.err = suggestion, err
		delete(p.inFlight, key)
		if suggestion != "" {
			p.cache.set(key, suggestion)
			p.recent = append(p.recent, answered{base: base, prefix: at.prefix, suggestion: suggestion})
			p.recent = p.recent[max(0, len(p.recent)-keepRecent):]
		}
		p.mu.Unlock()
		close(call.done)
	}()
	return call
}

// leave: one waiter stopped waiting; with none left after `grace`, the call stops.
func (p *provider) leave(call *flight) {
	p.mu.Lock()
	call.waiters--
	p.mu.Unlock()
	time.AfterFunc(grace, func() {
		p.mu.Lock()
		idle := call.waiters == 0
		p.mu.Unlock()
		if idle {
			call.cancel()
		}
	})
}

func (p *provider) askModel(ctx context.Context, at spot, d deps) (string, error) {
	messages := buildMessages(at.prefix, at.suffix, at.languageID, at.path)
	raw, err := d.complete(ctx, d.apiKey(), at.model, messages, at.maxTokens, func(raw string) bool { return enough(raw, at.prefix) })
	var failure *completeError
	if errors.As(err, &failure) && failure.badKey {
		d.onBadKey()
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return cleanSuggestion(raw, at.prefix, at.suffix), nil
}

// preload asks for `at` in the background; a newer preload cancels this one.
func (p *provider) preload(at spot, d deps) {
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	if p.cancelPreload != nil {
		p.cancelPreload()
	}
	p.cancelPreload = cancel
	p.mu.Unlock()
	p.preloads.Add(1)
	go func() {
		defer p.preloads.Done()
		defer cancel()
		p.ask(ctx, at, d) // its error only means no head start
	}()
}

// waitForPreload is for tests: the background preloads have finished.
func (p *provider) waitForPreload() {
	p.preloads.Wait()
}

// afterAccepting is the text and cursor once `suggestion` is inserted at
// (line, col), columns in characters as splitAtCursor counts them.
func afterAccepting(text string, line, col int, suggestion string) (string, int, int) {
	lines := strings.Split(text, "\n")
	line = min(max(line, 0), len(lines)-1)
	chars := []rune(lines[line])
	col = min(max(col, 0), len(chars))
	lines[line] = string(chars[:col]) + suggestion + string(chars[col:])
	newText := strings.Join(lines, "\n")

	inserted := strings.Split(suggestion, "\n")
	if len(inserted) == 1 {
		return newText, line, col + len([]rune(suggestion))
	}
	return newText, line + len(inserted) - 1, len([]rune(inserted[len(inserted)-1]))
}
