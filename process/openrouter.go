package main

// One OpenRouter chat completion, streamed, with a deadline and the caller's cancel.
// Streaming lets a reply stop as soon as it's complete (`enough`): closing the
// connection stops the provider generating (and billing) the rest.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type completeError struct {
	message string
	badKey  bool
}

func (e *completeError) Error() string { return e.message }

type openRouter struct {
	endpoint string
	timeout  time.Duration
}

var defaultOpenRouter = openRouter{endpoint: "https://openrouter.ai/api/v1/chat/completions", timeout: 4 * time.Second}

// httpClient keeps one warm HTTP/2 connection to OpenRouter: no TLS handshake
// before a suggestion, even after a pause in typing.
var httpClient = &http.Client{Transport: newTransport()}

func newTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.IdleConnTimeout = 10 * time.Minute
	transport.ForceAttemptHTTP2 = true
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: 30 * time.Second, PingTimeout: 10 * time.Second}
	return transport
}

// warm opens the connection ahead of the first suggestion (no key, nothing sent but a HEAD).
func (o openRouter) warm() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, o.endpoint, nil)
	if err != nil {
		return
	}
	if response, err := httpClient.Do(request); err == nil {
		io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		response.Body.Close()
	}
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// complete never puts the key in an error. enough (may be nil) is asked after
// each piece: true ends the reply there.
func (o openRouter) complete(ctx context.Context, apiKey, model string, messages []message, maxTokens int, enough func(string) bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()

	body, _ := json.Marshal(map[string]any{
		"model": model, "messages": messages, "max_tokens": maxTokens, "temperature": 0.2, "stream": true,
		"provider":  map[string]any{"sort": "throughput"}, // ghost text needs the whole reply: fastest generation wins ("latency" picked slow streamers)
		"reasoning": map[string]any{"effort": "minimal"},  // thinking is slow; "none" fails on models that must reason
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+apiKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream")
	request.Header.Set("X-Title", "Chad OpenRouter Ghost")

	response, err := httpClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("OpenRouter request failed: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var reply streamChunk
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		json.Unmarshal(raw, &reply)
		reason := "request failed"
		if reply.Error != nil && reply.Error.Message != "" {
			reason = reply.Error.Message
		}
		return "", &completeError{message: fmt.Sprintf("OpenRouter %d: %s", response.StatusCode, reason), badKey: response.StatusCode == 401}
	}
	return readStream(ctx, response.Body, enough)
}

// maxReply bounds what is kept from one reply (max_tokens keeps it far smaller).
const maxReply = 256 << 10

// readStream gathers the text of an SSE reply until [DONE], an error, or enough.
func readStream(ctx context.Context, body io.Reader, enough func(string) bool) (string, error) {
	var text strings.Builder
	lines := bufio.NewScanner(body)
	lines.Buffer(make([]byte, 64<<10), 1<<20)
	for lines.Scan() {
		data, isData := strings.CutPrefix(lines.Text(), "data:")
		if !isData { // blank separators and ": OPENROUTER PROCESSING" comments
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}
		var chunk streamChunk
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		if chunk.Error != nil {
			return "", &completeError{message: fmt.Sprintf("OpenRouter %v: %s", chunk.Error.Code, chunk.Error.Message)}
		}
		if len(chunk.Choices) == 0 || chunk.Choices[0].Delta.Content == "" {
			continue
		}
		text.WriteString(chunk.Choices[0].Delta.Content)
		if text.Len() > maxReply || (enough != nil && enough(text.String())) {
			break // returning closes the body: the provider stops
		}
	}
	if err := lines.Err(); err != nil && text.Len() == 0 {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("OpenRouter stream failed: %w", err)
	}
	return text.String(), nil
}
