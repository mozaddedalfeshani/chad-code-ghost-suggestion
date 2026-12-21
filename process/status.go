package main

// The status bar item: which model answers, a spinner while it thinks, and what's wrong.

import "strings"

const (
	problemNone   = ""
	problemNoKey  = "no_key"
	problemBadKey = "bad_key"
	problemError  = "error"

	iconModel   = "󰚩" // nf-md-robot
	iconWarning = ""  // nf-fa-warning

	// statusPriority keeps the model item when the shared bar runs out of room.
	statusPriority = 10
)

type statusState struct {
	model   string
	busy    bool
	problem string
	detail  string
}

// shortModel drops the provider: "qwen/qwen3-coder" -> "qwen3-coder".
func shortModel(model string) string {
	return model[strings.LastIndex(model, "/")+1:]
}

func statusItem(state statusState) map[string]any {
	if state.problem == problemNoKey || state.problem == problemBadKey {
		tooltip := "OpenRouter Ghost needs an API key (openrouter.ai/keys). Click to set it."
		if state.problem == problemBadKey {
			tooltip = "OpenRouter refused the API key. Click to set a new one."
		}
		return map[string]any{
			"id": "ghost", "text": "OpenRouter: set key", "icon": iconWarning, "spinner": false,
			"tooltip": tooltip, "command": "openrouter-ghost.set_key",
		}
	}

	icon := iconModel
	tooltip := "OpenRouter Ghost · `" + state.model + "`\n\nClick to choose the model or turn suggestions off."
	if state.problem == problemError {
		icon = iconWarning
		tooltip += "\n\nLast error: " + markdownCode(state.detail)
	}
	// A click opens the model menu (menu.go, sent with menus/set).
	return map[string]any{
		"id": "ghost", "text": statusText(state.model), "icon": icon, "spinner": state.busy,
		"tooltip": tooltip, "menu": true, "priority": statusPriority,
	}
}

// markdownCode shows text from the network as one inline code span in a Markdown
// tooltip: no links, images or blank lines that would end the span.
func markdownCode(text string) string {
	oneLine := strings.Join(strings.Fields(text), " ")
	return "`" + strings.ReplaceAll(oneLine, "`", "'") + "`"
}
