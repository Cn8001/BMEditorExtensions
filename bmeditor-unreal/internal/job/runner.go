package job

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

var ErrRunning = errors.New("a job is running already")

// Line is one line the job wrote, on stdout or stderr.
type Line struct {
	Stream string `json:"stream"`
	Text   string `json:"text"`
}

// Runner runs one command at a time: Unreal Build Tool and AutomationTool
// each allow only one of themselves.
type Runner struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	what string
}

// Start runs bin with args in dir, in the background: each line goes to
// line, and done gets the end.
func (r *Runner) Start(bin, dir, what string, args []string, line func(Line), done func(error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil {
		return fmt.Errorf("%w: %s", ErrRunning, r.what)
	}
	cmd := command(bin, args)
	cmd.Dir = dir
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

// batchLine is the command line that runs a batch file. cmd.exe drops the
// first and last quote of a line that has more than two, so C:\Program Files
// with a project in My Game would run C:\Program; /s and a pair of quotes
// around it all keep the rest as it is.
func batchLine(shell, bin string, args []string) string {
	var b strings.Builder
	b.WriteString(`"` + shell + `" /d /s /c ""` + bin + `"`)
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " \t&|<>^()") {
			end := len(a) - len(strings.TrimRight(a, `\`)) // a \ before a quote escapes it
			a = `"` + a + strings.Repeat(`\`, end) + `"`
		}
		b.WriteString(" " + a)
	}
	return b.String() + `"`
}

func lines(rd io.Reader, stream string, line func(Line)) {
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line(Line{Stream: stream, Text: strings.TrimRight(sc.Text(), "\r")})
	}
}

// Running is what runs, or "" when nothing does.
func (r *Runner) Running() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.what
}

// Stop ends the command and what it started: a batch file starts dotnet, which
// starts compilers and the editor.
func (r *Runner) Stop() {
	r.mu.Lock()
	cmd := r.cmd
	r.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		kill(cmd)
	}
}
