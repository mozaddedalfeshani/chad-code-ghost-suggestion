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
	tooltip := "OpenRouter Ghost · " + state.model + "\nClick to choose the model or turn suggestions off."
	if state.problem == problemError {
		icon = iconWarning
		tooltip += "\nLast error: " + state.detail
	}
	// No command: a click opens the item's status menu (plugin.toml's [[menus]]).
	return map[string]any{
		"id": "ghost", "text": shortModel(state.model), "icon": icon, "spinner": state.busy,
		"tooltip": tooltip,
	}
}
