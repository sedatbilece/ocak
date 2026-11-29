package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	cfg, exists, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("exists = true for missing file")
	}
	if cfg.Local.NumCtx != Default().Local.NumCtx {
		t.Fatalf("num_ctx = %d, want default", cfg.Local.NumCtx)
	}
}

func TestLoadOverlaysDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	data := `
[general]
side = "cloud"

[local]
num_ctx = 24576

[models."qwen3:8b"]
num_ctx = 12288
`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, exists, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("exists = false")
	}
	if cfg.General.Side != SideCloud {
		t.Errorf("side = %q", cfg.General.Side)
	}
	if cfg.Local.NumCtx != 24576 {
		t.Errorf("num_ctx = %d", cfg.Local.NumCtx)
	}
	// Unset keys keep defaults.
	if cfg.Local.Host != Default().Local.Host {
		t.Errorf("host = %q, want default", cfg.Local.Host)
	}
	if cfg.General.Mode != ModeBuild {
		t.Errorf("mode = %q, want build", cfg.General.Mode)
	}
	if cfg.Models["qwen3:8b"].NumCtx != 12288 {
		t.Errorf("model profile not loaded: %+v", cfg.Models)
	}
}

func TestLoadRejectsInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	data := "[general]\nside = \"moon\"\n[local]\nnum_ctx = 100\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"general.side", "local.num_ctx"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	cfg := Default()
	cfg.Local.Model = "huihui_ai/qwen3-abliterated:8b"
	think := true
	cfg.Models[cfg.Local.Model] = ModelProfile{NumCtx: 16384, Think: &think}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Local.Model != cfg.Local.Model {
		t.Errorf("model = %q", got.Local.Model)
	}
	p := got.Models[cfg.Local.Model]
	if p.Think == nil || !*p.Think {
		t.Errorf("profile think not round-tripped: %+v", p)
	}
}

func TestContextLimitUsesProfile(t *testing.T) {
	cfg := Default()
	cfg.Local.Model = "m"
	if cfg.ContextLimit() != cfg.Local.NumCtx {
		t.Fatal("expected side default")
	}
	cfg.Models["m"] = ModelProfile{NumCtx: 8192}
	if cfg.ContextLimit() != 8192 {
		t.Fatalf("got %d, want profile 8192", cfg.ContextLimit())
	}
	cfg.General.Side = SideCloud
	if cfg.ContextLimit() != 0 {
		t.Fatal("cloud should be unknown (0)")
	}
}

func TestLocalRequestParamsProfileOverrides(t *testing.T) {
	c := Default()
	c.Local.Model = "m:8b"
	lp := c.LocalRequestParams()
	if lp.NumCtx != 16384 || lp.NumPredict != 2048 || lp.Think || lp.Temperature != nil || lp.KeepAlive != "30m" {
		t.Fatalf("defaults = %+v", lp)
	}
	temp, think := 0.6, true
	c.Models["m:8b"] = ModelProfile{NumCtx: 8192, NumPredict: 1024, Temperature: &temp, Think: &think}
	lp = c.LocalRequestParams()
	if lp.NumCtx != 8192 || lp.NumPredict != 1024 || !lp.Think || *lp.Temperature != 0.6 {
		t.Fatalf("profile = %+v", lp)
	}
	if c.ContextLimit() != 8192 {
		t.Errorf("ContextLimit = %d", c.ContextLimit())
	}
}

func TestToolModePerModel(t *testing.T) {
	c := Default()
	c.Local.Model = "qwen3:8b"
	if got := c.LocalRequestParams().ToolMode; got != ToolModeAuto {
		t.Fatalf("default tool mode = %q", got)
	}
	c.Models["qwen3:8b"] = ModelProfile{ToolMode: ToolModeText}
	if got := c.LocalRequestParams().ToolMode; got != ToolModeText {
		t.Errorf("profile tool mode = %q", got)
	}
	c.Models["bad"] = ModelProfile{ToolMode: "xml"}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), `models."bad".tool_mode`) {
		t.Errorf("validate = %v", err)
	}
}
