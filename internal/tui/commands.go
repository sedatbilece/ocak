package tui

import "strings"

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

const helpText = `Commands
  /help             show this help
  /clear            clear the conversation
  /model, /models   pick the local model from a list (saved to config)
  /model <name>     select a local model by name
  /mode build|plan  switch agent mode (Tab)
  /side local|cloud switch side (Shift+Tab)
  /quit             exit (Ctrl+C)

Keys
  Enter             send
  Alt+Enter, Ctrl+J new line
  Esc               stop the current reply
  PgUp/PgDn         scroll the conversation

Stage 1: the local side talks to Ollama; the cloud side still uses the
fake provider until stage 6. Tools are not available yet.`
