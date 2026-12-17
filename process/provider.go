package main

// Answers one `provide/inlineCompletion`: cut the text, ask the model (or the cache), clean the reply.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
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
	complete(ctx context.Context, apiKey, model string, messages []message, maxTokens int) (string, error)
	onMissingKey()
	onBadKey()
}

type provider struct {
	mu       sync.Mutex
	cache    *cache
	inFlight map[string]*flight // calls still waiting for the model, by cache key

	preloads      sync.WaitGroup
	cancelPreload context.CancelFunc
}

// flight is one call to the model that later requests for the same spot join.
type flight struct {
	done       chan struct{}
	suggestion string
	err        error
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

// ask answers from the cache, joins a call already asking for the same spot,
// or asks the model.
func (p *provider) ask(ctx context.Context, at spot, d deps) (string, error) {
	key := at.cacheKey()
	p.mu.Lock()
	if cached, found := p.cache.get(key); found {
		p.mu.Unlock()
		return cached, nil
	}
	if call, found := p.inFlight[key]; found {
		p.mu.Unlock()
		select {
		case <-call.done:
			if errors.Is(call.err, context.Canceled) && ctx.Err() == nil {
				return p.ask(ctx, at, d) // it was a cancelled preload: ask ourselves
			}
			return call.suggestion, call.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	call := &flight{done: make(chan struct{})}
	p.inFlight[key] = call
	p.mu.Unlock()

	call.suggestion, call.err = p.askModel(ctx, at, d)
	p.mu.Lock()
	delete(p.inFlight, key)
	if call.suggestion != "" {
		p.cache.set(key, call.suggestion)
	}
	p.mu.Unlock()
	close(call.done)
	return call.suggestion, call.err
}

func (p *provider) askModel(ctx context.Context, at spot, d deps) (string, error) {
	messages := buildMessages(at.prefix, at.suffix, at.languageID, at.path)
	raw, err := d.complete(ctx, d.apiKey(), at.model, messages, at.maxTokens)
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
