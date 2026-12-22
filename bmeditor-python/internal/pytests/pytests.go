// Package pytests finds and runs a project's tests, with pytest or
// unittest, and hears each result as it comes.
package pytests

import (
	"bufio"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/runconf"
	"bmeditor-python/internal/settings"
)

//go:embed bmtests.py
var script []byte

type Test struct {
	ID   string `json:"id"` // path::Class::name
	File string `json:"file"`
	Line int    `json:"line"`
}

// Event is what the script tells: tests, start, result or broken.
type Event struct {
	Event   string  `json:"event"`
	ID      string  `json:"id,omitempty"`
	Tests   []Test  `json:"tests,omitempty"`
	Outcome string  `json:"outcome,omitempty"` // passed, failed or skipped
	Seconds float64 `json:"seconds,omitempty"`
	Message string  `json:"message,omitempty"`
	Text    string  `json:"text,omitempty"`
	Line    int     `json:"line,omitempty"` // where it failed, in the test's file
}

// ErrNoPytest is pytest asked for and not installed.
var ErrNoPytest = errors.New("pytest is not installed in this environment")

// Framework is pytest or unittest: the setting, else pytest where it is
// installed. A project that is set up for pytest is not run as unittest.
func Framework(setting, root string, i interp.Interpreter) (string, error) {
	if setting == "unittest" {
		return "unittest", nil
	}
	if i.Pytest {
		return "pytest", nil
	}
	if setting == "pytest" || configured(root) {
		return "", ErrNoPytest
	}
	return "unittest", nil
}

func configured(root string) bool {
	for _, n := range []string{"pytest.ini", "conftest.py", "tests/conftest.py", "test/conftest.py"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(n))); err == nil {
			return true
		}
	}
	b, _ := os.ReadFile(filepath.Join(root, "pyproject.toml"))
	return strings.Contains(string(b), "[tool.pytest")
}

// Launch is the tests with those ids (all when none) as a program. collect
// only finds them. data is where the script is kept.
func Launch(data, framework, root string, ids []string, collect bool, i interp.Interpreter) (runconf.Launch, error) {
	dir := filepath.Join(data, "scripts")
	path := filepath.Join(dir, "bmtests.py")
	if err := settings.WriteFile(path, script); err != nil {
		return runconf.Launch{}, err
	}
	l := runconf.Launch{Python: i.Path, Dir: root, Env: runconf.BaseEnv(i), Title: "Tests"}
	if framework == "unittest" {
		l.Mode, l.What, l.Args = "program", path, []string{"run"}
		if collect {
			l.Args[0] = "collect"
		}
		l.Args = append(l.Args, ids...)
		return l, nil
	}
	l.Mode, l.What = "module", "pytest"
	l.Args = []string{"-p", "bmtests"}
	if collect {
		l.Args = append(l.Args, "--collect-only", "-q")
	}
	l.Args = append(l.Args, ids...)
	pythonpath := dir
	if have := os.Getenv("PYTHONPATH"); have != "" {
		pythonpath += string(os.PathListSeparator) + have
	}
	l.Env = append(l.Env, "PYTHONPATH="+pythonpath)
	return l, nil
}

// Listener hears one run's events.
type Listener struct {
	Env string // for the program, NAME=value

	l    net.Listener
	mu   sync.Mutex
	conn net.Conn
	done chan struct{}
}

// Listen takes the one connection that knows the token.
func Listen(event func(Event)) (*Listener, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(raw)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	t := &Listener{l: l, done: make(chan struct{}), Env: fmt.Sprintf("BMEDITOR_TESTS=%d:%s", l.Addr().(*net.TCPAddr).Port, token)}
	go func() {
		defer close(t.done)
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			r := bufio.NewReader(c)
			if hello, err := r.ReadString('\n'); err != nil || strings.TrimSpace(hello) != token {
				c.Close()
				continue
			}
			l.Close()
			t.mu.Lock()
			t.conn = c
			t.mu.Unlock()
			dec := json.NewDecoder(r)
			for {
				var e Event
				if dec.Decode(&e) != nil {
					c.Close()
					return
				}
				event(e)
			}
		}
	}()
	return t, nil
}

// Wait is called once the program has ended: what it sent is read, and
// nothing more is listened for.
func (t *Listener) Wait() {
	t.l.Close()
	select {
	case <-t.done:
	case <-time.After(3 * time.Second): // a child left behind holds it open
		t.Close()
	}
}

// Close stops listening at once.
func (t *Listener) Close() {
	t.l.Close()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn != nil {
		t.conn.Close()
	}
}
