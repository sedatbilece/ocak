// Package config loads, validates and saves ocak's TOML configuration.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Side selects which backend family is active.
type Side string

const (
	SideLocal Side = "local"
	SideCloud Side = "cloud"
)

// Mode selects the agent behaviour.
type Mode string

const (
	ModeBuild Mode = "build"
	ModePlan  Mode = "plan"
	// ModeBypass is build mode without permission questions. Explicit deny
	// rules (bash_deny, outside_workdir = deny, a tool set to deny) still apply.
	ModeBypass Mode = "bypass"
)

// Tool modes for local.tool_mode.
const (
	ToolModeAuto   = "auto"
	ToolModeNative = "native"
	ToolModeText   = "text"
)

// Permission is the policy for a tool or action.
type Permission string

const (
	PermAsk   Permission = "ask"
	PermAllow Permission = "allow"
	PermDeny  Permission = "deny"
)

// Config is the full on-disk configuration.
type Config struct {
	General     General                 `toml:"general"`
	Local       Local                   `toml:"local"`
	Cloud       Cloud                   `toml:"cloud"`
	Permissions Permissions             `toml:"permissions"`
	UI          UI                      `toml:"ui"`
	Models      map[string]ModelProfile `toml:"models,omitempty"`
}

// Themes are the built-in color themes (the palettes live in internal/tui).
var Themes = []string{"ocak", "ember", "ocean", "forest", "nord", "gruvbox", "mono", "contrast"}

// Borders are the box styles of the input and dialogs.
var Borders = []string{"rounded", "normal", "thick", "double"}

// UI holds appearance settings (/preferences → Appearance).
type UI struct {
	// Theme is one of Themes.
	Theme string `toml:"theme"`
	// Background is "terminal" (leave the terminal's own), "theme" (the
	// theme's background) or a color (#RRGGBB).
	Background string `toml:"background"`
	// Colors override single theme colors; empty keeps the theme's.
	Colors UIColors `toml:"colors"`
	Border string   `toml:"border"`
	// InputLines is the height of the input box.
	InputLines int `toml:"input_lines"`
	// ToolLines is how many last lines of a finished command are shown
	// collapsed; DiffLines how many diff lines of a file change.
	ToolLines int `toml:"tool_lines"`
	DiffLines int `toml:"diff_lines"`
	// ScrollLines is how far one mouse wheel step scrolls.
	ScrollLines int `toml:"scroll_lines"`
	// Mouse captures the mouse for wheel scrolling; off leaves plain text
	// selection to the terminal.
	Mouse bool `toml:"mouse"`
}

// UIColors are per-color overrides of the theme (#RRGGBB, #RGB or 0-255).
type UIColors struct {
	Accent string `toml:"accent"`
	Text   string `toml:"text"`
	Muted  string `toml:"muted"`
	Border string `toml:"border"`
	OK     string `toml:"ok"`
	Warn   string `toml:"warn"`
	Danger string `toml:"danger"`
	Local  string `toml:"local"`
	Cloud  string `toml:"cloud"`
	Bar    string `toml:"bar"`
}

// ValidColor reports whether s is a color the UI understands: empty, #RGB,
// #RRGGBB or an ANSI number 0-255.
func ValidColor(s string) bool {
	if s == "" {
		return true
	}
	if strings.HasPrefix(s, "#") {
		h := s[1:]
		if len(h) != 3 && len(h) != 6 {
			return false
		}
		for _, r := range h {
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
		return true
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
		n = n*10 + int(r-'0')
		if n > 255 {
			return false
		}
	}
	return true
}

// General holds side-independent settings.
type General struct {
	Side     Side   `toml:"side"`
	Mode     Mode   `toml:"mode"`
	Language string `toml:"language"`
	// CheckAfterEdit runs a quick check (go vet, python/node syntax, JSON)
	// after edit, multiedit and write and reports problems to the model.
	CheckAfterEdit bool `toml:"check_after_edit"`
	// PDFBrowser is the Edge/Chrome/Chromium executable the pdf tool prints
	// with. Empty means find one (Edge ships with Windows).
	PDFBrowser string `toml:"pdf_browser"`
	// Provider forces a provider implementation regardless of side.
	// Empty means "use the side's real provider"; "fake" uses the built-in demo provider.
	Provider string `toml:"provider,omitempty"`
}

// Local holds Ollama settings.
type Local struct {
	Host            string   `toml:"host"`
	Model           string   `toml:"model"`
	NumCtx          int      `toml:"num_ctx"`
	NumPredict      int      `toml:"num_predict"`
	Think           bool     `toml:"think"`
	KeepAlive       string   `toml:"keep_alive"`
	ToolOutputLimit int      `toml:"tool_output_limit"`
	CompactAt       float64  `toml:"compact_at"`
	GPUMonitor      string   `toml:"gpu_monitor"`
	Tools           []string `toml:"tools"`
	// ToolMode is how tools reach the model: "native" uses Ollama's tool
	// calling, "text" describes tools in the prompt and ocak parses the calls,
	// "auto" is native for models with tool support and text otherwise.
	ToolMode string `toml:"tool_mode"`
}

// Cloud holds OpenRouter settings. The API key is never stored here.
type Cloud struct {
	Provider       string   `toml:"provider"`
	Model          string   `toml:"model"`
	MaxTokens      int      `toml:"max_tokens"`
	Reasoning      string   `toml:"reasoning"`
	MaxSessionUSD  float64  `toml:"max_session_usd"`
	FallbackModels []string `toml:"fallback_models"`
	// FavoriteModels are starred in the cloud /model picker (Ctrl+F) and
	// listed first.
	FavoriteModels []string `toml:"favorite_models"`
	Tools          []string `toml:"tools"`
}

// Permissions holds tool permission policies.
type Permissions struct {
	Bash           Permission `toml:"bash"`
	Write          Permission `toml:"write"`
	Edit           Permission `toml:"edit"`
	OutsideWorkdir Permission `toml:"outside_workdir"`
	BashDeny       []string   `toml:"bash_deny"`
	// BashReadOnly runs read-only commands (Get-ChildItem, git status …)
	// without asking when bash is "ask" and they stay in the working directory.
	BashReadOnly bool `toml:"bash_read_only"`
}

// ModelProfile overrides settings for one model. Zero values mean "inherit".
type ModelProfile struct {
	NumCtx      int      `toml:"num_ctx,omitempty"`
	NumPredict  int      `toml:"num_predict,omitempty"`
	Temperature *float64 `toml:"temperature,omitempty"`
	Think       *bool    `toml:"think,omitempty"`
	// ToolMode overrides local.tool_mode for this model (see docs/KARARLAR.md:
	// qwen3 8B works best with "text", qwen35-coder only with "native").
	ToolMode string `toml:"tool_mode,omitempty"`
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		General: General{
			Side:           SideLocal,
			Mode:           ModeBuild,
			Language:       "en",
			CheckAfterEdit: true,
		},
		Local: Local{
			Host:            "http://127.0.0.1:11434",
			Model:           "",
			NumCtx:          16384,
			NumPredict:      2048,
			Think:           false,
			KeepAlive:       "30m",
			ToolOutputLimit: 2000,
			CompactAt:       0.75,
			GPUMonitor:      "nvidia-smi",
			Tools:           []string{"read", "write", "edit", "bash", "grep", "glob", "ls", "symbols", "todo", "multiedit"},
			// auto = native for models with tool support. Which mode works best
			// depends on the model; set it per model in [models."<name>"].
			ToolMode: ToolModeAuto,
		},
		Cloud: Cloud{
			Provider:      "openrouter",
			Model:         "",
			MaxTokens:     8192,
			Reasoning:     "medium",
			MaxSessionUSD: 2.00,
			Tools:         []string{"read", "write", "edit", "bash", "grep", "glob", "ls", "symbols", "webfetch", "todo", "multiedit"},
		},
		Permissions: Permissions{
			Bash:           PermAsk,
			Write:          PermAsk,
			Edit:           PermAsk,
			OutsideWorkdir: PermDeny,
			BashReadOnly:   true,
		},
		UI: UI{
			Theme:       "ocak",
			Background:  "terminal",
			Border:      "rounded",
			InputLines:  3,
			ToolLines:   4,
			DiffLines:   20,
			ScrollLines: 3,
			Mouse:       true,
		},
		Models: map[string]ModelProfile{},
	}
}

// DefaultPath returns the per-user config file location
// (%APPDATA%\ocak\config.toml on Windows, ~/.config/ocak/config.toml on Linux).
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config dir: %w", err)
	}
	return filepath.Join(dir, "ocak", "config.toml"), nil
}

// Load reads the config at path, layered over defaults. A missing file is not
// an error: defaults are returned and exists reports false.
func Load(path string) (cfg Config, exists bool, err error) {
	cfg = Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, false, nil
	}
	if err != nil {
		return cfg, false, fmt.Errorf("read config: %w", err)
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return cfg, true, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.Models == nil {
		cfg.Models = map[string]ModelProfile{}
	}
	if err := cfg.Validate(); err != nil {
		return cfg, true, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return cfg, true, nil
}

// Save writes cfg to path atomically, creating the directory if needed.
func Save(path string, cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := toml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

// Validate checks value ranges and enums. It returns all problems at once.
func (c Config) Validate() error {
	var errs []string
	add := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	switch c.General.Side {
	case SideLocal, SideCloud:
	default:
		add("general.side must be %q or %q, got %q", SideLocal, SideCloud, c.General.Side)
	}
	switch c.General.Mode {
	case ModeBuild, ModePlan, ModeBypass:
	default:
		add("general.mode must be %q, %q or %q, got %q", ModeBuild, ModePlan, ModeBypass, c.General.Mode)
	}
	switch c.General.Provider {
	case "", "fake":
	default:
		add("general.provider must be empty or \"fake\", got %q", c.General.Provider)
	}

	if !strings.HasPrefix(c.Local.Host, "http://") && !strings.HasPrefix(c.Local.Host, "https://") {
		add("local.host must start with http:// or https://, got %q", c.Local.Host)
	}
	if c.Local.NumCtx < 2048 || c.Local.NumCtx > 1<<20 {
		add("local.num_ctx must be between 2048 and 1048576, got %d", c.Local.NumCtx)
	}
	if c.Local.NumPredict < 1 || c.Local.NumPredict >= c.Local.NumCtx {
		add("local.num_predict must be >= 1 and < num_ctx, got %d", c.Local.NumPredict)
	}
	if c.Local.CompactAt <= 0.1 || c.Local.CompactAt >= 1 {
		add("local.compact_at must be between 0.1 and 1, got %.2f", c.Local.CompactAt)
	}
	if !validToolMode(c.Local.ToolMode) {
		add("local.tool_mode must be auto, native or text, got %q", c.Local.ToolMode)
	}
	for name, p := range c.Models {
		if p.ToolMode != "" && !validToolMode(p.ToolMode) {
			add("models.%q.tool_mode must be auto, native or text, got %q", name, p.ToolMode)
		}
	}
	switch c.Local.GPUMonitor {
	case "nvidia-smi", "nvml", "off":
	default:
		add("local.gpu_monitor must be nvidia-smi, nvml or off, got %q", c.Local.GPUMonitor)
	}

	if c.Cloud.MaxTokens < 1 {
		add("cloud.max_tokens must be >= 1, got %d", c.Cloud.MaxTokens)
	}
	if c.Cloud.MaxSessionUSD < 0 {
		add("cloud.max_session_usd must be >= 0, got %.2f", c.Cloud.MaxSessionUSD)
	}

	for name, p := range map[string]Permission{
		"bash": c.Permissions.Bash, "write": c.Permissions.Write,
		"edit": c.Permissions.Edit, "outside_workdir": c.Permissions.OutsideWorkdir,
	} {
		switch p {
		case PermAsk, PermAllow, PermDeny:
		default:
			add("permissions.%s must be ask, allow or deny, got %q", name, p)
		}
	}

	if !contains(Themes, c.UI.Theme) {
		add("ui.theme must be one of %s, got %q", strings.Join(Themes, ", "), c.UI.Theme)
	}
	if !contains(Borders, c.UI.Border) {
		add("ui.border must be one of %s, got %q", strings.Join(Borders, ", "), c.UI.Border)
	}
	if b := c.UI.Background; b != "terminal" && b != "theme" && (!strings.HasPrefix(b, "#") || !ValidColor(b)) {
		add("ui.background must be terminal, theme or a #RRGGBB color, got %q", b)
	}
	for name, v := range map[string]string{
		"accent": c.UI.Colors.Accent, "text": c.UI.Colors.Text, "muted": c.UI.Colors.Muted,
		"border": c.UI.Colors.Border, "ok": c.UI.Colors.OK, "warn": c.UI.Colors.Warn,
		"danger": c.UI.Colors.Danger, "local": c.UI.Colors.Local, "cloud": c.UI.Colors.Cloud, "bar": c.UI.Colors.Bar,
	} {
		if !ValidColor(v) {
			add("ui.colors.%s must be #RRGGBB, #RGB or 0-255, got %q", name, v)
		}
	}
	for _, r := range []struct {
		key       string
		v, lo, hi int
	}{
		{"input_lines", c.UI.InputLines, 1, 12},
		{"tool_lines", c.UI.ToolLines, 0, 50},
		{"diff_lines", c.UI.DiffLines, 0, 400},
		{"scroll_lines", c.UI.ScrollLines, 1, 30},
	} {
		if r.v < r.lo || r.v > r.hi {
			add("ui.%s must be between %d and %d, got %d", r.key, r.lo, r.hi, r.v)
		}
	}

	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// ActiveModel returns the model name configured for the current side.
func (c Config) ActiveModel() string {
	if c.General.Side == SideCloud {
		return c.Cloud.Model
	}
	return c.Local.Model
}

// LocalParams are the per-request Ollama settings after applying the model profile.
type LocalParams struct {
	NumCtx      int
	NumPredict  int
	Think       bool
	Temperature *float64 // nil: model default
	KeepAlive   string
	ToolMode    string // auto | native | text
}

func validToolMode(m string) bool {
	return m == ToolModeAuto || m == ToolModeNative || m == ToolModeText
}

// LocalRequestParams returns the settings to send with every request for the
// active local model: [local] values overridden by [models."<name>"].
func (c Config) LocalRequestParams() LocalParams {
	lp := LocalParams{
		NumCtx:     c.Local.NumCtx,
		NumPredict: c.Local.NumPredict,
		Think:      c.Local.Think,
		KeepAlive:  c.Local.KeepAlive,
		ToolMode:   c.Local.ToolMode,
	}
	if p, ok := c.Models[c.Local.Model]; ok {
		if p.ToolMode != "" {
			lp.ToolMode = p.ToolMode
		}
		if p.NumCtx > 0 {
			lp.NumCtx = p.NumCtx
		}
		if p.NumPredict > 0 {
			lp.NumPredict = p.NumPredict
		}
		if p.Think != nil {
			lp.Think = *p.Think
		}
		lp.Temperature = p.Temperature
	}
	return lp
}

// ContextLimit returns the context window the harness should budget for on the
// current side, applying any per-model profile. Cloud returns 0 (unknown until
// the model catalogue is fetched).
func (c Config) ContextLimit() int {
	if c.General.Side == SideCloud {
		return 0
	}
	return c.LocalRequestParams().NumCtx
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
