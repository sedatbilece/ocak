package telemetry

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestParseLine(t *testing.T) {
	idx, s, err := parseLine("0, NVIDIA GeForce RTX 4060 Ti, 94, 6592, 8188, 61.06, 120.5")
	if err != nil || idx != 0 {
		t.Fatal(idx, err)
	}
	if s.Util != 94 || s.MemUsedMB != 6592 || s.MemTotalMB != 8188 || s.TempC != 61.06 || s.PowerW != 120.5 {
		t.Errorf("stats = %+v", s)
	}
	if s.ShortName() != "RTX 4060 Ti" || s.MemFree() != 1596 {
		t.Errorf("short=%q free=%d", s.ShortName(), s.MemFree())
	}

	// Laptop GPUs often cannot report power; some cannot report temperature.
	_, s, err = parseLine("1, NVIDIA GeForce RTX 3050 Laptop GPU, 3, 500, 4096, [N/A], [N/A]")
	if err != nil || s.TempC != -1 || s.PowerW != -1 {
		t.Errorf("N/A fields: %+v %v", s, err)
	}
	for _, bad := range []string{"", "garbage", "0, x, 1, 2, , 4, 5"} {
		if _, _, err := parseLine(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// TestWatchRealGPU runs against the machine's GPU when nvidia-smi exists.
func TestWatchRealGPU(t *testing.T) {
	if testing.Short() {
		t.Skip("starts nvidia-smi")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, _, err := Watch(ctx, 500*time.Millisecond)
	if errors.Is(err, ErrNoNvidiaSMI) {
		t.Skip("no nvidia-smi on this machine")
	}
	if err != nil {
		t.Fatal(err)
	}
	var got []GPUStats
	timeout := time.After(5 * time.Second)
	for len(got) < 2 {
		select {
		case s := <-ch:
			got = append(got, s)
		case <-timeout:
			t.Fatalf("only %d samples in 5s", len(got))
		}
	}
	t.Logf("%s: %d%% · %d/%d MiB · %.0f°C · %.1f W", got[0].ShortName(), got[0].Util, got[0].MemUsedMB, got[0].MemTotalMB, got[0].TempC, got[0].PowerW)
	if gap := got[1].At.Sub(got[0].At); gap < 300*time.Millisecond || gap > 2*time.Second {
		t.Errorf("samples %v apart, want ~500ms", gap)
	}
	cancel()
	// The process stops and the channel closes.
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("channel did not close after cancel")
		}
	}
}
