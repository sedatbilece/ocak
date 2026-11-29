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
  /model, /models   pick the model of the current side from a list (saved to config)
                    cloud filters: +tools +free +think 128k
  /model <name>     select a model by name
  /tokens           what the last request was made of, item by item
  /settings         edit all settings in tabs (saved to config)
  /set [key value]  list settings, or change one: /set local.num_ctx 24K
  /get <key>        show one setting and what it does
  /mode build|plan|bypass  switch agent mode (Tab cycles)
  /side local|cloud switch side (Shift+Tab)
  /budget [usd]     cloud: allow more spending this session (cloud.max_session_usd)
  /key              enter the OpenRouter API key (masked, saved encrypted); /key status, /key clear
  /quit             exit (Ctrl+C)

Keys
  Enter             send
  Alt+Enter, Ctrl+J new line
  Esc               stop the current reply or tool
  PgUp/PgDn         scroll the conversation

Tools
  build mode: read, ls, symbols, grep, glob, edit, multiedit, write, bash, todo
  plan mode:  read, ls, symbols, grep, glob, todo
  bypass mode: like build, but nothing asks for approval (deny rules still apply)
  edit, write and bash ask first (read-only commands such as ls, git status do not):
  [y] yes  [n] no  [a] always (this session)
  [esc] no, and stop. Policies are in [permissions] in the config.

Cloud (OpenRouter)
  The API key comes from /key (saved encrypted) or OPENROUTER_API_KEY. The status bar shows the last request's
  cost, the session total and budget, the remaining credit and the prompt cache hit rate.`
