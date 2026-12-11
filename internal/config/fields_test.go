package config

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// tomlKeys returns every leaf key of the config as written to disk.
func tomlKeys(t *testing.T, c Config) []string {
	t.Helper()
	data, err := toml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := toml.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	var out []string
	var walk func(prefix string, v map[string]any)
	walk = func(prefix string, v map[string]any) {
		for k, x := range v {
			if sub, ok := x.(map[string]any); ok {
				walk(prefix+k+".", sub)
				continue
			}
			out = append(out, prefix+k)
		}
	}
	for sec, v := range m {
		if sec == "models" {
			continue
		}
		walk(sec+".", v.(map[string]any))
	}
	return out
}

// The stage 5 criterion: every config field can be changed from the terminal.
func TestEveryConfigFieldIsEditable(t *testing.T) {
	for _, k := range tomlKeys(t, Default()) {
		if _, ok := FieldByKey(k); !ok {
			t.Errorf("config key %s has no settings field", k)
		}
	}
	for _, n := range profileFieldNames {
		if _, ok := FieldByKey("models.qwen35-coder:latest." + n); !ok {
			t.Errorf("profile field %s missing", n)
		}
	}
	seen := map[string]bool{}
	for _, f := range Fields() {
		if seen[f.Key] {
			t.Errorf("duplicate field %s", f.Key)
		}
		seen[f.Key] = true
		found := false
		for _, tab := range Tabs {
			found = found || tab == f.Tab
		}
		if !found {
			t.Errorf("%s is on unknown tab %q", f.Key, f.Tab)
		}
	}
}

func TestSetParsesAndValidates(t *testing.T) {
	c := Default()
	set := func(key, v string) error {
		f, ok := FieldByKey(key)
		if !ok {
			t.Fatalf("no field %s", key)
		}
		return f.Set(&c, v)
	}
	if err := set("local.num_ctx", "24K"); err != nil || c.Local.NumCtx != 24576 {
		t.Errorf("num_ctx = %d, %v", c.Local.NumCtx, err)
	}
	if err := set("local.compact_at", "80%"); err != nil || c.Local.CompactAt != 0.8 {
		t.Errorf("compact_at = %v, %v", c.Local.CompactAt, err)
	}
	if err := set("local.think", "on"); err != nil || !c.Local.Think {
		t.Errorf("think = %v, %v", c.Local.Think, err)
	}
	if err := set("permissions.bash", "ALLOW"); err != nil || c.Permissions.Bash != PermAllow {
		t.Errorf("bash = %v, %v", c.Permissions.Bash, err)
	}
	if err := set("local.tools", "read, grep ,glob"); err != nil || !reflect.DeepEqual(c.Local.Tools, []string{"read", "grep", "glob"}) {
		t.Errorf("tools = %v, %v", c.Local.Tools, err)
	}

	// Rejected values leave the config unchanged.
	before := c
	for key, bad := range map[string]string{
		"local.num_ctx":     "lots",
		"local.num_predict": "30000", // must stay below num_ctx (24K)
		"permissions.edit":  "maybe",
		"local.host":        "localhost:11434", // needs http://
		"local.gpu_monitor": "amd",
		"general.side":      "moon",
	} {
		if err := set(key, bad); err == nil {
			t.Errorf("%s=%q accepted", key, bad)
		}
	}
	if !reflect.DeepEqual(before, c) {
		t.Error("a rejected value changed the config")
	}
}

func TestProfileFields(t *testing.T) {
	c := Default()
	f, ok := FieldByKey("models.qwen35-coder:latest.num_ctx")
	if !ok {
		t.Fatal("no profile field")
	}
	if err := f.Set(&c, "48K"); err != nil || c.Models["qwen35-coder:latest"].NumCtx != 49152 {
		t.Fatalf("profile num_ctx = %+v, %v", c.Models["qwen35-coder:latest"], err)
	}
	tm, _ := FieldByKey("models.qwen35-coder:latest.temperature")
	if err := tm.Set(&c, "0.6"); err != nil || *c.Models["qwen35-coder:latest"].Temperature != 0.6 {
		t.Errorf("temperature: %v", err)
	}
	if err := tm.Set(&c, "3"); err == nil {
		t.Error("temperature 3 accepted")
	}
	if err := tm.Set(&c, ""); err != nil || c.Models["qwen35-coder:latest"].Temperature != nil {
		t.Error("empty value should clear the override")
	}
	mode, _ := FieldByKey(`models."huihui_ai/qwen3-abliterated:8b".tool_mode`)
	if err := mode.Set(&c, "text"); err != nil || c.Models["huihui_ai/qwen3-abliterated:8b"].ToolMode != "text" {
		t.Errorf("quoted model name: %+v %v", c.Models, err)
	}
	if _, ok := FieldByKey("models.x.colour"); ok {
		t.Error("unknown profile field accepted")
	}
}

func TestSaveKeysWritesOnlyThoseKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	disk := Default()
	disk.Local.Model = "on-disk"
	if err := Save(path, disk); err != nil {
		t.Fatal(err)
	}
	run := Default()
	run.General.Side = SideCloud // a -side override: must not be written
	run.Local.NumCtx = 8192
	run.Local.Model = "session-only"
	f, _ := FieldByKey("models.m.tool_mode")
	f.Set(&run, "text")

	if err := SaveKeys(path, run, []string{"local.num_ctx", "models.m.tool_mode"}); err != nil {
		t.Fatal(err)
	}
	got, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Local.NumCtx != 8192 || got.Models["m"].ToolMode != "text" {
		t.Errorf("saved = %+v", got.Local)
	}
	if got.General.Side != SideLocal || got.Local.Model != "on-disk" {
		t.Errorf("unrelated values written: side=%s model=%s", got.General.Side, got.Local.Model)
	}
	if err := SaveKeys(path, run, []string{"nope"}); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Errorf("unknown key: %v", err)
	}
}
