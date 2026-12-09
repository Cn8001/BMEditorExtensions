package render

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// local is a PlantUML the renderer runs as a small web server (its
// -picoweb), on a port of 127.0.0.1 only.
type local struct {
	cmd  *exec.Cmd
	url  string
	done chan struct{}
}

// command is how PlantUML is run: the jar with Java, else the plantuml
// command on the PATH.
func command(c Config) ([]string, error) {
	if c.Jar != "" {
		if _, err := os.Stat(c.Jar); err != nil {
			return nil, fmt.Errorf("plantuml.jar: %w", err)
		}
		java := c.Java
		if java == "" {
			java = "java"
		}
		if _, err := exec.LookPath(java); err != nil {
			return nil, fmt.Errorf("no Java to run plantuml.jar (%s): install it, or set its path in Settings", java)
		}
		return []string{java, "-Djava.awt.headless=true", "-jar", c.Jar}, nil
	}
	if p, err := exec.LookPath("plantuml"); err == nil {
		return []string{p}, nil
	}
	return nil, ErrNoPlantUML
}

func startLocal(c Config) (*local, error) {
	argv, err := command(c)
	if err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(argv[0], append(argv[1:], "-picoweb:"+strconv.Itoa(port)+":127.0.0.1")...)
	cmd.Dir = c.Dir
	cmd.SysProcAttr = sysProcAttr()
	var out tail
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start PlantUML: %w", err)
	}
	l := &local{cmd: cmd, url: "http://127.0.0.1:" + strconv.Itoa(port) + "/plantuml", done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(l.done) }()

	// Java takes a second or two to listen.
	addr := "127.0.0.1:" + strconv.Itoa(port)
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		select {
		case <-l.done:
			return nil, fmt.Errorf("PlantUML stopped: %s", out.String())
		case <-time.After(150 * time.Millisecond):
		}
		if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			conn.Close()
			return l, nil
		}
	}
	l.stop()
	return nil, fmt.Errorf("PlantUML did not start in 30s: %s", out.String())
}

func (l *local) alive() bool {
	select {
	case <-l.done:
		return false
	default:
		return true
	}
}

func (l *local) stop() {
	if l.alive() {
		killTree(l.cmd)
		<-l.done
	}
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// tail keeps the last of what PlantUML printed, to say why it stopped.
type tail struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
	if t.buf.Len() > 4096 {
		t.buf.Next(t.buf.Len() - 4096)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(t.buf.String())
}
