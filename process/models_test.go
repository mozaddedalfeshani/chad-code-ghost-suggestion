package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPickerListsThePresetsThenCustom(t *testing.T) {
	items := modelPickItems("mistralai/codestral-2508")
	assertEqual(t, len(items), len(presetModels)+1)
	for i, preset := range presetModels {
		assertEqual(t, items[i]["value"].(string), preset.id)
		assertEqual(t, items[i]["label"].(string), preset.label)
	}
	last := items[len(items)-1]
	assertEqual(t, last["value"].(string), pickCustom)
}

func TestPickerMarksTheModelInUse(t *testing.T) {
	items := modelPickItems("mistralai/codestral-2508")
	for _, item := range items {
		inUse := strings.Contains(item["detail"].(string), "in use")
		assertEqual(t, inUse, item["value"] == "mistralai/codestral-2508")
	}
}

func TestPickerShowsACustomModelInUseOnTheCustomRow(t *testing.T) {
	items := modelPickItems("anthropic/claude-sonnet-5.5")
	last := items[len(items)-1]
	if !strings.Contains(last["detail"].(string), "anthropic/claude-sonnet-5.5") {
		t.Errorf("custom row should name the custom model in use, got %q", last["detail"])
	}
}

func TestThePickedModelWinsOverSettings(t *testing.T) {
	fromSettings := settings{Model: "mistralai/codestral-2508"}
	assertEqual(t, resolveModel("", fromSettings), "mistralai/codestral-2508")
	assertEqual(t, resolveModel("  openai/gpt-4.1-nano ", fromSettings), "openai/gpt-4.1-nano")
}

func TestModelIDsMustLookLikeOpenRouterIDs(t *testing.T) {
	for _, good := range []string{"anthropic/claude-sonnet-5.5", "openai/gpt-4o:free", "meta-llama/llama-3.1-8b-instruct", "~anthropic/claude-haiku-latest"} {
		if !validModelID(good) {
			t.Errorf("%q should be accepted", good)
		}
	}
	for _, bad := range []string{"", "nomodel", "a/", "/b", "a b/c", "a/b\nc", "a/b/c", "x/" + strings.Repeat("y", 200)} {
		if validModelID(bad) {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestSettingsModelChangeIsDetected(t *testing.T) {
	before := settings{Model: "a/b", CustomModel: "c/d"}
	assertEqual(t, modelSettingChanged(before, settings{Model: "a/b", CustomModel: "c/d", MaxTokens: new(int)}), false)
	assertEqual(t, modelSettingChanged(before, settings{Model: "x/y", CustomModel: "c/d"}), true)
	assertEqual(t, modelSettingChanged(before, settings{Model: "a/b", CustomModel: "e/f"}), true)
}

func TestStatusClickOpensTheModelPicker(t *testing.T) {
	item := statusItem(statusState{model: "m/x"})
	assertEqual(t, item["command"].(string), "openrouter-ghost.pick_model")
	if !strings.Contains(item["tooltip"].(string), "Click to choose") {
		t.Errorf("tooltip should say a click chooses the model, got %q", item["tooltip"])
	}
}

// The manifest's Model dropdown and the picker offer the same models.
func TestPresetsMatchTheManifestChoices(t *testing.T) {
	manifest, err := os.ReadFile("../plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	choice := regexp.MustCompile(`\{ value = "([^"]+)", label = "([^"]+)" \}`)
	var ids []string
	for _, match := range choice.FindAllStringSubmatch(string(manifest), -1) {
		if match[1] != "custom" {
			ids = append(ids, match[1])
		}
	}
	var presets []string
	for _, preset := range presetModels {
		presets = append(presets, preset.id)
	}
	assertEqual(t, strings.Join(presets, ","), strings.Join(ids, ","))
	if !strings.Contains(string(manifest), `id = "openrouter-ghost.pick_model"`) {
		t.Error("plugin.toml should declare the pick_model command")
	}
}
