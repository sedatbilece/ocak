package config

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Every editable setting is described once here. /settings, /set and /get
// all read this table, so a field cannot be editable in one place and
// missing in another (PLAN.md 8).

// FieldKind says how a value is edited.
type FieldKind int

const (
	KindString FieldKind = iota
	KindInt
	KindFloat
	KindBool
	KindEnum
	KindList // comma-separated strings
)

// Field is one editable setting.
type Field struct {
	Key   string // dotted key, as in the TOML file: "local.num_ctx"
	Tab   string
	Label string
	Help  string
	Kind  FieldKind
	// Options are the allowed values of an enum.
	Options []string
	// Steps are suggested values for ←/→ on numbers.
	Steps []float64
	// StartupOnly fields are defaults for the next start; changing them
	// does not change the running session (side and mode switch with keys).
	StartupOnly bool
	// Color fields show a swatch of their value in /preferences.
	Color bool

	get func(Config) string
	set func(*Config, string) error
}

// Get returns the field's value as text.
func (f Field) Get(c Config) string { return f.get(c) }

// Set parses and stores a value. The whole config is validated afterwards,
// so cross-field rules (num_predict < num_ctx) are checked too.
func (f Field) Set(c *Config, value string) error {
	value = strings.TrimSpace(value)
	if f.Kind == KindEnum && !(f.Color && strings.HasPrefix(value, "#")) { // ui.background also takes a color
		ok := false
		for _, o := range f.Options {
			if strings.EqualFold(o, value) {
				value, ok = o, true
			}
		}
		if !ok {
			return fmt.Errorf("%s must be one of %s", f.Key, strings.Join(f.Options, ", "))
		}
	}
	next := *c
	next.Models = c.Models
	if err := f.set(&next, value); err != nil {
		return fmt.Errorf("%s: %w", f.Key, err)
	}
	if err := next.Validate(); err != nil {
		return err
	}
	*c = next
	return nil
}

// Tabs are the /preferences tabs, in order. "Models" lists model profiles
// (keys models.<name>.<field>).
var Tabs = []string{"Appearance", "General", "Local", "Cloud", "Models", "Tools", "Permissions"}

// SaveKeys writes the given keys' values from cfg into the config file at
// path, leaving every other setting as it is on disk (runtime overrides such
// as -side are not written). A missing file is created from defaults.
func SaveKeys(path string, cfg Config, keys []string) error {
	if path == "" || len(keys) == 0 {
		return nil
	}
	disk, _, err := Load(path)
	if err != nil {
		return err
	}
	for _, k := range keys {
		f, ok := FieldByKey(k)
		if !ok {
			return fmt.Errorf("unknown setting %q", k)
		}
		if err := f.Set(&disk, f.Get(cfg)); err != nil {
			return err
		}
	}
	return Save(path, disk)
}

func parseInt(s string) (int, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), "_", "")
	if strings.HasSuffix(strings.ToUpper(s), "K") { // 16K → 16384
		n, err := strconv.Atoi(s[:len(s)-1])
		return n * 1024, err
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a whole number", s)
	}
	return n, nil
}

func parseFloat(s string) (float64, error) {
	s = strings.TrimSpace(s)
	pct := strings.HasSuffix(s, "%")
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number", s)
	}
	if pct {
		v /= 100
	}
	return v, nil
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "on", "yes", "1":
		return true, nil
	case "false", "off", "no", "0":
		return false, nil
	}
	return false, fmt.Errorf("%q is not on/off", s)
}

func parseList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func fmtFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func strField(tab, key, label, help string, ptr func(*Config) *string) Field {
	return Field{Key: key, Tab: tab, Label: label, Help: help, Kind: KindString,
		get: func(c Config) string { return *ptr(&c) },
		set: func(c *Config, v string) error { *ptr(c) = v; return nil }}
}

func enumField(tab, key, label, help string, opts []string, ptr func(*Config) *string) Field {
	f := strField(tab, key, label, help, ptr)
	f.Kind, f.Options = KindEnum, opts
	return f
}

func intField(tab, key, label, help string, steps []float64, ptr func(*Config) *int) Field {
	return Field{Key: key, Tab: tab, Label: label, Help: help, Kind: KindInt, Steps: steps,
		get: func(c Config) string { return strconv.Itoa(*ptr(&c)) },
		set: func(c *Config, v string) error {
			n, err := parseInt(v)
			if err == nil {
				*ptr(c) = n
			}
			return err
		}}
}

func floatField(tab, key, label, help string, steps []float64, ptr func(*Config) *float64) Field {
	return Field{Key: key, Tab: tab, Label: label, Help: help, Kind: KindFloat, Steps: steps,
		get: func(c Config) string { return fmtFloat(*ptr(&c)) },
		set: func(c *Config, v string) error {
			n, err := parseFloat(v)
			if err == nil {
				*ptr(c) = n
			}
			return err
		}}
}

func boolField(tab, key, label, help string, ptr func(*Config) *bool) Field {
	return Field{Key: key, Tab: tab, Label: label, Help: help, Kind: KindBool,
		get: func(c Config) string {
			if *ptr(&c) {
				return "on"
			}
			return "off"
		},
		set: func(c *Config, v string) error {
			b, err := parseBool(v)
			if err == nil {
				*ptr(c) = b
			}
			return err
		}}
}

func listField(tab, key, label, help string, ptr func(*Config) *[]string) Field {
	return Field{Key: key, Tab: tab, Label: label, Help: help, Kind: KindList,
		get: func(c Config) string { return strings.Join(*ptr(&c), ", ") },
		set: func(c *Config, v string) error { *ptr(c) = parseList(v); return nil }}
}

func permField(key, label, help string, ptr func(*Config) *Permission) Field {
	return Field{Key: key, Tab: "Permissions", Label: label, Help: help, Kind: KindEnum,
		Options: []string{string(PermAsk), string(PermAllow), string(PermDeny)},
		get:     func(c Config) string { return string(*ptr(&c)) },
		set:     func(c *Config, v string) error { *ptr(c) = Permission(v); return nil }}
}

var (
	ctxSteps     = floats(ContextSteps)
	predictSteps = []float64{512, 1024, 2048, 4096, 8192, 16384}
)

// ContextSteps are the num_ctx values offered by ←/→ in /settings and the
// /model panel: 4K steps up to 24K, 8K steps up to 64K, then wider. Model
// limits (and the current value) are added where they are used.
var ContextSteps = []int{4096, 8192, 12288, 16384, 20480, 24576, 32768, 40960, 49152, 57344, 65536,
	81920, 98304, 131072, 196608, 262144}

func floats(v []int) []float64 {
	out := make([]float64, len(v))
	for i, n := range v {
		out[i] = float64(n)
	}
	return out
}

// Fields lists every editable setting, grouped by tab.
func Fields() []Field {
	sideField := enumField("General", "general.side", "Default side", "side at startup; Shift+Tab switches now",
		[]string{string(SideLocal), string(SideCloud)}, func(c *Config) *string { return (*string)(&c.General.Side) })
	sideField.StartupOnly = true
	modeField := enumField("General", "general.mode", "Default mode", "mode at startup; Tab switches now",
		[]string{string(ModeBuild), string(ModePlan), string(ModeBypass)}, func(c *Config) *string { return (*string)(&c.General.Mode) })
	modeField.StartupOnly = true
	providerField := enumField("General", "general.provider", "Provider", "empty: real providers · fake: demo, no model",
		[]string{"", "fake"}, func(c *Config) *string { return &c.General.Provider })
	providerField.StartupOnly = true

	return append(uiFields(), []Field{
		sideField,
		modeField,
		enumField("General", "general.language", "Language", "language of ocak's own texts (tr arrives later)",
			[]string{"en", "tr"}, func(c *Config) *string { return &c.General.Language }),
		providerField,

		strField("Local", "local.host", "Ollama address", "checked when changed",
			func(c *Config) *string { return &c.Local.Host }),
		strField("Local", "local.model", "Model", "/model picks from the installed ones",
			func(c *Config) *string { return &c.Local.Model }),
		intField("Local", "local.num_ctx", "Context (num_ctx)", "default; a model profile overrides it",
			ctxSteps, func(c *Config) *int { return &c.Local.NumCtx }),
		intField("Local", "local.num_predict", "Output limit", "num_predict: max tokens per reply",
			predictSteps, func(c *Config) *int { return &c.Local.NumPredict }),
		boolField("Local", "local.think", "Thinking", "for models that support it",
			func(c *Config) *bool { return &c.Local.Think }),
		strField("Local", "local.keep_alive", "keep_alive", "how long Ollama keeps the model loaded: 30m, 1h, 0",
			func(c *Config) *string { return &c.Local.KeepAlive }),
		intField("Local", "local.tool_output_limit", "Tool output limit", "tokens per tool result",
			[]float64{500, 1000, 2000, 4000, 8000}, func(c *Config) *int { return &c.Local.ToolOutputLimit }),
		floatField("Local", "local.compact_at", "Compact at", "share of num_ctx where compaction starts",
			[]float64{0.5, 0.6, 0.7, 0.75, 0.8, 0.85, 0.9}, func(c *Config) *float64 { return &c.Local.CompactAt }),
		enumField("Local", "local.tool_mode", "Tool calls", "auto: native if the model supports tools",
			[]string{ToolModeAuto, ToolModeNative, ToolModeText}, func(c *Config) *string { return &c.Local.ToolMode }),
		enumField("Local", "local.gpu_monitor", "GPU monitor", "applies at next start; nvml uses nvidia-smi for now",
			[]string{"nvidia-smi", "nvml", "off"}, func(c *Config) *string { return &c.Local.GPUMonitor }),

		enumField("Cloud", "cloud.provider", "Provider", "only OpenRouter for now",
			[]string{"openrouter"}, func(c *Config) *string { return &c.Cloud.Provider }),
		strField("Cloud", "cloud.model", "Model", "OpenRouter model id (vendor/model); /model on the cloud side lists them",
			func(c *Config) *string { return &c.Cloud.Model }),
		intField("Cloud", "cloud.max_tokens", "Output limit", "max tokens per reply",
			predictSteps, func(c *Config) *int { return &c.Cloud.MaxTokens }),
		enumField("Cloud", "cloud.reasoning", "Reasoning", "for models that support it",
			[]string{"off", "low", "medium", "high"}, func(c *Config) *string { return &c.Cloud.Reasoning }),
		floatField("Cloud", "cloud.max_session_usd", "Session budget $", "0 = no limit",
			[]float64{0, 0.5, 1, 2, 5, 10, 20}, func(c *Config) *float64 { return &c.Cloud.MaxSessionUSD }),
		listField("Cloud", "cloud.fallback_models", "Fallback models", "comma-separated, tried in order",
			func(c *Config) *[]string { return &c.Cloud.FallbackModels }),
		listField("Cloud", "cloud.favorite_models", "Favorite models", "starred in /model (Ctrl+F there) and listed first",
			func(c *Config) *[]string { return &c.Cloud.FavoriteModels }),

		listField("Tools", "local.tools", "Local tools", "comma-separated: read, write, edit, multiedit, bash, grep, glob, ls, symbols, todo",
			func(c *Config) *[]string { return &c.Local.Tools }),
		listField("Tools", "cloud.tools", "Cloud tools", "comma-separated; webfetch asks before every fetch",
			func(c *Config) *[]string { return &c.Cloud.Tools }),
		boolField("Tools", "general.check_after_edit", "Check after edit", "run go vet / syntax checks after edits and tell the model about problems",
			func(c *Config) *bool { return &c.General.CheckAfterEdit }),
		strField("Tools", "general.pdf_browser", "PDF browser", "Edge or Chrome the pdf tool prints with; empty = find it",
			func(c *Config) *string { return &c.General.PDFBrowser }),
		listField("Tools", "permissions.bash_deny", "Blocked commands", "bash commands containing any of these are refused",
			func(c *Config) *[]string { return &c.Permissions.BashDeny }),

		permField("permissions.bash", "bash", "run shell commands", func(c *Config) *Permission { return &c.Permissions.Bash }),
		boolField("Permissions", "permissions.bash_read_only", "Read-only bash", "run read-only commands (ls, git status …) inside the project without asking",
			func(c *Config) *bool { return &c.Permissions.BashReadOnly }),
		permField("permissions.write", "write", "create or overwrite files", func(c *Config) *Permission { return &c.Permissions.Write }),
		permField("permissions.edit", "edit", "change files", func(c *Config) *Permission { return &c.Permissions.Edit }),
		permField("permissions.outside_workdir", "Outside workdir", "writing outside the working directory",
			func(c *Config) *Permission { return &c.Permissions.OutsideWorkdir }),
	}...)
}

// colorField is a theme color override: empty keeps the theme's color.
func colorField(key, label, what string, ptr func(*Config) *string) Field {
	f := strField("Appearance", "ui.colors."+key, label, what+" · #RRGGBB or 0-255; empty = theme's (delete clears)", ptr)
	f.Color = true
	return f
}

// uiFields are the Appearance tab.
func uiFields() []Field {
	return []Field{
		enumField("Appearance", "ui.theme", "Theme", "built-in palette; the colors below override single colors",
			Themes, func(c *Config) *string { return &c.UI.Theme }),
		{Key: "ui.background", Tab: "Appearance", Label: "Background", Kind: KindEnum, Color: true,
			Help:    "terminal: keep the terminal's own · theme: the theme's · or type #RRGGBB (enter)",
			Options: []string{"terminal", "theme"},
			get:     func(c Config) string { return c.UI.Background },
			set:     func(c *Config, v string) error { c.UI.Background = v; return nil }},
		enumField("Appearance", "ui.border", "Borders", "style of the input box and dialogs",
			Borders, func(c *Config) *string { return &c.UI.Border }),
		intField("Appearance", "ui.input_lines", "Input height", "lines of the input box (1-12)",
			[]float64{1, 2, 3, 4, 5, 6, 8, 10, 12}, func(c *Config) *int { return &c.UI.InputLines }),
		intField("Appearance", "ui.tool_lines", "Command output", "last lines of a finished command shown collapsed (ctrl+o shows all)",
			[]float64{0, 2, 4, 6, 8, 12, 20}, func(c *Config) *int { return &c.UI.ToolLines }),
		intField("Appearance", "ui.diff_lines", "Diff lines", "diff lines shown under a file change (ctrl+o shows all)",
			[]float64{0, 10, 20, 40, 80}, func(c *Config) *int { return &c.UI.DiffLines }),
		intField("Appearance", "ui.scroll_lines", "Wheel scroll", "lines per mouse wheel step",
			[]float64{1, 2, 3, 5, 8, 12}, func(c *Config) *int { return &c.UI.ScrollLines }),
		boolField("Appearance", "ui.mouse", "Mouse wheel", "off: no wheel scrolling, but plain text selection (no shift needed)",
			func(c *Config) *bool { return &c.UI.Mouse }),
		colorField("accent", "Accent color", "titles, cursor, the active box", func(c *Config) *string { return &c.UI.Colors.Accent }),
		colorField("text", "Text color", "messages", func(c *Config) *string { return &c.UI.Colors.Text }),
		colorField("muted", "Muted color", "notes and hints", func(c *Config) *string { return &c.UI.Colors.Muted }),
		colorField("border", "Border color", "the idle input box", func(c *Config) *string { return &c.UI.Colors.Border }),
		colorField("ok", "OK color", "added lines, healthy levels", func(c *Config) *string { return &c.UI.Colors.OK }),
		colorField("warn", "Warning color", "plan mode, warnings, permission questions", func(c *Config) *string { return &c.UI.Colors.Warn }),
		colorField("danger", "Error color", "errors, removed lines, bypass", func(c *Config) *string { return &c.UI.Colors.Danger }),
		colorField("local", "Local color", "the local side badge and tool lines", func(c *Config) *string { return &c.UI.Colors.Local }),
		colorField("cloud", "Cloud color", "the cloud side badge", func(c *Config) *string { return &c.UI.Colors.Cloud }),
		colorField("bar", "Status bar color", "status bar background", func(c *Config) *string { return &c.UI.Colors.Bar }),
	}
}

// FieldByKey finds a field. Model profiles use "models.<name>.<field>".
func FieldByKey(key string) (Field, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	for _, f := range Fields() {
		if f.Key == key {
			return f, true
		}
	}
	if strings.HasPrefix(key, "models.") {
		return profileField(key)
	}
	return Field{}, false
}

// profileFieldNames are the settable parts of a [models."<name>"] profile.
var profileFieldNames = []string{"num_ctx", "num_predict", "temperature", "think", "tool_mode"}

// profileField builds a field for models.<model>.<field>. The model name
// may contain dots and colons ("qwen35-coder:latest"), so the field name is
// the part after the last dot.
func profileField(key string) (Field, bool) {
	i := strings.LastIndex(key, ".")
	model, name := strings.Trim(key[len("models."):i], `"'`), key[i+1:]
	if model == "" {
		return Field{}, false
	}
	prof := func(c *Config) ModelProfile { return c.Models[model] }
	put := func(c *Config, p ModelProfile) {
		m := make(map[string]ModelProfile, len(c.Models)+1)
		for k, v := range c.Models {
			m[k] = v
		}
		m[model] = p
		c.Models = m
	}
	f := Field{Key: key, Tab: "Models", Label: name, Help: "profile of " + model}
	switch name {
	case "num_ctx", "num_predict":
		f.Kind = KindInt
		f.get = func(c Config) string {
			p := prof(&c)
			v := p.NumCtx
			if name == "num_predict" {
				v = p.NumPredict
			}
			if v == 0 {
				return ""
			}
			return strconv.Itoa(v)
		}
		f.set = func(c *Config, v string) error {
			p := prof(c)
			n := 0
			if v != "" {
				var err error
				if n, err = parseInt(v); err != nil {
					return err
				}
			}
			if name == "num_ctx" {
				p.NumCtx = n
			} else {
				p.NumPredict = n
			}
			put(c, p)
			return nil
		}
	case "temperature":
		f.Kind = KindFloat
		f.get = func(c Config) string {
			if t := prof(&c).Temperature; t != nil {
				return fmtFloat(*t)
			}
			return ""
		}
		f.set = func(c *Config, v string) error {
			p := prof(c)
			if v == "" {
				p.Temperature = nil
			} else {
				t, err := parseFloat(v)
				if err != nil {
					return err
				}
				if t < 0 || t > 2 {
					return fmt.Errorf("temperature must be between 0 and 2")
				}
				p.Temperature = &t
			}
			put(c, p)
			return nil
		}
	case "think":
		f.Kind = KindBool
		f.get = func(c Config) string {
			if t := prof(&c).Think; t != nil {
				return map[bool]string{true: "on", false: "off"}[*t]
			}
			return ""
		}
		f.set = func(c *Config, v string) error {
			p := prof(c)
			if v == "" {
				p.Think = nil
			} else {
				b, err := parseBool(v)
				if err != nil {
					return err
				}
				p.Think = &b
			}
			put(c, p)
			return nil
		}
	case "tool_mode":
		f.Kind, f.Options = KindEnum, []string{"", ToolModeAuto, ToolModeNative, ToolModeText}
		f.get = func(c Config) string { return prof(&c).ToolMode }
		f.set = func(c *Config, v string) error { p := prof(c); p.ToolMode = v; put(c, p); return nil }
	default:
		return Field{}, false
	}
	return f, true
}

// Keys returns every settable key (profile keys as a pattern), sorted.
func Keys() []string {
	var out []string
	for _, f := range Fields() {
		out = append(out, f.Key)
	}
	for _, n := range profileFieldNames {
		out = append(out, "models.<model>."+n)
	}
	sort.Strings(out)
	return out
}
