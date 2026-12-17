package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestPickerListsThePresetsThenCustom(t *testing.T) {
	items := modelPickItems("mistralai/codestral-2508", nil)
	assertEqual(t, len(items), len(presetModels)+1)
	for i, preset := range presetModels {
		assertEqual(t, items[i]["value"].(string), preset.id)
		assertEqual(t, items[i]["label"].(string), preset.label)
	}
	last := items[len(items)-1]
	assertEqual(t, last["value"].(string), pickCustom)
}

func TestPickerMarksTheModelInUse(t *testing.T) {
	items := modelPickItems("mistralai/codestral-2508", nil)
	for _, item := range items {
		inUse := strings.Contains(item["detail"].(string), "in use")
		assertEqual(t, inUse, item["value"] == "mistralai/codestral-2508")
	}
}

func TestPickerShowsACustomModelInUseOnTheCustomRow(t *testing.T) {
	items := modelPickItems("anthropic/claude-sonnet-5.5", nil)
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

// Without a command, a left click opens the item's status menu: the models.
func TestStatusClickOpensTheModelMenu(t *testing.T) {
	item := statusItem(statusState{model: "m/x"})
	if _, hasCommand := item["command"]; hasCommand {
		t.Errorf("the model item must have no command, so a click opens its menu: %v", item)
	}
	if !strings.Contains(item["tooltip"].(string), "Click to choose") {
		t.Errorf("tooltip should say a click chooses the model, got %q", item["tooltip"])
	}
}

func TestEachPresetHasItsOwnCommand(t *testing.T) {
	assertEqual(t, presetCommandID("qwen/qwen3-coder-30b-a3b-instruct"), "openrouter-ghost.use.qwen_qwen3_coder_30b_a3b_instruct")
	seen := map[string]bool{}
	for _, preset := range presetModels {
		id := presetCommandID(preset.id)
		if seen[id] {
			t.Errorf("two presets share the command %s", id)
		}
		seen[id] = true
		model, found := presetForCommand(id)
		assertEqual(t, found, true)
		assertEqual(t, model, preset.id)
	}
	if _, found := presetForCommand("openrouter-ghost.use.nope"); found {
		t.Error("an unknown command is not a preset")
	}
}

// The status menu lists every preset, the picker and the on/off toggle.
func TestManifestStatusMenuHasEveryModel(t *testing.T) {
	manifest, err := os.ReadFile("../plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(manifest)
	wanted := []string{"openrouter-ghost.pick_model", "openrouter-ghost.toggle_suggestions"}
	for _, preset := range presetModels {
		wanted = append(wanted, presetCommandID(preset.id))
	}
	for _, id := range wanted {
		if !strings.Contains(text, `id = "`+id+`"`) {
			t.Errorf("plugin.toml should declare the command %s", id)
		}
		if !strings.Contains(text, "place = \"status\"\ncommand = \""+id+"\"") {
			t.Errorf("plugin.toml should put %s in the status menu", id)
		}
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

// The status bar is shared: a preset shows its short name, any other id is
// cut so a narrow window still has room.
func TestStatusTextIsShort(t *testing.T) {
	assertEqual(t, statusText("qwen/qwen3-coder-30b-a3b-instruct"), "Qwen3 Coder 30B")
	assertEqual(t, statusText("mistralai/codestral-2508"), "Codestral")
	assertEqual(t, statusText("openai/gpt-4o:free"), "gpt-4o:free")
	long := statusText("someone/an-extremely-long-model-name-that-goes-on-and-on")
	if n := len([]rune(long)); n > maxStatusRunes || !strings.HasSuffix(long, "…") {
		t.Errorf("long ids should be cut to %d runes with …, got %q (%d)", maxStatusRunes, long, n)
	}
	for _, preset := range presetModels {
		if n := len([]rune(preset.name)); n > maxStatusRunes {
			t.Errorf("%s: name %q is longer than %d", preset.id, preset.name, maxStatusRunes)
		}
	}
}

// Each preset is in the menu twice: "✓ name" while it's in use, "name" otherwise.
func TestManifestMenuMarksTheModelInUse(t *testing.T) {
	manifest, err := os.ReadFile("../plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(manifest)
	if !strings.Contains(text, "[[contexts]]\nid = \"model\"") {
		t.Error("plugin.toml should declare the model context key")
	}
	for _, preset := range presetModels {
		command := presetCommandID(preset.id)
		inUse := "command = \"" + command + "\"\ntitle = \"✓ " + preset.name + "\""
		other := "command = \"" + command + "\"\ntitle = \"" + preset.name + "\""
		if !strings.Contains(text, inUse) || !strings.Contains(text, other) {
			t.Errorf("menu entries for %s missing (want %q and %q)", preset.id, "✓ "+preset.name, preset.name)
		}
		if !strings.Contains(text, "openrouter-ghost.model == '"+preset.id+"'") || !strings.Contains(text, "openrouter-ghost.model != '"+preset.id+"'") {
			t.Errorf("menu entries for %s should depend on openrouter-ghost.model", preset.id)
		}
	}
}
