// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

package fans

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"ilo-fan-webui/internal/ilo"
)

type fakeReader struct {
	mu        sync.Mutex
	responses []ilo.Fans
	errs      []error
	calls     int
}

func (r *fakeReader) Fans(ctx context.Context) (ilo.Fans, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	index := r.calls
	r.calls++
	if index < len(r.errs) && r.errs[index] != nil {
		return nil, r.errs[index]
	}
	if index >= len(r.responses) {
		if len(r.responses) == 0 {
			return nil, errors.New("no fake response")
		}
		index = len(r.responses) - 1
	}
	return r.responses[index], nil
}

type fakeRunner struct {
	mu       sync.Mutex
	commands []string
	calls    int
	err      error
}

func (r *fakeRunner) RunAll(ctx context.Context, commands []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	r.commands = append(r.commands, commands...)
	return r.err
}

func TestApplySendsCommandsInFanOrder(t *testing.T) {
	initial := ilo.Fans{
		{Name: "Fan 1", Reading: 30},
		{Name: "Fan 2", Reading: 40},
		{Name: "Fan 3", Reading: 50},
	}
	updated := ilo.Fans{
		{Name: "Fan 1", Reading: 15},
		{Name: "Fan 2", Reading: 40},
		{Name: "Fan 3", Reading: 80},
	}
	reader := &fakeReader{responses: []ilo.Fans{initial, updated}}
	runner := &fakeRunner{}
	service := NewService(reader, runner, Options{
		MinSpeed:     10,
		PollInterval: time.Millisecond,
		WaitTimeout:  time.Second,
	})

	got, err := service.Apply(context.Background(), map[string]int{"Fan 3": 80, "Fan 1": 15})
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}

	wantCommands := []string{
		"fan p 0 max 39",
		"fan p 0 min 255",
		"fan p 2 max 204",
		"fan p 2 min 255",
	}
	if len(runner.commands) != len(wantCommands) {
		t.Fatalf("commands = %v, want %v", runner.commands, wantCommands)
	}
	for i := range wantCommands {
		if runner.commands[i] != wantCommands[i] {
			t.Errorf("command[%d] = %q, want %q", i, runner.commands[i], wantCommands[i])
		}
	}
	if runner.calls != 1 {
		t.Errorf("RunAll calls = %d, want 1", runner.calls)
	}
	if len(got) != len(updated) || got[0] != updated[0] || got[2] != updated[2] {
		t.Errorf("returned fans = %v, want %v", got, updated)
	}
}

func TestApplyWaitsForReadingsToConverge(t *testing.T) {
	initial := ilo.Fans{{Name: "Fan 1", Reading: 30}}
	stillRamping := ilo.Fans{{Name: "Fan 1", Reading: 40}}
	converged := ilo.Fans{{Name: "Fan 1", Reading: 50}}
	reader := &fakeReader{responses: []ilo.Fans{initial, stillRamping, converged}}
	runner := &fakeRunner{}
	service := NewService(reader, runner, Options{
		MinSpeed:     10,
		PollInterval: time.Millisecond,
		WaitTimeout:  time.Second,
	})

	got, err := service.Apply(context.Background(), map[string]int{"Fan 1": 50})
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if got[0].Reading != 50 {
		t.Errorf("reading = %d, want 50", got[0].Reading)
	}
	if reader.calls != 3 {
		t.Errorf("Fans calls = %d, want 3", reader.calls)
	}
}

func TestApplyAllSkipsUnchangedFans(t *testing.T) {
	initial := ilo.Fans{
		{Name: "Fan 1", Reading: 30},
		{Name: "Fan 2", Reading: 50},
	}
	converged := ilo.Fans{
		{Name: "Fan 1", Reading: 50},
		{Name: "Fan 2", Reading: 50},
	}
	reader := &fakeReader{responses: []ilo.Fans{initial, converged}}
	runner := &fakeRunner{}
	service := NewService(reader, runner, Options{MinSpeed: 10, PollInterval: time.Millisecond, WaitTimeout: time.Second})

	if _, err := service.ApplyAll(context.Background(), 50); err != nil {
		t.Fatalf("ApplyAll() error = %v", err)
	}

	want := []string{"fan p 0 max 128", "fan p 0 min 255"}
	if len(runner.commands) != len(want) {
		t.Fatalf("commands = %v, want %v", runner.commands, want)
	}
	for i := range want {
		if runner.commands[i] != want[i] {
			t.Errorf("command[%d] = %q, want %q", i, runner.commands[i], want[i])
		}
	}
}

func TestApplyNoChangesSkipsSSH(t *testing.T) {
	initial := ilo.Fans{{Name: "Fan 1", Reading: 50}}
	reader := &fakeReader{responses: []ilo.Fans{initial}}
	runner := &fakeRunner{}
	service := NewService(reader, runner, Options{MinSpeed: 10, PollInterval: time.Millisecond, WaitTimeout: time.Second})

	got, err := service.Apply(context.Background(), map[string]int{"Fan 1": 50})
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if runner.calls != 0 {
		t.Errorf("RunAll calls = %d, want 0", runner.calls)
	}
	if reader.calls != 1 {
		t.Errorf("Fans calls = %d, want 1", reader.calls)
	}
	if len(got) != 1 || got[0].Reading != 50 {
		t.Errorf("fans = %v, want initial fans", got)
	}
}

func TestApplyValidation(t *testing.T) {
	initial := ilo.Fans{{Name: "Fan 1", Reading: 30}}
	tests := []struct {
		name    string
		speeds  map[string]int
		wantErr error
	}{
		{
			name:    "unknown fan",
			speeds:  map[string]int{"Fan 9": 50},
			wantErr: ErrUnknownFan,
		},
		{
			name:    "below minimum",
			speeds:  map[string]int{"Fan 1": 9},
			wantErr: ErrSpeedOutOfRange,
		},
		{
			name:    "above 100",
			speeds:  map[string]int{"Fan 1": 101},
			wantErr: ErrSpeedOutOfRange,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reader := &fakeReader{responses: []ilo.Fans{initial}}
			runner := &fakeRunner{}
			service := NewService(reader, runner, Options{MinSpeed: 10, PollInterval: time.Millisecond, WaitTimeout: time.Second})

			_, err := service.Apply(context.Background(), tc.speeds)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Apply() error = %v, want %v", err, tc.wantErr)
			}
			if runner.calls != 0 {
				t.Errorf("RunAll calls = %d, want 0", runner.calls)
			}
		})
	}
}

func TestApplyAllValidation(t *testing.T) {
	reader := &fakeReader{responses: []ilo.Fans{{{Name: "Fan 1", Reading: 30}}}}
	runner := &fakeRunner{}
	service := NewService(reader, runner, Options{MinSpeed: 10, PollInterval: time.Millisecond, WaitTimeout: time.Second})

	if _, err := service.ApplyAll(context.Background(), 9); !errors.Is(err, ErrSpeedOutOfRange) {
		t.Fatalf("ApplyAll() error = %v, want ErrSpeedOutOfRange", err)
	}
	if reader.calls != 0 {
		t.Errorf("Fans calls = %d, want 0 for invalid speed", reader.calls)
	}
}

func TestApplyRunnerError(t *testing.T) {
	reader := &fakeReader{responses: []ilo.Fans{{{Name: "Fan 1", Reading: 30}}}}
	runner := &fakeRunner{err: errors.New("ssh failed")}
	service := NewService(reader, runner, Options{MinSpeed: 10, PollInterval: time.Millisecond, WaitTimeout: time.Second})

	_, err := service.Apply(context.Background(), map[string]int{"Fan 1": 50})
	if err == nil || !strings.Contains(err.Error(), "run fan commands") {
		t.Fatalf("Apply() error = %v, want wrapped runner error", err)
	}
}

func TestApplyTimesOutWaiting(t *testing.T) {
	initial := ilo.Fans{{Name: "Fan 1", Reading: 30}}
	neverConverges := ilo.Fans{{Name: "Fan 1", Reading: 40}}
	reader := &fakeReader{responses: []ilo.Fans{initial, neverConverges}}
	runner := &fakeRunner{}
	service := NewService(reader, runner, Options{
		MinSpeed:     10,
		PollInterval: time.Millisecond,
		WaitTimeout:  20 * time.Millisecond,
	})

	_, err := service.Apply(context.Background(), map[string]int{"Fan 1": 50})
	if err == nil || !strings.Contains(err.Error(), "wait for fan speeds") {
		t.Fatalf("Apply() error = %v, want timeout error", err)
	}
}

func TestApplyReaderError(t *testing.T) {
	reader := &fakeReader{errs: []error{errors.New("rest failed")}}
	runner := &fakeRunner{}
	service := NewService(reader, runner, Options{MinSpeed: 10})

	_, err := service.Apply(context.Background(), map[string]int{"Fan 1": 50})
	if err == nil || !strings.Contains(err.Error(), "read fan speeds") {
		t.Fatalf("Apply() error = %v, want read error", err)
	}
}

func TestFanSpeedConversion(t *testing.T) {
	tests := []struct {
		speed int
		raw   string
	}{
		{speed: 0, raw: "0"},
		{speed: 1, raw: "3"},
		{speed: 10, raw: "26"},
		{speed: 15, raw: "39"},
		{speed: 50, raw: "128"},
		{speed: 99, raw: "253"},
		{speed: 100, raw: "255"},
	}
	for _, tc := range tests {
		commands := fanCommands(2, tc.speed)
		wantMax := "fan p 2 max " + tc.raw
		if commands[0] != wantMax {
			t.Errorf("fanCommands(2, %d)[0] = %q, want %q", tc.speed, commands[0], wantMax)
		}
		if commands[1] != "fan p 2 min 255" {
			t.Errorf("fanCommands(2, %d)[1] = %q, want fan p 2 min 255", tc.speed, commands[1])
		}
	}
}
