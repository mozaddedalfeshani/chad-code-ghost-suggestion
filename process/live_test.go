//go:build live

package main

// Live speed check against OpenRouter (costs a few cents):
//   OPENROUTER_API_KEY=... go test -tags live -run TestLiveSpeed -v .
// Compares the 0.4 request (whole reply, default routing) with the current one
// (streamed, stops at the block's end, lowest-latency endpoint, warm connection).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"
)

var liveSpots = []struct{ prefix, suffix, lang, path string }{
	{"def fibonacci(n):\n    ", "\n\nprint(fibonacci(10))\n", "python", "/p/fib.py"},
	{"function debounce(fn, ms) {\n  ", "\n}\n", "javascript", "/p/util.js"},
	{"func reverse(s string) string {\n\t", "\n}\n", "go", "/p/rev.go"},
	{"class Stack:\n    def __init__(self):\n        self.items = []\n\n    def push(self, item):\n        ", "\n", "python", "/p/stack.py"},
}

// oldComplete is 0.4.4's request: stream false, no routing preference, default client.
func oldComplete(ctx context.Context, apiKey, model string, messages []message, maxTokens int) (string, error) {
	body, _ := json.Marshal(map[string]any{"model": model, "messages": messages, "max_tokens": maxTokens, "temperature": 0.2, "stream": false})
	request, _ := http.NewRequestWithContext(ctx, http.MethodPost, defaultOpenRouter.endpoint, bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+apiKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	var reply struct {
		Choices []struct{ Message struct{ Content string } } `json:"choices"`
	}
	json.Unmarshal(raw, &reply)
	if response.StatusCode != 200 || len(reply.Choices) == 0 {
		return "", fmt.Errorf("status %d", response.StatusCode)
	}
	return reply.Choices[0].Message.Content, nil
}

func median(values []time.Duration) time.Duration {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

func TestLiveSpeed(t *testing.T) {
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		t.Skip("no OPENROUTER_API_KEY")
	}
	model := os.Getenv("MODEL")
	if model == "" {
		model = defaultModel
	}
	client := defaultOpenRouter
	client.timeout = 15 * time.Second
	client.warm()

	const rounds = 3
	var oldTimes, newTimes []time.Duration
	for round := 0; round < rounds; round++ {
		for i, s := range liveSpots {
			messages := buildMessages(s.prefix, s.suffix, s.lang, s.path)
			ctx := context.Background()

			started := time.Now()
			oldRaw, oldErr := oldComplete(ctx, key, model, messages, 128)
			oldTook := time.Since(started)

			started = time.Now()
			newRaw, newErr := client.complete(ctx, key, model, messages, 128, func(raw string) bool { return enough(raw, s.prefix) })
			newTook := time.Since(started)

			if oldErr != nil || newErr != nil {
				t.Logf("spot %d: old err %v, new err %v", i, oldErr, newErr)
				continue
			}
			oldTimes, newTimes = append(oldTimes, oldTook), append(newTimes, newTook)
			t.Logf("spot %d round %d: old %4dms (%3d chars kept)  new %4dms (%3d chars kept)", i, round,
				oldTook.Milliseconds(), len(cleanSuggestion(oldRaw, s.prefix, s.suffix)),
				newTook.Milliseconds(), len(cleanSuggestion(newRaw, s.prefix, s.suffix)))
		}
	}
	if len(oldTimes) == 0 {
		t.Fatal("no successful requests")
	}
	t.Logf("MEDIAN %s: old %dms, new %dms (%d pairs)", model, median(oldTimes).Milliseconds(), median(newTimes).Milliseconds(), len(oldTimes))

	// Typing through: the next keystroke's answer from memory.
	p, d := newProvider(), liveDeps{key: key, client: client}
	text := "def fibonacci(n):\n    \n"
	params := paramsAt(text, 0)
	params.Position.Line, params.Position.Col = 1, 4
	first, err := p.provide(context.Background(), params, testSettings(), d)
	if err != nil || first == "" {
		t.Logf("typing-through check skipped: %q %v", first, err)
		return
	}
	typedText := "def fibonacci(n):\n    " + first[:1] + "\n"
	params.Text, params.Position.Col = &typedText, 5
	started := time.Now()
	rest, _ := p.provide(context.Background(), params, testSettings(), d)
	t.Logf("typed-through next suggestion: %v (%q…)", time.Since(started), firstLine(rest))
}

func firstLine(text string) string {
	if i := bytes.IndexByte([]byte(text), '\n'); i >= 0 {
		return text[:i]
	}
	return text
}

type liveDeps struct {
	key    string
	client openRouter
}

func (d liveDeps) apiKey() string { return d.key }
func (d liveDeps) complete(ctx context.Context, apiKey, model string, messages []message, maxTokens int, enough func(string) bool) (string, error) {
	return d.client.complete(ctx, apiKey, defaultModel, messages, maxTokens, enough)
}
func (d liveDeps) onMissingKey() {}
func (d liveDeps) onBadKey()     {}
