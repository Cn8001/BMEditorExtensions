package gdbdap

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"bmeditor-c/internal/toolchain"
)

func TestArgs_TheScriptBeforeTheInterpreter(t *testing.T) {
	// Act
	with := Args("/data/gdb/children.py", []string{"-nx"})
	without := Args("", nil)

	// Assert
	if want := []string{"-iex", "source /data/gdb/children.py", "-i", "dap", "-nx"}; !reflect.DeepEqual(with, want) {
		t.Fatalf("with a script %q", with)
	}
	if want := []string{"-i", "dap"}; !reflect.DeepEqual(without, want) {
		t.Fatalf("without %q", without)
	}
}

func TestWrite_WritesTheScriptAndRewritesAnOldOne(t *testing.T) {
	// Arrange
	dir := filepath.Join(t.TempDir(), "gdb")

	// Act
	path, err := Write(dir)
	if err == nil {
		err = os.WriteFile(path, []byte("# an older script"), 0o644)
	}
	again, err2 := Write(dir)

	// Assert
	if err != nil || err2 != nil || again != path {
		t.Fatal(err, err2, path, again)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, script) {
		t.Fatalf("%s holds %q", path, got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("%s holds %d files, want children.py alone", dir, len(entries))
	}
}

// A vector of millions: stock GDB reads every element of it to count them
// when it shows the locals, and again when the editor opens it.
const bigVector = `#include <vector>
int main() {
    std::vector<int> v(3000000);
    for (int i = 0; i < 3000000; i++) v[i] = i * 2;
    return v[3]; // stop
}
`

func TestGDB_ShowsAndOpensAVectorOfMillionsAtOnce(t *testing.T) {
	// Arrange
	if toolchain.Debugger() != "gdb" {
		t.Skip("gdb 14 or newer is not installed")
	}
	gpp, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	dir := t.TempDir()
	src, program := filepath.Join(dir, "big.cpp"), filepath.Join(dir, "big")
	if err := os.WriteFile(src, []byte(bigVector), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(gpp, "-g", "-O0", "-o", program, src).CombinedOutput(); err != nil {
		t.Skipf("g++ cannot build with the C++ library here: %v\n%s", err, out)
	}
	path, err := Write(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	// -nx: the user's own gdbinit stays out, so "print elements" is 200.
	d := startDAP(t, Args(path, []string{"-nx"}))
	d.call("initialize", map[string]any{"adapterID": "gdb", "supportsVariablePaging": true})
	// The breakpoint before the launch: GDB runs the program at launch.
	d.call("setBreakpoints", map[string]any{"source": map[string]any{"path": src}, "breakpoints": []any{map[string]any{"line": 5}}})
	d.send("launch", map[string]any{"program": program, "cwd": dir})
	d.send("configurationDone", map[string]any{})
	thread := int(d.event("stopped")["threadId"].(float64))
	frames := d.call("stackTrace", map[string]any{"threadId": thread})["stackFrames"].([]any)
	frame := frames[0].(map[string]any)["id"]
	locals := 0
	for _, s := range d.call("scopes", map[string]any{"frameId": frame})["scopes"].([]any) {
		if s := s.(map[string]any); s["name"] == "Locals" {
			locals = int(s["variablesReference"].(float64))
		}
	}

	// Act
	vars := d.call("variables", map[string]any{"variablesReference": locals})["variables"].([]any)
	var v map[string]any
	for _, x := range vars {
		if x := x.(map[string]any); x["name"] == "v" {
			v = x
		}
	}
	if v == nil {
		t.Fatalf("no v among the locals %v", vars)
	}
	ref := v["variablesReference"]
	page := d.call("variables", map[string]any{"variablesReference": ref, "start": 0, "count": 3})["variables"].([]any)
	all := d.call("variables", map[string]any{"variablesReference": ref})["variables"].([]any)

	// Assert
	if _, counted := v["indexedVariables"]; counted {
		t.Errorf("v has a count, which GDB reads every element for: %v", v)
	}
	if len(page) != 3 || page[2].(map[string]any)["value"] != "4" {
		t.Errorf("v from 0, 3 of them: %v", page)
	}
	if len(all) != 200 {
		t.Errorf("v with no range has %d elements, want \"print elements\" (200)", len(all))
	}
}

// Plain C locals, which the editor asks for a page of 100 at a time: GDB
// fails a range past the last child, and the editor showed no variables.
const locals = `struct P { int x, y; };
int main(void) {
    int a = 5;
    struct P p = {1, 2};
    int arr[3] = {7, 8, 9};
    return a + p.x + arr[0]; // stop
}
`

func TestGDB_AnswersAPageLongerThanTheChildren(t *testing.T) {
	// Arrange
	if toolchain.Debugger() != "gdb" {
		t.Skip("gdb 14 or newer is not installed")
	}
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src, program := filepath.Join(dir, "locals.c"), filepath.Join(dir, "locals")
	if err := os.WriteFile(src, []byte(locals), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(gcc, "-g", "-O0", "-o", program, src).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	path, err := Write(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	d := startDAP(t, Args(path, []string{"-nx"}))
	d.call("initialize", map[string]any{"adapterID": "gdb", "supportsVariablePaging": true})
	// The breakpoint before the launch: GDB runs the program at launch.
	d.call("setBreakpoints", map[string]any{"source": map[string]any{"path": src}, "breakpoints": []any{map[string]any{"line": 6}}})
	d.send("launch", map[string]any{"program": program, "cwd": dir})
	d.send("configurationDone", map[string]any{})
	thread := int(d.event("stopped")["threadId"].(float64))
	frames := d.call("stackTrace", map[string]any{"threadId": thread})["stackFrames"].([]any)
	frame := frames[0].(map[string]any)["id"]
	scope := 0
	for _, s := range d.call("scopes", map[string]any{"frameId": frame})["scopes"].([]any) {
		if s := s.(map[string]any); s["name"] == "Locals" {
			scope = int(s["variablesReference"].(float64))
		}
	}
	page := func(ref any) []any {
		return d.call("variables", map[string]any{"variablesReference": ref, "start": 0, "count": 100})["variables"].([]any)
	}

	// Act
	vars := page(scope)
	byName := map[string]map[string]any{}
	for _, v := range vars {
		v := v.(map[string]any)
		byName[v["name"].(string)] = v
	}
	if byName["p"] == nil || byName["arr"] == nil {
		t.Fatalf("locals %v", vars)
	}
	p, arr := page(byName["p"]["variablesReference"]), page(byName["arr"]["variablesReference"])
	past := d.call("variables", map[string]any{"variablesReference": byName["arr"]["variablesReference"], "start": 3, "count": 100})["variables"].([]any)

	// Assert
	if len(vars) != 3 || byName["a"]["value"] != "5" {
		t.Errorf("locals %v", vars)
	}
	if len(p) != 2 || len(arr) != 3 || arr[2].(map[string]any)["value"] != "9" {
		t.Errorf("p %v, arr %v", p, arr)
	}
	if len(past) != 0 {
		t.Errorf("arr from its end %v", past)
	}
}

// dap is gdb -i dap with a deadline on every answer: a request that hangs
// fails the test where it would hold it.
type dap struct {
	t   *testing.T
	in  io.Writer
	out chan map[string]any
	seq int
}

func startDAP(t *testing.T, args []string) *dap {
	t.Helper()
	cmd := exec.Command(toolchain.Find("", "gdb"), args...)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	d := &dap{t: t, in: in, out: make(chan map[string]any, 64)}
	go func() {
		defer close(d.out)
		r := bufio.NewReader(out)
		for {
			length := 0
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				line = strings.TrimSpace(line)
				if line == "" {
					break
				}
				if v, ok := strings.CutPrefix(strings.ToLower(line), "content-length:"); ok {
					length, _ = strconv.Atoi(strings.TrimSpace(v))
				}
			}
			body := make([]byte, length)
			if _, err := io.ReadFull(r, body); err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(body, &m) == nil {
				d.out <- m
			}
		}
	}()
	return d
}

func (d *dap) send(command string, args any) int {
	d.t.Helper()
	d.seq++
	body, _ := json.Marshal(map[string]any{"seq": d.seq, "type": "request", "command": command, "arguments": args})
	if _, err := fmt.Fprintf(d.in, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
		d.t.Fatal(err)
	}
	return d.seq
}

func (d *dap) wait(what string, match func(map[string]any) bool) map[string]any {
	d.t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case m, ok := <-d.out:
			if !ok {
				d.t.Fatalf("gdb ended before %s", what)
			}
			if match(m) {
				return m
			}
		case <-deadline:
			d.t.Fatalf("no %s in 20s: gdb hangs", what)
		}
	}
}

func (d *dap) call(command string, args any) map[string]any {
	d.t.Helper()
	seq := d.send(command, args)
	m := d.wait("answer to "+command, func(m map[string]any) bool {
		return m["type"] == "response" && m["request_seq"] == float64(seq)
	})
	if m["success"] != true {
		d.t.Fatalf("%s: %v", command, m["message"])
	}
	body, _ := m["body"].(map[string]any)
	return body
}

func (d *dap) event(name string) map[string]any {
	d.t.Helper()
	m := d.wait(name+" event", func(m map[string]any) bool { return m["type"] == "event" && m["event"] == name })
	body, _ := m["body"].(map[string]any)
	return body
}
