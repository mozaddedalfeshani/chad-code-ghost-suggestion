package main

// One OpenRouter chat completion, with a deadline and the caller's cancel.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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

type chatReply struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

// complete never puts the key in an error.
func (o openRouter) complete(ctx context.Context, apiKey, model string, messages []message, maxTokens int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()

	body, _ := json.Marshal(map[string]any{
		"model": model, "messages": messages, "max_tokens": maxTokens, "temperature": 0.2, "stream": false,
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+apiKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Title", "Chad OpenRouter Ghost")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("OpenRouter request failed: %w", err)
	}
	defer response.Body.Close()

	var reply chatReply
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	json.Unmarshal(raw, &reply)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		reason := reply.Error.Message
		if reason == "" {
			reason = "request failed"
		}
		return "", &completeError{message: fmt.Sprintf("OpenRouter %d: %s", response.StatusCode, reason), badKey: response.StatusCode == 401}
	}
	if len(reply.Choices) == 0 {
		return "", nil
	}
	return reply.Choices[0].Message.Content, nil
}
