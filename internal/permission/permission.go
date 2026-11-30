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
		return c.policy(name, c.cfg.Bash, "")
	}

	outside := false
	if p := env.PathArg(args); p != "" && !env.Inside(p) {
		outside = true
	}

	if t.ReadOnly() {
		if outside {
			// Reading outside the project is not blocked, but the user sees it.
			return c.policy(name+":outside", config.PermAsk, "reads outside the working directory")
		}
		return Allow, ""
	}

	if outside {
		switch c.cfg.OutsideWorkdir {
		case config.PermDeny:
			return Deny, "writing outside the working directory is not allowed (permissions.outside_workdir)"
		case config.PermAsk:
			return c.policy(name+":outside", config.PermAsk, "writes outside the working directory")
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
// and vice versa.
func (c *Checker) GrantKey(t tools.Tool, env *tools.Env, args map[string]any) string {
	name := t.Name()
	if name == "multiedit" {
		name = "edit"
	}
	if name != "bash" {
		if p := env.PathArg(args); p != "" && !env.Inside(p) {
			return name + ":outside"
		}
	}
	return name
}
