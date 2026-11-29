package tools

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// psOrSh picks a command for the shell bash uses.
func psOrSh(ps, sh string) string {
	if runtime.GOOS == "windows" {
		return ps
	}
	return sh
}

func TestBackgroundJobOutputAndStop(t *testing.T) {
	env := newEnv(t)
	t.Cleanup(env.StopJobs)
	cmd := psOrSh(
		`Write-Output 'ready'; $i = 0; while ($true) { $i++; Write-Output "tick $i"; Start-Sleep -Milliseconds 300 }`,
		`echo ready; i=0; while true; do i=$((i+1)); echo "tick $i"; sleep 0.3; done`)
	r := run(t, env, "bash", map[string]any{"command": cmd, "background": true})
	if r.IsError || !strings.HasPrefix(r.Output, "started job1 (running") || !strings.Contains(r.Output, "ready") ||
		!strings.Contains(r.Output, `{"job": "job1"}`) {
		t.Fatalf("start: %+v", r)
	}
	if env.RunningJobs() != 1 {
		t.Errorf("running = %d", env.RunningJobs())
	}

	// New output only: "ready" was already shown.
	time.Sleep(800 * time.Millisecond)
	r = run(t, env, "bash", map[string]any{"job": "job1"})
	body := strings.SplitN(r.Output, "\n", 2)[1] // after the header, which repeats the command
	if r.IsError || strings.Contains(body, "ready") || !strings.Contains(body, "tick") {
		t.Errorf("read: %q", r.Output)
	}

	r = run(t, env, "bash", map[string]any{"job": "job1", "stop": true})
	if !strings.HasPrefix(r.Output, "stopped job1 (exited") || env.RunningJobs() != 0 {
		t.Errorf("stop: %q (running %d)", r.Output, env.RunningJobs())
	}
	if r := run(t, env, "bash", map[string]any{"job": "job9"}); !r.IsError || !strings.Contains(r.Output, "job1 (exited)") {
		t.Errorf("unknown job: %q", r.Output)
	}
}

func TestBackgroundJobThatExits(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, "bash", map[string]any{"command": psOrSh("Write-Output done; exit 3", "echo done; exit 3"), "background": true})
	if !strings.Contains(r.Output, "exited with code 3") || !strings.Contains(r.Output, "done") ||
		strings.Contains(r.Output, "still running") {
		t.Errorf("exit: %q", r.Output)
	}
}

func TestBackgroundServerCanBeTried(t *testing.T) {
	// The done criterion: start a server, then reach it from a separate call.
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	env := newEnv(t)
	t.Cleanup(env.StopJobs)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	writeFile(t, env, "go.mod", "module srv\n\ngo 1.21\n")
	writeFile(t, env, "main.go", fmt.Sprintf(`package main

import ("fmt"; "net/http")

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello") })
	fmt.Println("listening")
	http.ListenAndServe("127.0.0.1:%d", nil)
}
`, port))
	exe := filepath.Join(env.Workdir, "srv.exe")
	build := exec.Command("go", "build", "-o", exe, ".")
	build.Dir = env.Workdir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	_ = os.Chmod(exe, 0o755)
	r := run(t, env, "bash", map[string]any{"command": psOrSh(`& "`+exe+`"`, `"`+exe+`"`), "background": true})
	if !strings.Contains(r.Output, "listening") {
		t.Fatalf("start: %q", r.Output)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		t.Fatalf("server not reachable: %v", err)
	}
	resp.Body.Close()

	// Stopping ocak's jobs kills the server process itself, not only the shell.
	env.StopJobs()
	time.Sleep(300 * time.Millisecond)
	if _, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", port)); err == nil {
		t.Error("server still answers after StopJobs: the process leaked")
	}
}

func TestJobLimitAndDescribe(t *testing.T) {
	env := newEnv(t)
	t.Cleanup(env.StopJobs)
	// Prints at once, so starting it does not wait the full jobStartWait.
	long := psOrSh("Write-Output up; Start-Sleep -Seconds 30", "echo up; sleep 30")
	for i := 0; i < maxJobs; i++ {
		if r := run(t, env, "bash", map[string]any{"command": long, "background": true}); r.IsError {
			t.Fatalf("job %d: %q", i+1, r.Output)
		}
	}
	r := run(t, env, "bash", map[string]any{"command": long, "background": true})
	if !r.IsError || !strings.Contains(r.Output, "the limit") {
		t.Errorf("limit: %q", r.Output)
	}
	b := bashTool{}
	for args, want := range map[string]string{
		`{"job":"job2"}`:                              "bash output of job2",
		`{"job":"job2","stop":true}`:                  "bash stop job2",
		`{"command":"npm run dev","background":true}`: "bash (background) npm run dev",
	} {
		var a map[string]any
		if err := json.Unmarshal([]byte(args), &a); err != nil {
			t.Fatal(err)
		}
		if got := b.Describe(a); got != want {
			t.Errorf("describe %s = %q, want %q", args, got, want)
		}
	}
	if !IsJobQuery("bash", map[string]any{"job": "job1"}) || IsJobQuery("bash", map[string]any{"job": "job1", "command": "ls"}) {
		t.Error("IsJobQuery")
	}
}
