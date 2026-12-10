// Package permission decides whether a tool call may run, must be confirmed
// by the user, or is refused.
package permission

import (
	"fmt"
	"strings"
	"sync"

	"github.com/sedatbilece/ocak/internal/config"
	"github.com/sedatbilece/ocak/internal/tools"
)

// Decision is the outcome of a permission check.
type Decision int

const (
	Allow Decision = iota
	Ask
	Deny
)

func (d Decision) String() string {
	return [...]string{"allow", "ask", "deny"}[d]
}

// Checker applies the [permissions] config plus "always allow" grants the
// user gives during the session.
type Checker struct {
	cfg config.Permissions

	mu     sync.Mutex
	always map[string]bool // tool name -> allowed for the rest of the session
}

// New returns a checker for the given policy.
func New(cfg config.Permissions) *Checker {
	return &Checker{cfg: cfg, always: map[string]bool{}}
}

// AllowAlways grants a tool for the rest of the session. It never overrides
// a Deny (bash_deny, writes outside the working directory).
func (c *Checker) AllowAlways(tool string) {
	c.mu.Lock()
	c.always[tool] = true
	c.mu.Unlock()
}

func (c *Checker) granted(tool string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.always[tool]
}

// Check decides for one call. reason explains an Ask or Deny to the user and,
// for Deny, to the model.
func (c *Checker) Check(t tools.Tool, env *tools.Env, args map[string]any) (Decision, string) {
	name := t.Name()

	if tools.IsJobQuery(name, args) {
		return Allow, "" // reads or stops a job that was already allowed
	}
	if name == "bash" {
		cmd := strings.ToLower(fmt.Sprint(args["command"]))
		for _, bad := range c.cfg.BashDeny {
			if bad != "" && strings.Contains(cmd, strings.ToLower(bad)) {
				return Deny, fmt.Sprintf("the command matches the blocked pattern %q (permissions.bash_deny)", bad)
			}
		}
		raw := fmt.Sprint(args["command"])
		if c.cfg.Bash == config.PermAsk && c.cfg.BashReadOnly && IsReadOnlyCommand(raw) &&
			readsOnlyInside(raw, func(p string) (bool, bool) { return env.Inside(env.Resolve(p)), true }) {
			return Allow, "" // only reads inside the working directory
		}
		switch c.cfg.Bash {
		case config.PermAllow:
			return Allow, ""
		case config.PermDeny:
			return Deny, "bash is disabled in the config (permissions)"
		}
		// "Always" covers the same program (bash_grant.go) while the command
		// stays in the working directory; a command naming paths outside is
		// granted only as that exact line.
		inside := pathsInside(raw, env)
		if c.granted(bashKey(raw, inside)) {
			return Allow, ""
		}
		if !inside {
			return Ask, "the command names paths outside the working directory"
		}
		return Ask, ""
	}

	escape := ""
	if p := env.PathArg(args); p != "" {
		escape = env.Escape(p)
	}
	outside := escape != ""

	if t.ReadOnly() {
		if outside {
			// Reading outside the project is not blocked, but the user sees it.
			return c.policy(name+":outside", config.PermAsk, "reads "+escape)
		}
		return Allow, ""
	}

	if outside {
		switch c.cfg.OutsideWorkdir {
		case config.PermDeny:
			return Deny, "writing " + escape + " is not allowed (permissions.outside_workdir)"
		case config.PermAsk:
			return c.policy(name+":outside", config.PermAsk, "writes "+escape)
		}
	}

	switch name {
	case "write", "pdf":
		// pdf creates or replaces a file: the write setting, its own "always" grant.
		return c.policy(name, c.cfg.Write, "")
	case "edit", "multiedit":
		// multiedit is several edits: same setting, same "always" grant.
		return c.policy("edit", c.cfg.Edit, "")
	}
	return c.policy(name, config.PermAsk, "")
}

func (c *Checker) policy(grantKey string, p config.Permission, reason string) (Decision, string) {
	switch p {
	case config.PermAllow:
		return Allow, ""
	case config.PermDeny:
		return Deny, fmt.Sprintf("%s is disabled in the config (permissions)", strings.SplitN(grantKey, ":", 2)[0])
	}
	if c.granted(grantKey) {
		return Allow, ""
	}
	return Ask, reason
}

// GrantKey is the key AllowAlways should use for a call that was asked about,
// so "always" for an outside-workdir write does not also allow normal writes
// and vice versa, and "always" for one bash program does not allow others.
func (c *Checker) GrantKey(t tools.Tool, env *tools.Env, args map[string]any) string {
	name := t.Name()
	if name == "bash" {
		raw := fmt.Sprint(args["command"])
		return bashKey(raw, pathsInside(raw, env))
	}
	if name == "multiedit" {
		name = "edit"
	}
	if p := env.PathArg(args); p != "" && !env.Inside(p) {
		return name + ":outside"
	}
	return name
}

// GrantLabel says what "always" with this key allows, for the dialog.
func GrantLabel(key string) string {
	switch {
	case strings.HasPrefix(key, "bash:"):
		return "`" + strings.TrimPrefix(key, "bash:") + "` commands"
	case strings.HasPrefix(key, "bash="):
		return "this exact command"
	case strings.HasSuffix(key, ":outside"):
		return strings.TrimSuffix(key, ":outside") + " outside the working directory"
	}
	return key
}
