package prof

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/runconf"
	"bmeditor-python/internal/testkit"
)

func python(t *testing.T) interp.Interpreter {
	i, err := interp.Pick(testkit.Context(t), t.TempDir(), "")
	if err != nil {
		t.Skip(err)
	}
	return i
}

func measure(t *testing.T, mode, source string, stopAfter time.Duration) *Profile {
	t.Helper()
	dir := t.TempDir()
	script, err := Script(dir)
	if err != nil {
		t.Fatal(err)
	}
	testkit.Write(t, dir, map[string]string{"app.py": source})
	i, out := python(t), filepath.Join(dir, "out.json")
	c := runconf.Launch{Python: i.Path, Mode: "program", What: filepath.Join(dir, "app.py"), Args: []string{"x"}, Dir: dir}.Wrapped(script, mode, out, "200")
	cmd := exec.Command(c.Argv[0], c.Argv[1:]...)
	cmd.Dir = dir
	if stopAfter > 0 {
		time.AfterFunc(stopAfter, func() { _ = os.WriteFile(out+".stop", nil, 0o644) })
	}
	text, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	p, err := Read(out)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *Profile) own() map[string]int {
	out := map[string]int{}
	for _, n := range p.Nodes {
		out[p.Frames[n[1]].Name] += n[2]
	}
	return out
}

func TestSamplesFindTheHotFunction(t *testing.T) {
	t.Parallel()
	p := measure(t, "cpu", `
import sys, time
assert sys.argv[1] == "x" and __name__ == "__main__"
def hot(end):
    n = 0
    while time.perf_counter() < end:
        n += 1
def cold(end):
    while time.perf_counter() < end: pass
def work():
    t = time.perf_counter()
    hot(t + 0.8)
    cold(t + 1.0)
work()
`, 0)
	own := p.own()
	if p.Samples < 50 || own["hot"] < p.Samples/2 || own["cold"] == 0 || own["cold"] > own["hot"] {
		t.Errorf("%d samples: %v", p.Samples, own)
	}
	for _, f := range p.Frames {
		if strings.Contains(f.File, "bmprof") || strings.Contains(f.File, "runpy") {
			t.Errorf("the profiler shows itself: %v", f)
		}
	}
	if len(p.Lines) == 0 || p.Nodes[0][0] != -1 {
		t.Errorf("lines %v, first node %v", p.Lines, p.Nodes[0])
	}
}

func TestStopKeepsTheProfile(t *testing.T) {
	t.Parallel()
	p := measure(t, "cpu", "def serve():\n    while True: sum(range(1000))\nserve()\n", 1200*time.Millisecond)
	if !p.Stopped || p.own()["serve"] == 0 {
		t.Errorf("stopped %v: %v", p.Stopped, p.own())
	}
}

func TestMemoryFindsTheAllocationAtThePeak(t *testing.T) {
	t.Parallel()
	p := measure(t, "mem", `
import time
def load():
    big = [bytes(1000) for _ in range(20000)]
    time.sleep(0.4)
    return len(big)
load()
keep = "x" * 3000000
`, 0)
	if p.Peak < 20_000_000 || p.End > 10_000_000 {
		t.Errorf("peak %d, end %d", p.Peak, p.End)
	}
	if len(p.AtPeak) == 0 || p.AtPeak[0].Line != 4 || filepath.Base(p.AtPeak[0].File) != "app.py" {
		t.Errorf("at the peak: %v", p.AtPeak[:min(3, len(p.AtPeak))])
	}
	if len(p.AtEnd) == 0 || p.AtEnd[0].Line != 8 {
		t.Errorf("at the end: %v", p.AtEnd[:min(3, len(p.AtEnd))])
	}
}

func TestFromSpy(t *testing.T) {
	p := FromSpy("<module> (/a/x.py:9);work (/a/x.py:3) 7\n<module> (/a/x.py:9);work (/a/x.py:5) 3\nbad\n", 100)
	if p.Samples != 10 || len(p.Frames) != 2 || len(p.Nodes) != 2 || p.Nodes[1] != [3]int{0, 1, 10} || p.Frames[1].Line != 3 {
		t.Errorf("%+v", p)
	}
	if len(p.Lines) != 3 || p.Lines[0] != [4]int{0, 9, 0, 10} || p.Lines[1] != [4]int{1, 3, 7, 7} {
		t.Errorf("lines %v", p.Lines)
	}
}

// py-spy may record a child of the test's own process only when it is
// py-spy's own child, so where the system forbids it the help is tested.
func TestPySpyAttach(t *testing.T) {
	t.Parallel()
	kit := testkit.Tools(t)
	spy, err := kit.PySpy(testkit.Context(t), testkit.Quiet)
	if err != nil {
		t.Fatal(err)
	}
	prog := exec.Command(python(t).Path, "-c", "def spin():\n    while True: sum(range(1000))\nspin()")
	if err := prog.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = prog.Process.Kill(); _ = prog.Wait() }()
	time.Sleep(300 * time.Millisecond)
	out := filepath.Join(t.TempDir(), "spy.txt")
	args := SpyArgs(prog.Process.Pid, 1, 100, out)
	text, err := exec.Command(spy, args...).CombinedOutput()
	if err != nil {
		if SpyHelp(string(text), "py-spy "+strconv.Itoa(prog.Process.Pid)) == "" {
			t.Errorf("no help for: %s", text)
		}
		t.Skipf("the system does not allow it: %s", text)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if p := FromSpy(string(b), 100); p.own()["spin"] == 0 {
		t.Errorf("%s", b)
	}
}
