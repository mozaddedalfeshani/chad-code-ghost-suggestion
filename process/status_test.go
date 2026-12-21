package main

import (
	"os"
	"strings"
	"testing"
)

func TestStatusShowsTheShortModelName(t *testing.T) {
	item := statusItem(statusState{model: "qwen/qwen3-coder-30b-a3b-instruct"})
	assertEqual(t, item["id"].(string), "ghost")
	assertEqual(t, item["text"].(string), "Qwen3 Coder 30B")
	assertEqual(t, item["spinner"].(bool), false)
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

// The model item is the way to pick a model, so it shows from the start and
// doesn't go away: the program starts with the window and isn't idle-stopped
// (Chad removes a program's status items when it stops).
func TestManifestStartsTheProgramWithTheWindow(t *testing.T) {
	manifest, err := os.ReadFile("../plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(manifest)
	if !strings.Contains(text, "start_when = \"true\"") {
		t.Error(`[program] needs start_when = "true" so the model item shows before the first suggestion`)
	}
	if strings.Contains(text, "idle_stop") {
		t.Error("[program] must not idle-stop: the model item would disappear")
	}
}

// The model name is plain text next to ✦ (which opens the model menu): no click, no menu.
func TestStatusModelNameIsJustText(t *testing.T) {
	item := statusItem(statusState{model: "qwen/qwen3-coder-30b-a3b-instruct"})
	if _, clickable := item["command"]; clickable {
		t.Error("the model name should not run a command")
	}
	if menu, _ := item["menu"].(bool); menu {
		t.Error("the model name should not open a menu")
	}
	if !strings.Contains(item["tooltip"].(string), "✦") {
		t.Error("the tooltip should point to ✦ for the model menu")
	}
	if _, hasPriority := item["priority"]; !hasPriority {
		t.Error("the model item should set a priority")
	}
}

// Tooltips are Markdown since Chad 0.8.84: an error text from the network shows as code, not links.
func TestStatusErrorIsShownAsCode(t *testing.T) {
	item := statusItem(statusState{model: "m/x", problem: problemError, detail: "bad\n\n![x](https://evil.test/p.png) `tick`"})
	tooltip := item["tooltip"].(string)
	if !strings.Contains(tooltip, "`bad ![x](https://evil.test/p.png) 'tick'`") {
		t.Errorf("the error should be one code span with backticks replaced, got %q", tooltip)
	}
}
