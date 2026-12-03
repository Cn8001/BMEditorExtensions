//go:build !windows

package build

import (
	"errors"

	"bmeditor-c/internal/model"
	"sync"
	"testing"
	"time"
)

func TestRunner_StreamsLinesAndRunsOneAtATime(t *testing.T) {
	// Arrange
	var r Runner
	var mu sync.Mutex
	var got []Line
	done := make(chan error, 1)
	line := func(l Line) { mu.Lock(); got = append(got, l); mu.Unlock() }

	// Act
	err := r.Start(model.Exec{Program: "sh", Dir: t.TempDir(), Args: []string{"-c", "echo out; echo err >&2; sleep 5"}}, "run", line, func(err error) { done <- err })
	second := r.Start(model.Exec{Program: "sh", Dir: t.TempDir(), Args: []string{"-c", "true"}}, "build", line, func(error) {})
	time.Sleep(200 * time.Millisecond)
	r.Stop()
	end := <-done

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(second, ErrRunning) {
		t.Errorf("second Start = %v, want ErrRunning", second)
	}
	if end == nil {
		t.Error("a stopped run ended without an error")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 {
		t.Errorf("lines = %+v, want out and err", got)
	}
	if r.Running() != "" {
		t.Errorf("Running = %q after the end", r.Running())
	}
}

func TestRunner_PassesTheEnvironment(t *testing.T) {
	// Arrange
	var r Runner
	var got []Line
	done := make(chan error, 1)

	// Act
	err := r.Start(model.Exec{Program: "sh", Args: []string{"-c", "echo $BMX_C_TEST"}, Env: []string{"BMX_C_TEST=yes"}}, "run",
		func(l Line) { got = append(got, l) }, func(err error) { done <- err })
	if err != nil {
		t.Fatal(err)
	}
	end := <-done

	// Assert
	if end != nil || len(got) != 1 || got[0].Text != "yes" {
		t.Fatalf("lines %+v, end %v", got, end)
	}
}
