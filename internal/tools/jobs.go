package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

// Background bash jobs (ARAC-ADAYLARI.md F): bash with background=true
// starts the command and returns an id; bash with job=<id> shows the output
// written since the last look, and with stop=true ends it. Jobs outlive the
// turn but not ocak: StopJobs runs on exit and kills every process tree.

const (
	maxJobs       = 4
	jobStartWait  = 4 * time.Second // first look at a new job's output
	jobReadWait   = 3 * time.Second // wait for new output when there is none
	jobBufferSize = 256 << 10       // output kept per job; older output is dropped
)

type job struct {
	id      string
	command string
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	started time.Time
	done    chan struct{}

	mu      sync.Mutex
	out     []byte
	dropped int // bytes dropped from the front of out
	read    int // absolute offset the model has seen
	code    int
	err     error
	changed chan struct{} // closed and replaced on every write
}

func (j *job) Write(p []byte) (int, error) {
	j.mu.Lock()
	j.out = append(j.out, p...)
	if over := len(j.out) - jobBufferSize; over > 0 {
		j.out = append([]byte(nil), j.out[over:]...)
		j.dropped += over
	}
	close(j.changed)
	j.changed = make(chan struct{})
	j.mu.Unlock()
	return len(p), nil
}

func (j *job) running() bool {
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

// unread returns output not yet shown and marks it as seen.
func (j *job) unread() (text string, skipped int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	start := j.read - j.dropped
	if start < 0 {
		skipped, start = -start, 0
	}
	text = string(j.out[start:])
	j.read = j.dropped + len(j.out)
	return text, skipped
}

func (j *job) hasUnread() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.dropped+len(j.out) > j.read
}

// wait blocks until the job writes, exits, d passes or ctx ends.
func (j *job) wait(ctx context.Context, d time.Duration) {
	j.mu.Lock()
	ch := j.changed
	j.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ch:
		// Let a burst of output arrive together.
		time.Sleep(150 * time.Millisecond)
	case <-j.done:
	case <-t.C:
	case <-ctx.Done():
	}
}

type jobTable struct {
	mu   sync.Mutex
	jobs map[string]*job
	next int
}

func (e *Env) jobTable() *jobTable {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.jobs == nil {
		e.jobs = &jobTable{jobs: map[string]*job{}}
	}
	return e.jobs
}

// startJob runs command in the background and returns its first output.
func (e *Env) startJob(ctx context.Context, command string) Result {
	t := e.jobTable()
	t.mu.Lock()
	running := 0
	for _, j := range t.jobs {
		if j.running() {
			running++
		}
	}
	if running >= maxJobs {
		t.mu.Unlock()
		return errorf("%d background jobs are running (the limit); stop one with {\"job\": \"<id>\", \"stop\": true} first. %s", running, e.jobList())
	}
	t.next++
	id := fmt.Sprintf("job%d", t.next)
	jctx, cancel := context.WithCancel(context.Background()) // outlives the turn
	j := &job{id: id, command: command, cancel: cancel, started: time.Now(),
		done: make(chan struct{}), changed: make(chan struct{})}
	cmd := shellCommand(jctx, command)
	cmd.Dir = e.Workdir
	cmd.Env = filteredEnv(os.Environ())
	cmd.Stdout, cmd.Stderr = j, j
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = 3 * time.Second
	j.cmd = cmd
	if err := cmd.Start(); err != nil {
		t.mu.Unlock()
		cancel()
		return errorf("could not start the command: %v", err)
	}
	t.jobs[id] = j
	t.mu.Unlock()

	go func() {
		err := cmd.Wait()
		var exitErr *exec.ExitError
		j.mu.Lock()
		switch {
		case errors.As(err, &exitErr):
			j.code = exitErr.ExitCode()
		case err != nil:
			j.err = err
		}
		j.mu.Unlock()
		close(j.done)
		cancel()
	}()

	j.wait(ctx, jobStartWait)
	for j.running() && !j.hasUnread() && ctx.Err() == nil && time.Since(j.started) < jobStartWait {
		j.wait(ctx, jobStartWait-time.Since(j.started))
	}
	res := e.jobReport(j, "started "+id)
	res.Summary = id + " · " + res.Summary
	return res
}

// readJob shows a job's new output, or stops it.
func (e *Env) readJob(ctx context.Context, id string, stop bool) Result {
	t := e.jobTable()
	t.mu.Lock()
	j := t.jobs[strings.TrimSpace(id)]
	t.mu.Unlock()
	if j == nil {
		return errorf("there is no background job %q. %s", id, e.jobList())
	}
	if stop {
		if j.running() {
			j.cancel()
			select {
			case <-j.done:
			case <-time.After(5 * time.Second):
			}
		}
		return e.jobReport(j, "stopped "+j.id)
	}
	if j.running() && !j.hasUnread() {
		j.wait(ctx, jobReadWait)
	}
	return e.jobReport(j, j.id)
}

// jobReport renders a job's state and its unread output.
func (e *Env) jobReport(j *job, head string) Result {
	text, skipped := j.unread()
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	state := "running " + time.Since(j.started).Round(time.Second).String()
	if !j.running() {
		j.mu.Lock()
		state = fmt.Sprintf("exited with code %d", j.code)
		if j.err != nil {
			state = "ended: " + j.err.Error()
		}
		j.mu.Unlock()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s): %s\n", head, state, firstLine(j.command))
	if skipped > 0 {
		fmt.Fprintf(&b, "[%d bytes of older output were dropped]\n", skipped)
	}
	if text == "" {
		b.WriteString("(no new output)")
	} else {
		b.WriteString(e.truncateMiddle(text))
	}
	if j.running() {
		fmt.Fprintf(&b, "\n[still running; {\"job\": %q} shows new output, add \"stop\": true to end it]", j.id)
	}
	return Result{Output: b.String(), Summary: state}
}

// jobList names the known jobs, for error messages.
func (e *Env) jobList() string {
	t := e.jobTable()
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.jobs) == 0 {
		return "No jobs were started."
	}
	var ids []string
	for id, j := range t.jobs {
		s := id + " (exited)"
		if j.running() {
			s = id + " (running)"
		}
		ids = append(ids, s+": "+firstLine(j.command))
	}
	sort.Strings(ids)
	return "Jobs: " + strings.Join(ids, "; ")
}

// RunningJobs returns how many background jobs are running.
func (e *Env) RunningJobs() int {
	t := e.jobTable()
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, j := range t.jobs {
		if j.running() {
			n++
		}
	}
	return n
}

// StopJobs kills every background job and waits briefly for them to end.
// It runs when ocak exits, so no process is left behind.
func (e *Env) StopJobs() {
	t := e.jobTable()
	t.mu.Lock()
	var all []*job
	for _, j := range t.jobs {
		all = append(all, j)
	}
	t.mu.Unlock()
	for _, j := range all {
		j.cancel()
	}
	deadline := time.After(5 * time.Second)
	for _, j := range all {
		select {
		case <-j.done:
		case <-deadline:
			return
		}
	}
}
