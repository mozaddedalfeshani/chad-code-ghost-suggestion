package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var testMessages = []message{{Role: "user", Content: "hi"}}

func fakeOpenRouter(t *testing.T, status int, body string, seen *http.Request, seenBody *map[string]any) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = *r
		}
		if seenBody != nil {
			json.NewDecoder(r.Body).Decode(seenBody)
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestCompletePostsModelMessagesAndTheBearerKey(t *testing.T) {
	var seen http.Request
	var body map[string]any
	server := fakeOpenRouter(t, 200, sse("x ", "+ 1"), &seen, &body)
	client := openRouter{endpoint: server.URL, timeout: time.Second}

	text, err := client.complete(context.Background(), "sk-test", "m/1", testMessages, 64, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, text, "x + 1")
	assertEqual(t, seen.Header.Get("Authorization"), "Bearer sk-test")
	assertEqual(t, body["model"].(string), "m/1")
	assertEqual(t, body["max_tokens"].(float64), 64)
	assertEqual(t, body["stream"].(bool), true)
	assertEqual(t, body["provider"].(map[string]any)["sort"].(string), "throughput")
	assertEqual(t, body["reasoning"].(map[string]any)["effort"].(string), "minimal")
}

func TestCompleteIsEmptyWithoutAChoice(t *testing.T) {
	server := fakeOpenRouter(t, 200, ": OPENROUTER PROCESSING\n\ndata: [DONE]\n\n", nil, nil)
	text, err := openRouter{endpoint: server.URL, timeout: time.Second}.complete(context.Background(), "k", "m", testMessages, 8, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, text, "")
}

func TestCompleteMarksA401AsABadKeyAndNeverLeaksTheKey(t *testing.T) {
	server := fakeOpenRouter(t, 401, `{"error":{"message":"No auth credentials found"}}`, nil, nil)
	_, err := openRouter{endpoint: server.URL, timeout: time.Second}.complete(context.Background(), "sk-secret", "m", testMessages, 8, nil)
	failure, ok := err.(*completeError)
	if !ok || !failure.badKey {
		t.Fatalf("want a bad-key error, got %v", err)
	}
	assertEqual(t, failure.Error(), "OpenRouter 401: No auth credentials found")
	if strings.Contains(failure.Error(), "sk-secret") {
		t.Error("error message contains the key")
	}
}

func TestCompleteReportsOtherErrorsWithTheStatus(t *testing.T) {
	server := fakeOpenRouter(t, 429, `{"error":{"message":"Rate limited"}}`, nil, nil)
	_, err := openRouter{endpoint: server.URL, timeout: time.Second}.complete(context.Background(), "k", "m", testMessages, 8, nil)
	assertEqual(t, err.Error(), "OpenRouter 429: Rate limited")
	assertEqual(t, err.(*completeError).badKey, false)
}

func slowServer(t *testing.T) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestCompleteGivesUpAfterTheTimeout(t *testing.T) {
	client := openRouter{endpoint: slowServer(t).URL, timeout: 50 * time.Millisecond}
	started := time.Now()
	if _, err := client.complete(context.Background(), "k", "m", testMessages, 8, nil); err == nil {
		t.Fatal("want a timeout error")
	}
	if time.Since(started) > 2*time.Second {
		t.Error("timeout did not stop the request")
	}
}

func TestCompleteStopsWhenTheCallerCancels(t *testing.T) {
	client := openRouter{endpoint: slowServer(t).URL, timeout: 10 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	started := time.Now()
	if _, err := client.complete(ctx, "k", "m", testMessages, 8, nil); err == nil {
		t.Fatal("want a cancel error")
	}
	if time.Since(started) > 2*time.Second {
		t.Error("cancel did not stop the request")
	}
}

// sse is a streamed reply: one chunk per piece, with OpenRouter's comment line first.
func sse(pieces ...string) string {
	var out strings.Builder
	out.WriteString(": OPENROUTER PROCESSING\n\n")
	for _, piece := range pieces {
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": piece}}}})
		out.WriteString("data: " + string(chunk) + "\n\n")
	}
	out.WriteString("data: [DONE]\n\n")
	return out.String()
}

// Once `enough` says the reply is complete, the stream is closed: no waiting for the rest.
func TestCompleteStopsStreamingWhenEnough(t *testing.T) {
	closed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.TrimSuffix(sse("return 1\n", "x"), "data: [DONE]\n\n")))
		w.(http.Flusher).Flush()
		select { // the slow tail of the reply
		case <-r.Context().Done():
			close(closed)
		case <-time.After(3 * time.Second):
		}
	}))
	t.Cleanup(server.Close)
	client := openRouter{endpoint: server.URL, timeout: 5 * time.Second}
	started := time.Now()
	text, err := client.complete(context.Background(), "k", "m", testMessages, 64, func(raw string) bool { return strings.Contains(raw, "\n") })
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(started) > time.Second {
		t.Error("should stop as soon as enough came")
	}
	assertEqual(t, strings.HasPrefix(text, "return 1\n"), true)
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Error("the connection should be closed so the provider stops generating")
	}
}

// An error chunk after the 200 is a failure, not an empty suggestion.
func TestCompleteReportsAnErrorInTheStream(t *testing.T) {
	body := ": OPENROUTER PROCESSING\n\ndata: {\"error\":{\"code\":502,\"message\":\"Provider disconnected\"},\"choices\":[{\"delta\":{\"content\":\"\"},\"finish_reason\":\"error\"}]}\n\n"
	server := fakeOpenRouter(t, 200, body, nil, nil)
	_, err := openRouter{endpoint: server.URL, timeout: time.Second}.complete(context.Background(), "k", "m", testMessages, 8, nil)
	if err == nil || !strings.Contains(err.Error(), "502: Provider disconnected") {
		t.Fatalf("want the stream error, got %v", err)
	}
}
