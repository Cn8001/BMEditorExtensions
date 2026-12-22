package lldbdap

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"bmeditor-c/internal/frame"
	"bmeditor-c/internal/settings"
	"bmeditor-c/internal/toolchain"
)

// The test binary is the adapter too: run with BMX_LLDB_DAP it is c-host
// lldb.
func TestMain(m *testing.M) {
	if os.Getenv("BMX_LLDB_DAP") == "1" {
		if err := Run(nil); err != nil {
			_, _ = os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestLLDB debugs a program of modules named as Unreal's with the real
// lldb-dap: launched, its module not loaded yet when the breakpoints go.
func TestLLDB_DebugsAModuleWithScopedBreakpoints(t *testing.T) {
	cxx, err := exec.LookPath("g++")
	if runtime.GOOS != "linux" || err != nil || toolchain.LLDBDAP() == "" {
		t.Skip("needs Linux, g++ and lldb-dap")
	}

	// Arrange
	root := write(t, t.TempDir(), map[string]string{
		"Game.uproject":             "{}",
		"Source/Game/Game.Build.cs": "",
		"Source/Game/Shared.h":      "inline int twice(int x) {\n  return x * 2;\n}\n",
		"Source/Game/Game.cpp":      "#include \"Shared.h\"\nint add(int a, int b) {\n  int c = a + b;\n  c += twice(a);\n  return c;\n}\n",
		"Main/main.cpp":             "#include <unistd.h>\nint add(int, int);\nint main() {\n  int t = 0;\n  for (int i = 0; i < 100000; i++) {\n    t += add(i, 1);\n    usleep(5000);\n  }\n  return t;\n}\n",
	})
	build := func(args ...string) {
		t.Helper()
		cmd := exec.Command(cxx, append([]string{"-g", "-O0"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	build("-shared", "-fPIC", "-o", "libUnrealEditor-Game.so", filepath.Join(root, "Source/Game/Game.cpp"))
	build("-o", "UnrealEditor", filepath.Join(root, "Main/main.cpp"), "-L.", "-lUnrealEditor-Game", "-Wl,-rpath,"+root)
	data := t.TempDir()
	if err := settings.Save(filepath.Join(data, "extension-data", "c"), root, settings.Defaults()); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "BMX_LLDB_DAP=1", "BMEDITOR_DATA="+data, "GORACE=atexit_sleep_ms=0")
	cmd.Stderr = os.Stderr
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	e := &peer{t: t, to: frame.NewWriter(in), msgs: make(chan map[string]any, 10000)}
	go e.read(bufio.NewReader(out))
	t.Cleanup(func() {
		_ = in.Close()
		timer := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
		_ = cmd.Wait()
		timer.Stop()
	})
	cpp, h := filepath.Join(root, "Source/Game/Game.cpp"), filepath.Join(root, "Source/Game/Shared.h")
	frameAt := func(stop map[string]any) (thread any, id any, line any) {
		t.Helper()
		frames := e.call("stackTrace", map[string]any{"threadId": stop["threadId"], "levels": 2})["stackFrames"].([]any)
		f := frames[0].(map[string]any)
		return stop["threadId"], f["id"], f["line"]
	}

	// Act: break on main and in the module.
	// As the editor sends it: lldb-dap 21 refuses one without pathFormat.
	e.call("initialize", map[string]any{
		"clientID": "bmeditor", "clientName": "bmeditor", "adapterID": "c/lldb", "linesStartAt1": true, "columnsStartAt1": true, "pathFormat": "path",
		"supportsVariableType": true, "supportsVariablePaging": true, "supportsRunInTerminalRequest": false,
	})
	launched := e.send("launch", map[string]any{"program": filepath.Join(root, "UnrealEditor"), "cwd": root})
	e.output("symbols.load-on-demand true")
	e.next("initialized", func(m map[string]any) bool { return m["event"] == "initialized" })
	e.call("setBreakpoints", source(cpp, map[string]any{"line": 3, "condition": "a == 2"}))
	e.call("setFunctionBreakpoints", map[string]any{"breakpoints": []any{map[string]any{"name": "main"}}})
	e.send("configurationDone", nil)
	_, _, line := frameAt(e.event("stopped"))
	if line != 4.0 {
		t.Fatalf("stopped on main at line %v", line)
	}
	_ = launched
	thread := e.send("threads", nil)
	threads := e.answer(thread)["threads"].([]any)
	id := threads[0].(map[string]any)["id"]
	e.call("continue", map[string]any{"threadId": id})
	id, frameID, line := frameAt(e.event("stopped"))
	if line != 3.0 {
		t.Fatalf("stopped in the module at line %v", line)
	}
	a := e.call("evaluate", map[string]any{"expression": "a", "frameId": frameID, "context": "watch"})["result"]
	if a != "2" {
		t.Fatalf("a is %v", a)
	}

	// Step, then change the breakpoints with the program stopped.
	e.call("next", map[string]any{"threadId": id})
	if _, _, line = frameAt(e.event("stopped")); line != 4.0 {
		t.Fatalf("stepped to line %v", line)
	}
	if b := first(t, e.call("setBreakpoints", source(cpp, map[string]any{"line": 5, "logMessage": "c={c}"}))); b["verified"] != true {
		t.Fatalf("logpoint %v", b)
	}
	e.call("continue", map[string]any{"threadId": id})
	e.output("c=7") // 2+1, and twice(2)
	e.output("c=10")

	// And with it running: in a header, after which the logpoint goes.
	if b := first(t, e.call("setBreakpoints", source(h, map[string]any{"line": 2}))); b["verified"] != true {
		t.Fatalf("in the header %v", b)
	}
	if _, _, line = frameAt(e.event("stopped")); line != 2.0 {
		t.Fatalf("stopped in the header at line %v", line)
	}
	e.call("disconnect", map[string]any{"terminateDebuggee": true})
}
