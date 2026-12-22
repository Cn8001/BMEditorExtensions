// Package proc runs programs: one at a time in a Runner, with their output
// as it comes and an input to write to.
package proc

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	ErrRunning    = errors.New("already running")
	ErrNotRunning = errors.New("nothing is running")
)

// Command is what to run. Env is added to the process's own.
type Command struct {
	Argv []string
	Dir  string
	Env  []string
}

// Runner runs one command at a time.
type Runner struct {
	mu    sync.Mutex
	cmd   *exec.Cmd
	stdin io.WriteCloser
	what  string
}

// Start runs c in the background, as what. out gets the output as it is
// written, in pieces: a prompt has no line end to wait for. done gets the end.
func (r *Runner) Start(c Command, what string, out func(stream, text string), done func(error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil {
		return fmt.Errorf("%w: %s", ErrRunning, r.what)
	}
	cmd := exec.Command(c.Argv[0], c.Argv[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	Group(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	wait, err := StartPiped(cmd, out)
	if err != nil {
		return err
	}
	r.cmd, r.what, r.stdin = cmd, what, stdin
	go func() {
		err := wait()
		r.mu.Lock()
		r.cmd, r.what, r.stdin = nil, "", nil
		r.mu.Unlock()
		done(err)
	}()
	return nil
}

// StartPiped starts cmd with its output going to out. wait answers once it
// has ended and its output is read; a child left behind that still holds
// the output is not waited for long.
func StartPiped(cmd *exec.Cmd, out func(stream, text string)) (wait func() error, err error) {
	cmd.WaitDelay = 2 * time.Second
	stdout, stderr := &pieces{stream: "stdout", out: out}, &pieces{stream: "stderr", out: out}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() error {
		err := cmd.Wait()
		stdout.flush()
		stderr.flush()
		if errors.Is(err, exec.ErrWaitDelay) {
			err = nil
		}
		return err
	}, nil
}

// pieces passes text on as it comes, without cutting a character in two.
type pieces struct {
	stream string
	out    func(stream, text string)
	mu     sync.Mutex
	rest   []byte
}

func (p *pieces) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data := append(p.rest, b...)
	cut := len(data)
	for i := 1; i < utf8.UTFMax && i <= len(data); i++ {
		if c := data[len(data)-i]; utf8.RuneStart(c) {
			if c >= utf8.RuneSelf && !utf8.FullRune(data[len(data)-i:]) {
				cut = len(data) - i
			}
			break
		}
	}
	p.rest = append([]byte(nil), data[cut:]...)
	if cut > 0 {
		p.out(p.stream, string(data[:cut]))
	}
	return len(b), nil
}

func (p *pieces) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.rest) > 0 {
		p.out(p.stream, string(p.rest))
		p.rest = nil
	}
}

// Running is what runs, or "".
func (r *Runner) Running() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.what
}

// Input writes to the program's standard input; end closes it.
func (r *Runner) Input(text string, end bool) error {
	r.mu.Lock()
	in := r.stdin
	r.mu.Unlock()
	if in == nil {
		return ErrNotRunning
	}
	if _, err := io.WriteString(in, text); err != nil {
		return err
	}
	if end {
		return in.Close()
	}
	return nil
}

// Stop interrupts the program, then kills it and everything it started if
// it has not ended after grace.
func (r *Runner) Stop(grace time.Duration) {
	r.mu.Lock()
	cmd := r.cmd
	r.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	if grace > 0 && Interrupt(cmd) {
		for end := time.Now().Add(grace); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			r.mu.Lock()
			gone := r.cmd != cmd
			r.mu.Unlock()
			if gone {
				return
			}
		}
	}
	Kill(cmd)
}
