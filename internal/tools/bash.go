package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/sedatbilece/ocak/internal/provider"
)

const (
	bashDefaultTimeout = 120
	bashMaxTimeout     = 600
)

type bashTool struct{}

func (bashTool) Name() string   { return "bash" }
func (bashTool) ReadOnly() bool { return false }

func (bashTool) Spec() provider.ToolSpec {
	shell := "sh"
	if runtime.GOOS == "windows" {
		shell = "PowerShell"
	}
	return provider.ToolSpec{
		Name:        "bash",
		Description: "Run a " + shell + " command in the working directory; returns output and exit code. Use background for servers.",
		Parameters: schema(nil, map[string][2]string{
			"command":    {"string", "Command to run"},
			"timeout":    {"integer", "Seconds, default 120"},
			"background": {"boolean", "Don't wait; returns a job id"},
			"job":        {"string", "Job id: show new output"},
			"stop":       {"boolean", "With job: end it"},
		}),
	}
}

func (bashTool) Describe(args map[string]any) string {
	if id := strings.TrimSpace(str(args, "job")); id != "" && strings.TrimSpace(str(args, "command")) == "" {
		if boolArg(args, "stop") {
			return "bash stop " + id
		}
		return "bash output of " + id
	}
	if boolArg(args, "background") {
		return "bash (background) " + firstLine(str(args, "command"))
	}
	return "bash " + firstLine(str(args, "command"))
}

// IsJobQuery reports a bash call that only reads or stops a background job.
// It runs no new command, so it needs no permission and may repeat.
func IsJobQuery(name string, args map[string]any) bool {
	return name == "bash" && strings.TrimSpace(str(args, "job")) != "" && strings.TrimSpace(str(args, "command")) == ""
}

// Command builds the shell invocation for a command line.
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		// UTF-8 output so non-ASCII text survives the pipe; no progress bars.
		// Windows PowerShell 5.1 writes UTF-16 with > and >> unless told
		// otherwise, which the model then cannot read back as text.
		pre := "[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue'; " +
			"$PSDefaultParameterValues['*:Encoding']='utf8'; "
		return exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", pre+psChain(command))
	}
	return exec.CommandContext(ctx, "sh", "-c", command)
}

func (bashTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	command := strings.TrimSpace(str(args, "command"))
	if IsJobQuery("bash", args) {
		return env.readJob(ctx, str(args, "job"), boolArg(args, "stop"))
	}
	if command == "" {
		return errorf("bash needs a command")
	}
	if boolArg(args, "background") {
		return env.startJob(ctx, command)
	}
	timeout := intArg(args, "timeout", bashDefaultTimeout)
	if timeout <= 0 || timeout > bashMaxTimeout {
		timeout = bashDefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	cmd := shellCommand(ctx, command)
	cmd.Dir = env.Workdir
	cmd.Env = filteredEnv(os.Environ())
	cmd.Stdin = nil
	var out bytes.Buffer
	var w io.Writer = &out
	var live *progressWriter
	if fn := progressFrom(ctx); fn != nil {
		live = &progressWriter{fn: fn}
		w = io.MultiWriter(&out, live)
	}
	cmd.Stdout, cmd.Stderr = w, w // one writer: exec uses a single pipe
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = 3 * time.Second

	snap := env.snapshotFiles(command)
	start := time.Now()
	err := cmd.Run()
	if live != nil {
		live.Flush()
	}
	took := time.Since(start).Round(100 * time.Millisecond)
	text := strings.TrimRight(strings.ReplaceAll(out.String(), "\r\n", "\n"), "\n")
	changes, changeSum := env.checkChanges(snap, command)

	code := 0
	var exitErr *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return Result{
			Output:  env.truncateMiddle(text) + fmt.Sprintf("\n[timed out after %ds; the command was stopped]", timeout) + changes,
			IsError: true, Summary: fmt.Sprintf("timed out after %ds", timeout) + changeSum,
		}
	case ctx.Err() != nil:
		return Result{Output: "[cancelled by the user]" + changes, IsError: true, Summary: "cancelled" + changeSum}
	case errors.As(err, &exitErr):
		code = exitErr.ExitCode()
	case err != nil:
		return errorf("could not start the command: %v", err)
	}
	if text == "" {
		text = "(no output)"
	}
	return Result{
		Output:  fmt.Sprintf("exit code %d\n%s", code, env.truncateMiddle(text)) + changes,
		Summary: fmt.Sprintf("exit %d · %s", code, took) + changeSum,
	}
}

// truncateMiddle keeps the start and the end of long command output, since
// errors and summaries are usually at the end.
func (e *Env) truncateMiddle(s string) string {
	maxChars := e.OutputLimit * 4
	if len(s) <= maxChars {
		return s
	}
	lines := strings.Split(s, "\n")
	headBudget, tailBudget := maxChars/4, maxChars*3/4
	var head, tail []string
	used := 0
	for _, l := range lines {
		if used+len(l)+1 > headBudget {
			break
		}
		head = append(head, l)
		used += len(l) + 1
	}
	used = 0
	for i := len(lines) - 1; i >= len(head); i-- {
		if used+len(lines[i])+1 > tailBudget {
			break
		}
		tail = append([]string{lines[i]}, tail...)
		used += len(lines[i]) + 1
	}
	cut := len(lines) - len(head) - len(tail)
	return strings.Join(head, "\n") + fmt.Sprintf("\n[… %d lines cut …]\n", cut) + strings.Join(tail, "\n")
}

// filteredEnv drops variables that look like secrets (PLAN.md section 10).
func filteredEnv(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		name := strings.ToUpper(strings.SplitN(kv, "=", 2)[0])
		if strings.HasSuffix(name, "_KEY") || strings.HasSuffix(name, "_TOKEN") ||
			strings.HasSuffix(name, "_SECRET") || strings.HasSuffix(name, "_PASSWORD") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// killTree stops the command and its children. On Windows killing only the
// shell would leave child processes (e.g. go test) running.
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if runtime.GOOS == "windows" {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		return nil
	}
	return cmd.Process.Kill()
}
