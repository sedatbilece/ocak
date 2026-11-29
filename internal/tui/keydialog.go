package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/secret"
)

// The OpenRouter API key is entered with /key in a masked field. It is
// saved encrypted for the current Windows account (internal/secret) and
// handed to the cloud provider at once, so no restart is needed.
// OPENROUTER_API_KEY, when set, still wins at the next start.

// keySetter is implemented by the OpenRouter provider.
type keySetter interface {
	SetKey(key string)
	HasKey() bool
	KeyTail() string
}

type keyDialog struct {
	input textinput.Model
	err   string
}

func (m *Model) cloudKeyProvider() (keySetter, bool) {
	k, ok := m.opts.providerFor(config.SideCloud).(keySetter)
	return k, ok
}

// runKeyCommand handles "/key" (open the dialog) and "/key clear".
func (m *Model) runKeyCommand(args []string) (Model, tea.Cmd) {
	kp, ok := m.cloudKeyProvider()
	if !ok {
		m.addEntry(entryError, "/key: the cloud provider is not OpenRouter (general.provider = fake?)")
		return *m, nil
	}
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "clear", "remove", "delete":
			if err := secret.Remove(m.opts.KeyPath); err != nil {
				m.addEntry(entryError, "could not remove the saved key: "+err.Error())
				return *m, nil
			}
			if m.keySource == "env" {
				m.addEntry(entryNote, "saved key removed; the key from OPENROUTER_API_KEY is still in use")
				return *m, nil
			}
			kp.SetKey("")
			m.keySource = ""
			m.addEntry(entryNote, "OpenRouter key removed from this computer and from this session")
			return *m, m.refreshCloudStatus()
		case "status":
			m.addEntry(entryNote, "OpenRouter key: "+m.keyStatus())
			return *m, nil
		default:
			m.addEntry(entryError, "usage: /key (enter a key), /key status, /key clear")
			return *m, nil
		}
	}
	in := textinput.New()
	in.Placeholder = "sk-or-…"
	in.EchoMode = textinput.EchoPassword
	in.EchoCharacter = '•'
	in.CharLimit = 200
	in.Prompt = "key: "
	in.Focus()
	m.keyDlg = &keyDialog{input: in}
	m.ta.Blur()
	return *m, textinput.Blink
}

func (m *Model) handleKeyDialogKey(k tea.KeyMsg) (Model, tea.Cmd) {
	d := m.keyDlg
	switch k.Type {
	case tea.KeyEsc:
		m.closeKeyDialog()
		m.addEntry(entryNote, "key entry cancelled")
		return *m, nil
	case tea.KeyCtrlC:
		return *m, tea.Quit
	case tea.KeyEnter:
		key := strings.TrimSpace(d.input.Value())
		if key == "" {
			d.err = "the key is empty"
			return *m, nil
		}
		if strings.ContainsAny(key, " \t") {
			d.err = "the key contains spaces; paste only the key"
			return *m, nil
		}
		kp, _ := m.cloudKeyProvider()
		kp.SetKey(key)
		m.closeKeyDialog()
		where := "for this session only (no config folder to save it in)"
		if m.opts.KeyPath != "" {
			if err := secret.Save(m.opts.KeyPath, key); err != nil {
				where = "for this session only; saving failed: " + err.Error()
			} else {
				where = "and saved encrypted for your Windows account (" + m.opts.KeyPath + ")"
			}
		}
		m.keySource = "saved"
		note := "OpenRouter key " + secret.Mask(key) + " is in use " + where + "."
		if !strings.HasPrefix(key, "sk-or-") {
			note += " Note: OpenRouter keys usually start with sk-or-."
		}
		m.addEntry(entryNote, note)
		return *m, m.refreshCloudStatus()
	}
	var cmd tea.Cmd
	d.input, cmd = d.input.Update(k)
	d.err = ""
	return *m, cmd
}

func (m *Model) closeKeyDialog() {
	m.keyDlg = nil
	m.ta.Focus()
}

// refreshCloudStatus checks the new key at once when the cloud side is
// active (a wrong key shows up as a 401 in the status).
func (m *Model) refreshCloudStatus() tea.Cmd {
	if m.cfg.General.Side != config.SideCloud {
		return nil
	}
	return fetchStatus(m.prov)
}

// keyStatus describes the current key without revealing it.
func (m Model) keyStatus() string {
	kp, ok := m.cloudKeyProvider()
	if !ok {
		return "not used (the cloud provider is not OpenRouter)"
	}
	if !kp.HasKey() {
		return "not set — enter it with /key"
	}
	switch m.keySource {
	case "env":
		return kp.KeyTail() + " from OPENROUTER_API_KEY"
	case "saved":
		return kp.KeyTail() + " saved (encrypted)"
	}
	return kp.KeyTail()
}

func (m Model) keyDialogView(width int) string {
	d := m.keyDlg
	title := lipgloss.NewStyle().Foreground(colAccent).Bold(true).Render("OpenRouter API key")
	body := styleHint.Render("Paste your key from openrouter.ai/keys. It is shown as dots, saved encrypted for your\n" +
		"Windows account (DPAPI) next to config.toml, and never written to the config or logs.")
	if m.keySource == "env" {
		body += "\n" + styleToolError.Render("⚠ OPENROUTER_API_KEY is set: it is used instead of a saved key when ocak starts.")
	}
	body += "\n" + d.input.View()
	if d.err != "" {
		body += "\n" + styleError.Render(d.err)
	}
	keys := styleHint.Render("enter save · esc cancel")
	box := styleInputBox.BorderForeground(colAccent).Width(width - 2)
	return box.Render(title + "\n" + body + "\n" + keys)
}
