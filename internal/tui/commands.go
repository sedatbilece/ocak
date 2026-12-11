package tui

import (
	"fmt"
	"strings"

	"github.com/sedatbilece/ocak/internal/config"
)

// command is a parsed slash command.
type command struct {
	Name string
	Args []string
}

// parseCommand returns the command for input starting with "/".
// ok is false for normal chat input.
func parseCommand(input string) (cmd command, ok bool) {
	s := strings.TrimSpace(input)
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") {
		return command{}, false
	}
	fields := strings.Fields(s[1:])
	if len(fields) == 0 {
		return command{}, false
	}
	return command{Name: strings.ToLower(fields[0]), Args: fields[1:]}, true
}

// commandSpec describes a slash command for the "/" menu and /help.
// runCommand in model.go does the work; the two must list the same names
// (TestCommandSpecsAreHandled checks).
type commandSpec struct {
	Name    string
	Aliases []string
	Args    string // argument synopsis: "<name>", "[usd]", "local|cloud"
	Summary string // one line, shown in the menu and the /help list
	// Usage lines for /help <command>: forms of the command and what each does.
	Usage [][2]string
	Notes []string
	// NeedsArgs commands are completed, not run, when picked from the menu.
	NeedsArgs bool
	// Choices are values for the first argument, offered in the menu once
	// "/name " is typed.
	Choices func() []argChoice
}

// argChoice is one suggested first argument.
type argChoice struct {
	Value, Desc string
	// More is set when the command still needs a value after this one
	// (/set <key> <value>): picking it completes instead of running.
	More bool
}

// commandSpecs is the command list in menu order.
var commandSpecs = []commandSpec{
	{
		Name: "preferences", Aliases: []string{"prefs", "settings"},
		Summary: "Preferences: theme, colors, sizes and every setting (saved to config)",
		Usage: [][2]string{
			{"/preferences", "open on the Appearance tab: theme, colors, background, sizes"},
			{"/settings", "the same screen, opened on the General tab"},
		},
		Notes: []string{"Themes: " + strings.Join(config.Themes, ", ") + ". Colors preview as you change them; ctrl+s saves, esc discards."},
	},
	{
		Name: "model", Aliases: []string{"models"}, Args: "[name]",
		Summary: "Pick the model of the current side (opens selector)",
		Usage: [][2]string{
			{"/model", "open the model picker for the current side (saved to config)"},
			{"/model <name>", "select a model by name"},
		},
		Notes: []string{"In the cloud picker, filters narrow the list: +tools +free +think 128k"},
	},
	{
		Name: "mode", Args: "build|plan|bypass", Summary: "Switch the agent mode (Tab cycles)",
		Usage: [][2]string{
			{"/mode build", "read, write and run commands; edits and bash ask first"},
			{"/mode plan", "read-only tools; the agent plans instead of changing files"},
			{"/mode bypass", "like build, but nothing asks for approval (deny rules still apply)"},
		},
		NeedsArgs: true,
		Choices: func() []argChoice {
			return []argChoice{
				{Value: "build", Desc: "read, write and run; asks before edits and bash"},
				{Value: "plan", Desc: "read-only tools"},
				{Value: "bypass", Desc: "build without approval prompts"},
			}
		},
	},
	{
		Name: "side", Args: "local|cloud", Summary: "Switch between local and cloud (Shift+Tab)",
		Usage: [][2]string{
			{"/side local", "use the Ollama model on this computer"},
			{"/side cloud", "use the OpenRouter model (asks before data leaves this computer)"},
		},
		NeedsArgs: true,
		Choices: func() []argChoice {
			return []argChoice{
				{Value: "local", Desc: "Ollama on this computer"},
				{Value: "cloud", Desc: "OpenRouter"},
			}
		},
	},
	{
		Name: "set", Args: "[key value]", Summary: "List settings, or change one",
		Usage: [][2]string{
			{"/set", "list all settings with their current values"},
			{"/set <key>", "show one setting"},
			{"/set <key> <value>", "change a setting and save it: /set local.num_ctx 24K"},
		},
		Choices: func() []argChoice { return fieldChoices(true) },
	},
	{
		Name: "get", Args: "<key>", Summary: "Show one setting and what it does",
		Usage:     [][2]string{{"/get <key>", "current value, allowed values and help: /get local.num_ctx"}},
		NeedsArgs: true,
		Choices:   func() []argChoice { return fieldChoices(false) },
	},
	{
		Name: "tokens", Summary: "Show what the last request was made of",
		Usage: [][2]string{{"/tokens", "system prompt, tools and messages of the last request, item by item"}},
	},
	{
		Name: "budget", Args: "[usd]", Summary: "Cloud: allow more spending this session",
		Usage: [][2]string{
			{"/budget", "raise this session's limit by cloud.max_session_usd"},
			{"/budget <usd>", "raise it by that amount: /budget 0.5"},
		},
		Notes: []string{"The config file is not changed."},
	},
	{
		Name: "key", Args: "[status|clear]", Summary: "Enter the OpenRouter API key (saved encrypted)",
		Usage: [][2]string{
			{"/key", "enter the key in a masked dialog; it is saved encrypted next to the config"},
			{"/key status", "where the key comes from (last 4 characters only)"},
			{"/key clear", "delete the saved key"},
		},
		Notes: []string{"OPENROUTER_API_KEY, when set, wins over the saved key."},
		Choices: func() []argChoice {
			return []argChoice{
				{Value: "status", Desc: "where the key comes from"},
				{Value: "clear", Desc: "delete the saved key"},
			}
		},
	},
	{
		Name: "clear", Summary: "Clear the conversation",
		Usage: [][2]string{{"/clear", "drop the messages and the todo list; settings stay"}},
	},
	{
		Name: "help", Aliases: []string{"?"}, Args: "[command]", Summary: "List commands, or show one in detail",
		Usage: [][2]string{
			{"/help", "all commands, keys and tools"},
			{"/help <command>", "one command in detail: /help set"},
		},
		// Choices are set in init: they read commandSpecs.
	},
	{
		Name: "quit", Aliases: []string{"exit", "q"}, Summary: "Exit ocak (Ctrl+C)",
		Usage: [][2]string{{"/quit", "stop any reply and exit"}},
	},
}

func init() {
	for i := range commandSpecs {
		if commandSpecs[i].Name == "help" {
			commandSpecs[i].Choices = func() []argChoice {
				out := make([]argChoice, 0, len(commandSpecs))
				for _, s := range commandSpecs {
					out = append(out, argChoice{Value: s.Name, Desc: s.Summary})
				}
				return out
			}
		}
	}
}

// fieldChoices offers config keys; for /set, picking one waits for a value.
func fieldChoices(more bool) []argChoice {
	fields := config.Fields()
	out := make([]argChoice, 0, len(fields))
	for _, f := range fields {
		out = append(out, argChoice{Value: f.Key, Desc: f.Label, More: more})
	}
	return out
}

// findCommand returns the spec for a name or alias.
func findCommand(name string) (commandSpec, bool) {
	name = strings.ToLower(strings.TrimPrefix(name, "/"))
	for _, s := range commandSpecs {
		if s.Name == name {
			return s, true
		}
		for _, a := range s.Aliases {
			if a == name {
				return s, true
			}
		}
	}
	return commandSpec{}, false
}

// synopsis is "/name args".
func (s commandSpec) synopsis() string {
	if s.Args == "" {
		return "/" + s.Name
	}
	return "/" + s.Name + " " + s.Args
}

// helpText renders /help: every command with its arguments, then keys and tools.
func helpText() string {
	var b strings.Builder
	b.WriteString("Usage: /<command> [arguments]\n")
	b.WriteString("Type / to browse commands: ↑/↓ select, Tab complete, Enter run, Esc close.\n")
	b.WriteString("/help <command> shows one command in detail.\n\n")
	b.WriteString("Commands\n")
	width := 0
	for _, s := range commandSpecs {
		width = max(width, len(s.synopsis()))
	}
	for _, s := range commandSpecs {
		line := fmt.Sprintf("  %-*s  %s", width, s.synopsis(), s.Summary)
		if len(s.Aliases) > 0 {
			line += " (also /" + strings.Join(s.Aliases, ", /") + ")"
		}
		b.WriteString(line + "\n")
	}
	b.WriteString(helpKeysAndTools)
	return b.String()
}

// commandHelp renders /help <command>.
func commandHelp(s commandSpec) string {
	var b strings.Builder
	b.WriteString(s.synopsis() + "\n  " + s.Summary + "\n")
	if len(s.Aliases) > 0 {
		b.WriteString("  Aliases: /" + strings.Join(s.Aliases, ", /") + "\n")
	}
	if len(s.Usage) > 0 {
		b.WriteString("\nUsage\n")
		width := 0
		for _, u := range s.Usage {
			width = max(width, len(u[0]))
		}
		for _, u := range s.Usage {
			b.WriteString(fmt.Sprintf("  %-*s  %s\n", width, u[0], u[1]))
		}
	}
	if len(s.Notes) > 0 {
		b.WriteString("\n")
		for _, n := range s.Notes {
			b.WriteString("  " + n + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

const helpKeysAndTools = `
Keys
  Enter             send
  Alt+Enter, Ctrl+J new line
  Up/Down           earlier/later messages and commands (on the first/last line)
  Tab               cycle mode build → plan → bypass
  Shift+Tab         switch side local ↔ cloud
  Esc               stop the current reply or tool
  Wheel, PgUp/PgDn  scroll the conversation; Ctrl+Home/Ctrl+End top/bottom
  Shift+drag        select text (the mouse wheel is captured for scrolling)
  Ctrl+O            expand/collapse tool output, diffs and thinking
  Ctrl+C            close a dialog, stop the reply or clear the input;
                    twice on an empty input quits (or /exit)

Tools
  build mode:  read, ls, symbols, grep, glob, edit, multiedit, write, bash, todo
  plan mode:   read, ls, symbols, grep, glob, todo
  bypass mode: like build, but nothing asks for approval (deny rules still apply)
  edit, write and bash ask first (read-only commands such as ls, git status do not):
  [y] yes  [n] no  [a] always (this session)  [esc] no, and stop.
  "Always" for bash covers the same program only (go test, npm run build …), never
  deletes or links, and asks again when a command names paths outside the project.
  Policies are in [permissions] in the config.

Cloud (OpenRouter)
  The API key comes from /key (saved encrypted) or OPENROUTER_API_KEY. The status bar shows the last request's
  cost, the session total and budget, the remaining credit and the prompt cache hit rate.`
