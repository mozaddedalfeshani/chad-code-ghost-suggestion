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
	mu    sync.Mutex
	cache *cache
}

func newProvider() *provider {
	return &provider{cache: newCache(100)}
}

// provide returns the suggestion, or "" for none.
func (p *provider) provide(ctx context.Context, params completionParams, s settings, d deps) (string, error) {
	invoked := params.Context.TriggerKind == "invoked"
	if !invoked && s.Automatic != nil && !*s.Automatic {
		return "", nil
	}
	if params.Text == nil || isSensitivePath(params.Path) {
		return "", nil
	}

	model := s.model()
	prefix, suffix := splitAtCursor(*params.Text, params.Position.Line, params.Position.Col,
		orDefault(s.LinesBefore, 80), orDefault(s.LinesAfter, 30))
	keyJSON, _ := json.Marshal([]string{model, params.LanguageID, prefix, suffix})
	cacheKey := string(keyJSON)

	p.mu.Lock()
	cached, found := p.cache.get(cacheKey)
	p.mu.Unlock()
	if found {
		return cached, nil
	}

	key := d.apiKey()
	if key == "" {
		d.onMissingKey()
		return "", nil
	}
	messages := buildMessages(prefix, suffix, params.LanguageID, params.Path)
	raw, err := d.complete(ctx, key, model, messages, orDefault(s.MaxTokens, 128))
	var failure *completeError
	if errors.As(err, &failure) && failure.badKey {
		d.onBadKey()
		return "", nil
	}
	if err != nil {
		return "", err
	}

	suggestion := cleanSuggestion(raw, prefix, suffix)
	if suggestion != "" {
		p.mu.Lock()
		p.cache.set(cacheKey, suggestion)
		p.mu.Unlock()
	}
	return suggestion, nil
}
