package main

import (
	"strings"
	"testing"
)

func TestStatusShowsTheShortModelName(t *testing.T) {
	item := statusItem(statusState{model: "qwen/qwen3-coder-30b-a3b-instruct"})
	assertEqual(t, item["id"].(string), "ghost")
	assertEqual(t, item["text"].(string), "qwen3-coder-30b-a3b-instruct")
	assertEqual(t, item["spinner"].(bool), false)
	assertEqual(t, item["command"].(string), "openrouter-ghost.pick_model")
	if !strings.Contains(item["tooltip"].(string), "qwen/qwen3-coder-30b-a3b-instruct") {
		t.Error("tooltip should name the full model id")
	}
}

func TestStatusSpinsWhileAskingTheModel(t *testing.T) {
	item := statusItem(statusState{model: "m/x", busy: true})
	assertEqual(t, item["spinner"].(bool), true)
}

func TestStatusAsksForAKeyWhenMissingOrRefused(t *testing.T) {
	for _, problem := range []string{problemNoKey, problemBadKey} {
		item := statusItem(statusState{model: "m/x", problem: problem})
		assertEqual(t, item["text"].(string), "OpenRouter: set key")
		assertEqual(t, item["command"].(string), "openrouter-ghost.set_key")
	}
}

func TestStatusShowsTheLastErrorInTheTooltip(t *testing.T) {
	item := statusItem(statusState{model: "m/x", problem: problemError, detail: "OpenRouter 429: Rate limited"})
	assertEqual(t, item["icon"].(string), iconWarning)
	if !strings.Contains(item["tooltip"].(string), "429: Rate limited") {
		t.Error("tooltip should show the error")
	}
}

func TestShortModelKeepsIdsWithoutAProvider(t *testing.T) {
	assertEqual(t, shortModel("plain-model"), "plain-model")
	assertEqual(t, shortModel("a/b/c"), "c")
}
