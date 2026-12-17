package main

// The model picker: the status item's click opens it. Chad doesn't let a plugin
// write the user's settings, so the pick is kept in Chad's plugin state and wins
// over the Settings value until that value is changed.

import (
	"regexp"
	"strings"
)

// pickCustom is the picker row's value for "type any model id".
const pickCustom = "custom"

type presetModel struct {
	id    string
	label string
}

// presetModels are the manifest's Model choices, in the same order (a test checks it).
var presetModels = []presetModel{
	{"qwen/qwen3-coder-30b-a3b-instruct", "Qwen3 Coder 30B A3B · fast, small (recommended)"},
	{"mistralai/codestral-2508", "Codestral · made for code completion"},
	{"qwen/qwen3-coder-flash", "Qwen3 Coder Flash · fast"},
	{"deepseek/deepseek-v4.1-flash", "DeepSeek V4.1 Flash · cheap"},
	{"google/gemini-3.1-flash-lite", "Gemini 3.1 Flash Lite · fast"},
	{"openai/gpt-4.1-nano", "GPT-4.1 nano · fast"},
	{"anthropic/claude-haiku-5.5", "Claude Haiku 5.5 · smarter"},
	{"qwen/qwen-2.5-coder-32b-instruct", "Qwen 2.5 Coder 32B · old default"},
}

// "provider/model", optionally ":variant" (":free"); "~" starts OpenRouter's alias ids.
var modelIDPattern = regexp.MustCompile(`^~?[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._:+-]*$`)

func validModelID(id string) bool {
	return len(id) <= 120 && modelIDPattern.MatchString(id)
}

func isPreset(id string) bool {
	for _, preset := range presetModels {
		if preset.id == id {
			return true
		}
	}
	return false
}

// modelPickItems are the picker's rows; the model in use is marked.
func modelPickItems(current string) []map[string]any {
	items := make([]map[string]any, 0, len(presetModels)+1)
	for _, preset := range presetModels {
		detail := preset.id
		if preset.id == current {
			detail = "✓ in use · " + preset.id
		}
		items = append(items, map[string]any{"label": preset.label, "detail": detail, "value": preset.id})
	}
	customDetail := "any OpenRouter model id (openrouter.ai/models)"
	if !isPreset(current) {
		customDetail = "✓ in use · " + current
	}
	return append(items, map[string]any{"label": "Custom model id…", "detail": customDetail, "value": pickCustom})
}

// resolveModel is the picked model, else the Settings one.
func resolveModel(picked string, s settings) string {
	if picked = strings.TrimSpace(picked); picked != "" {
		return picked
	}
	return s.model()
}

// modelSettingChanged says whether the user changed the model in Settings
// (then the Settings value takes over from an earlier pick).
func modelSettingChanged(before, after settings) bool {
	return before.Model != after.Model || before.CustomModel != after.CustomModel
}

// usePrefix starts the commands of the status menu's model entries.
const usePrefix = "openrouter-ghost.use."

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

// presetCommandID is the status menu command that switches to a preset:
// "qwen/qwen3-coder" -> "openrouter-ghost.use.qwen_qwen3_coder".
func presetCommandID(modelID string) string {
	return usePrefix + strings.Trim(nonSlugChars.ReplaceAllString(strings.ToLower(modelID), "_"), "_")
}

// presetForCommand is the preset a status menu command switches to.
func presetForCommand(command string) (string, bool) {
	for _, preset := range presetModels {
		if presetCommandID(preset.id) == command {
			return preset.id, true
		}
	}
	return "", false
}
