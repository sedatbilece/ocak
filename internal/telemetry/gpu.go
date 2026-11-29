// Package telemetry watches the GPU for the status bar (PLAN.md L5, 7.3).
package telemetry

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// GPUStats is one sample of the first NVIDIA GPU.
type GPUStats struct {
	Name       string
	Util       int     // percent
	MemUsedMB  int     // MiB, all processes
	MemTotalMB int     // MiB
	TempC      float64 // -1 if unknown
	PowerW     float64 // -1 if unknown
	At         time.Time
}

// MemFree returns free VRAM in MiB.
func (s GPUStats) MemFree() int { return s.MemTotalMB - s.MemUsedMB }

// ShortName drops the vendor prefix: "NVIDIA GeForce RTX 4060 Ti" → "RTX 4060 Ti".
func (s GPUStats) ShortName() string {
	n := s.Name
	for _, p := range []string{"NVIDIA ", "GeForce "} {
		n = strings.TrimPrefix(n, p)
	}
	return n
}

// gpuQuery is the nvidia-smi field list, in the order parseLine expects.
const gpuQuery = "index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw"

// ErrNoNvidiaSMI means nvidia-smi is not installed (no NVIDIA GPU or driver).
var ErrNoNvidiaSMI = errors.New("nvidia-smi not found")

// parseLine parses one csv,noheader,nounits line of gpuQuery. Fields the
// driver cannot report come back as "[N/A]" or "N/A".
func parseLine(line string) (index int, s GPUStats, err error) {
	f := strings.Split(line, ",")
	if len(f) != 7 {
		return 0, s, fmt.Errorf("nvidia-smi: unexpected line %q", line)
	}
	for i := range f {
		f[i] = strings.TrimSpace(f[i])
	}
	num := func(v string) (float64, bool) {
		x, err := strconv.ParseFloat(v, 64)
		return x, err == nil
	}
	idx, ok := num(f[0])
	if !ok {
		return 0, s, fmt.Errorf("nvidia-smi: bad index in %q", line)
	}
	s.Name = f[1]
	if v, ok := num(f[2]); ok {
		s.Util = int(v)
	}
	if v, ok := num(f[3]); ok {
		s.MemUsedMB = int(v)
	}
	if v, ok := num(f[4]); ok {
		s.MemTotalMB = int(v)
	}
	s.TempC, s.PowerW = -1, -1
	if v, ok := num(f[5]); ok {
		s.TempC = v
	}
	if v, ok := num(f[6]); ok {
		s.PowerW = v
	}
	if s.MemTotalMB == 0 {
		return 0, s, fmt.Errorf("nvidia-smi: no memory total in %q", line)
	}
	return int(idx), s, nil
}

// QueryOnce returns a single sample of GPU 0.
func QueryOnce(ctx context.Context) (GPUStats, error) {
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return GPUStats{}, ErrNoNvidiaSMI
	}
	out, err := exec.CommandContext(ctx, path, "--query-gpu="+gpuQuery, "--format=csv,noheader,nounits").Output()
	if err != nil {
		return GPUStats{}, fmt.Errorf("nvidia-smi: %w", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if idx, s, err := parseLine(line); err == nil && idx == 0 {
			s.At = time.Now()
			return s, nil
		}
	}
	return GPUStats{}, fmt.Errorf("nvidia-smi: no GPU 0 in output")
}

// Watch starts one long-running nvidia-smi that prints a sample every
// interval (cheaper than a new process each time, PLAN.md 7.3) and sends
// GPU 0's samples on the returned channel. The channel closes when ctx is
// cancelled or nvidia-smi exits; the error explains why it stopped early.
func Watch(ctx context.Context, interval time.Duration) (<-chan GPUStats, <-chan error, error) {
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return nil, nil, ErrNoNvidiaSMI
	}
	ms := interval.Milliseconds()
	if ms < 500 {
		ms = 500
	}
	cmd := exec.CommandContext(ctx, path, "--query-gpu="+gpuQuery, "--format=csv,noheader,nounits", "-lms", strconv.FormatInt(ms, 10))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("nvidia-smi: %w", err)
	}
	out := make(chan GPUStats)
	errc := make(chan error, 1)
	go func() {
		defer close(out)
		defer close(errc)
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			idx, s, err := parseLine(sc.Text())
			if err != nil || idx != 0 {
				continue
			}
			s.At = time.Now()
			select {
			case out <- s:
			case <-ctx.Done():
				_ = cmd.Wait()
				return
			}
		}
		if err := cmd.Wait(); err != nil && ctx.Err() == nil {
			errc <- fmt.Errorf("nvidia-smi stopped: %w", err)
		}
	}()
	return out, errc, nil
}
