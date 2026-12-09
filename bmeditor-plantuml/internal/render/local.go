package render

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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

// command is how PlantUML is run: the jar with Java, or the plantuml
// command on the PATH.
func command(c Config) ([]string, error) {
	if c.With != "jar" {
		p, err := exec.LookPath("plantuml")
		if err != nil {
			return nil, ErrNoPlantUML
		}
		return []string{p}, nil
	}
	if c.Jar == "" {
		return nil, fmt.Errorf("no plantuml.jar: set it in Settings")
	}
	if _, err := os.Stat(c.Jar); err != nil {
		return nil, fmt.Errorf("plantuml.jar: %w", err)
	}
	java, err := findJava()
	if err != nil {
		return nil, err
	}
	return []string{java, "-Djava.awt.headless=true", "-jar", c.Jar}, nil
}

// findJava is JAVA_HOME's java, else the one on the PATH.
func findJava() (string, error) {
	if home := os.Getenv("JAVA_HOME"); home != "" {
		for _, name := range []string{"java", "java.exe"} {
			if p := filepath.Join(home, "bin", name); fileExists(p) {
				return p, nil
			}
		}
	}
	if p, err := exec.LookPath("java"); err == nil {
		return p, nil
	}
	return "", errors.New("no Java to run plantuml.jar: install it, or set JAVA_HOME")
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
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
