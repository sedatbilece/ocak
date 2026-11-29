package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/permission"
	"github.com/sedatbilece/ocak/internal/provider/ollama"
)

// knownTools are the tool names a tool list may contain. ls, webfetch and
// todo are cloud tools that arrive with stage 6; they are accepted so a
// config can list them already.
var knownTools = map[string]bool{"read": true, "write": true, "edit": true, "bash": true, "grep": true,
	"glob": true, "ls": true, "webfetch": true, "todo": true}

// hostCheckMsg reports whether an Ollama address answers.
type hostCheckMsg struct {
	host, version string
	err           error
}

func checkHost(host string) tea.Cmd {
	return func() tea.Msg {
		v, err := ollama.NewClient(host).Version(context.Background())
		return hostCheckMsg{host: host, version: v, err: err}
	}
}

// checkToolList rejects unknown tool names in the tool list settings.
func checkToolList(key, value string) error {
	if key != "local.tools" && key != "cloud.tools" {
		return nil
	}
	for _, n := range strings.Split(value, ",") {
		if n = strings.TrimSpace(n); n != "" && !knownTools[n] {
			return fmt.Errorf("%s: unknown tool %q (known: read, write, edit, bash, grep, glob, ls, webfetch, todo)", key, n)
		}
	}
	return nil
}

// commitSettings makes next the running configuration for the given changed
// keys, runs what each change needs (new host, model, permissions …) and
// saves the keys to the config file. Startup-only keys (default side and
// mode) are saved but do not change the running session.
func (m *Model) commitSettings(next config.Config, keys []string) (notes []string, cmd tea.Cmd) {
	prev := m.cfg
	running := next
	running.General = prev.General // side, mode, provider: startup defaults only
	running.General.Language = next.General.Language
	m.cfg = running

	var cmds []tea.Cmd
	for _, k := range keys {
		f, _ := config.FieldByKey(k)
		switch {
		case f.StartupOnly:
			notes = append(notes, fmt.Sprintf("%s = %s applies at the next start", k, f.Get(next)))
		case k == "local.host":
			if p, ok := m.opts.providerFor(config.SideLocal).(*ollama.Provider); ok {
				p.SetHost(next.Local.Host)
			}
			cmds = append(cmds, checkHost(next.Local.Host), fetchStatus(m.prov))
			if m.cfg.Local.Model != "" {
				cmds = append(cmds, fetchDetails(m.prov, m.cfg.Local.Model))
			}
		case k == "local.model":
			if next.Local.Model != prev.Local.Model {
				cmds = append(cmds, m.selectModel(next.Local.Model, false))
			}
		case strings.HasPrefix(k, "permissions."):
			m.perm = permission.New(m.cfg.Permissions)
			notes = appendOnce(notes, "permission rules reloaded; \"always\" answers from this session were reset")
		case k == "local.gpu_monitor":
			notes = append(notes, "the GPU monitor setting applies at the next start")
		case k == "local.num_ctx" || (strings.HasPrefix(k, "models.") && strings.HasSuffix(k, ".num_ctx")):
			if m.provStatus.ContextLength > 0 && m.provStatus.ContextLength != m.effectiveNumCtx() {
				notes = appendOnce(notes, fmt.Sprintf("Ollama will reload %s with num_ctx %s on the next message",
					m.cfg.Local.Model, formatCtx(m.effectiveNumCtx())))
			}
		}
	}

	m.opts.Config.General = next.General // the defaults the file now holds

	if err := config.SaveKeys(m.opts.ConfigPath, next, keys); err != nil {
		notes = append(notes, "not saved to the config file: "+err.Error())
	} else if m.opts.ConfigPath != "" {
		notes = append([]string{fmt.Sprintf("saved %d setting(s) to %s", len(keys), m.opts.ConfigPath)}, notes...)
	} else {
		notes = append([]string{fmt.Sprintf("changed %d setting(s) for this session", len(keys))}, notes...)
	}
	return notes, tea.Batch(cmds...)
}

func appendOnce(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

// runSetCommand handles "/set", "/set <key>" and "/set <key> <value>".
// For profile settings "-" clears the override.
func (m *Model) runSetCommand(args []string) (Model, tea.Cmd) {
	if len(args) == 0 {
		m.addEntry(entryNote, m.settingsList())
		return *m, nil
	}
	f, ok := config.FieldByKey(args[0])
	if !ok {
		m.addEntry(entryError, fmt.Sprintf("unknown setting %q — /set lists them, /settings edits them", args[0]))
		return *m, nil
	}
	if len(args) == 1 {
		return m.runGetCommand(args)
	}
	value := strings.Join(args[1:], " ")
	if value == "-" && f.Tab == "Models" {
		value = ""
	}
	if err := checkToolList(f.Key, value); err != nil {
		m.addEntry(entryError, err.Error())
		return *m, nil
	}
	next := m.savedView()
	if err := f.Set(&next, value); err != nil {
		m.addEntry(entryError, err.Error())
		return *m, nil
	}
	notes, cmd := m.commitSettings(next, []string{f.Key})
	m.addEntry(entryNote, fmt.Sprintf("%s = %s\n%s", f.Key, display(f.Get(next)), strings.Join(notes, "\n")))
	return *m, cmd
}

// runGetCommand shows one setting with its help text.
func (m *Model) runGetCommand(args []string) (Model, tea.Cmd) {
	if len(args) != 1 {
		m.addEntry(entryError, "usage: /get <key> — /set lists the keys")
		return *m, nil
	}
	f, ok := config.FieldByKey(args[0])
	if !ok {
		m.addEntry(entryError, fmt.Sprintf("unknown setting %q", args[0]))
		return *m, nil
	}
	line := fmt.Sprintf("%s = %s · %s", f.Key, display(f.Get(m.savedView())), f.Help)
	if len(f.Options) > 0 {
		line += " · one of: " + strings.Join(nonEmpty(f.Options), ", ")
	}
	m.addEntry(entryNote, line)
	return *m, nil
}

// savedView is the configuration as it would be saved: the running config
// with the startup defaults (side, mode) as loaded, not as switched now.
func (m *Model) savedView() config.Config {
	c := m.cfg
	c.General = m.opts.Config.General
	c.General.Language = m.cfg.General.Language
	return c
}

func display(v string) string {
	if v == "" {
		return "(not set)"
	}
	return v
}

func nonEmpty(list []string) []string {
	var out []string
	for _, s := range list {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// settingsList renders all settings for "/set" without arguments.
func (m *Model) settingsList() string {
	cfg := m.savedView()
	var b strings.Builder
	b.WriteString("Settings (/set <key> <value> · /settings for the editor)\n")
	tab := ""
	for _, f := range config.Fields() {
		if f.Tab != tab {
			tab = f.Tab
			fmt.Fprintf(&b, "%s\n", tab)
		}
		fmt.Fprintf(&b, "  %-28s %s\n", f.Key, display(f.Get(cfg)))
	}
	b.WriteString("Models\n  models.<model>.num_ctx | num_predict | temperature | think | tool_mode  (\"-\" clears)")
	return b.String()
}
