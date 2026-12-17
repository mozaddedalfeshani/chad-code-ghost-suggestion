package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

const modelsBody = `{"data": [
	{"id": "z-ai/glm-5", "name": "Z.AI: GLM 5", "context_length": 202752},
	{"id": "mistralai/codestral-2508", "name": "Mistral: Codestral 2508", "context_length": 256000},
	{"id": "anthropic/claude-sonnet-5.5", "name": "Anthropic: Claude Sonnet 5.5", "context_length": 1000000},
	{"id": "bad id with spaces", "name": "Broken"},
	{"id": "openai/gpt-4o:free", "name": "", "context_length": 0}
]}`

func TestFetchModelsReadsOpenRoutersListWithoutTheKey(t *testing.T) {
	var seen http.Request
	server := fakeOpenRouter(t, 200, modelsBody, &seen, nil)
	models, err := fetchModels(context.Background(), server.URL, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if seen.Header.Get("Authorization") != "" {
		t.Error("the public model list must not get the API key")
	}
	// Bad ids are dropped; sorted by name; a missing name falls back to the id.
	var ids []string
	for _, m := range models {
		ids = append(ids, m.id)
	}
	assertEqual(t, strings.Join(ids, ","), "anthropic/claude-sonnet-5.5,mistralai/codestral-2508,openai/gpt-4o:free,z-ai/glm-5")
	assertEqual(t, models[2].name, "openai/gpt-4o:free")
	assertEqual(t, models[0].contextLength, 1000000)
}

func TestFetchModelsReportsAFailure(t *testing.T) {
	server := fakeOpenRouter(t, 503, `{"error": {"message": "down"}}`, nil, nil)
	if _, err := fetchModels(context.Background(), server.URL, time.Second); err == nil {
		t.Error("a 503 should be an error")
	}
}

func TestContextSizeIsShort(t *testing.T) {
	assertEqual(t, contextSize(0), "")
	assertEqual(t, contextSize(8192), "8K")
	assertEqual(t, contextSize(131072), "131K")
	assertEqual(t, contextSize(1000000), "1M")
	assertEqual(t, contextSize(2097152), "2.1M")
}

// Recommended first, then every other model once, then the custom row.
func TestAllModelsAreListedAfterThePresets(t *testing.T) {
	remote := []remoteModel{
		{id: "anthropic/claude-sonnet-5.5", name: "Anthropic: Claude Sonnet 5.5", contextLength: 1000000},
		{id: "mistralai/codestral-2508", name: "Mistral: Codestral 2508", contextLength: 256000},
	}
	items := modelPickItems("anthropic/claude-sonnet-5.5", remote)
	assertEqual(t, len(items), len(presetModels)+1+1) // codestral is a preset: listed once
	sonnet := items[len(presetModels)]
	assertEqual(t, sonnet["value"].(string), "anthropic/claude-sonnet-5.5")
	assertEqual(t, sonnet["label"].(string), "Anthropic: Claude Sonnet 5.5")
	if detail := sonnet["detail"].(string); !strings.Contains(detail, "✓ in use") || !strings.Contains(detail, "1M") {
		t.Errorf("the model in use should be marked, with its context size: %q", detail)
	}
	last := items[len(items)-1]
	assertEqual(t, last["value"].(string), pickCustom)
	if strings.Contains(last["detail"].(string), "in use") {
		t.Error("a listed model in use is marked on its own row, not the custom row")
	}
}
