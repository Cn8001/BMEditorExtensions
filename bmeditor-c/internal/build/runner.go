// Package build runs a provider's commands, and the programs they make,
// one at a time, and reads their output as problems.
package build

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"

	"bmeditor-c/internal/model"
)

// ErrRunning is a start while something runs: a build must not write the
// program a run holds, as in Visual Studio.
var ErrRunning = errors.New("already running")

// Line is one line the command wrote, on stdout or stderr.
type Line struct {
	Stream string `json:"stream"`
	Text   string `json:"text"`
}

// Runner runs one command at a time.
type Runner struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	what string
}

// Start runs e in the background, as what ("build", "run"...): each line
// goes to line, and done gets the end.
func (r *Runner) Start(e model.Exec, what string, line func(Line), done func(error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil {
		return fmt.Errorf("%w: %s", ErrRunning, r.what)
	}
	cmd := exec.Command(e.Program, e.Args...)
	cmd.Dir = e.Dir
	if len(e.Env) > 0 {
		cmd.Env = append(os.Environ(), e.Env...)
	}
	group(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("start %s: %w", what, err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("start %s: %w", what, err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", what, err)
	}
	r.cmd, r.what = cmd, what
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); lines(stdout, "stdout", line) }()
	go func() { defer wg.Done(); lines(stderr, "stderr", line) }()
	go func() {
		wg.Wait()
		err := cmd.Wait()
		r.mu.Lock()
		if r.cmd == cmd {
			r.cmd, r.what = nil, ""
		}
		r.mu.Unlock()
		done(err)
	}()
	return nil
}

func lines(rd io.Reader, stream string, line func(Line)) {
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line(Line{Stream: stream, Text: strings.TrimRight(sc.Text(), "\r")})
	}
	if err := sc.Err(); err != nil {
		// A line too long: say so, and read the rest, or the command would
		// block on a full pipe.
		line(Line{Stream: stream, Text: "(output cut: " + err.Error() + ")"})
		_, _ = io.Copy(io.Discard, rd)
	}
}

// Running is what runs, or "" when nothing does.
func (r *Runner) Running() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.what
}

// Stop ends the command and everything it started.
func (r *Runner) Stop() {
	r.mu.Lock()
	cmd := r.cmd
	r.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		kill(cmd)
	}
}
