package pytests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/testkit"
)

func runTests(t *testing.T, framework, root string, ids []string, collect bool, i interp.Interpreter) (map[string]Event, []Test, string) {
	t.Helper()
	results, tests := map[string]Event{}, []Test{}
	l, err := Listen(func(e Event) {
		switch e.Event {
		case "tests":
			tests = e.Tests
		case "result", "broken":
			results[strings.TrimPrefix(e.ID, root+string(filepath.Separator))] = e
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	launch, err := Launch(t.TempDir(), framework, root, ids, collect, i)
	if err != nil {
		t.Fatal(err)
	}
	c := launch.Command()
	cmd := exec.Command(c.Argv[0], c.Argv[1:]...)
	cmd.Dir, cmd.Env = c.Dir, append(append(os.Environ(), c.Env...), l.Env)
	out, _ := cmd.CombinedOutput()
	l.Wait()
	return results, tests, string(out)
}

func root(t *testing.T) string {
	r, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPytest(t *testing.T) {
	t.Parallel()
	r := root(t)
	i := testkit.Venv(t, r, "pytest")
	if f, err := Framework("auto", r, i); f != "pytest" || err != nil {
		t.Fatalf("%s, %v", f, err)
	}
	testkit.Write(t, r, map[string]string{
		"tests/test_a.py": "import pytest\n\ndef test_ok():\n    print('seen')\n\nclass TestC:\n    def test_no(self):\n        x = 1\n        assert x == 2\n\n@pytest.mark.parametrize('n', [1, 2])\ndef test_p(n):\n    assert n == 1\n\n@pytest.mark.skip(reason='later')\ndef test_s(): pass\n",
		"test_broken.py":  "import nothing_here\n",
	})
	_, tests, out := runTests(t, "pytest", r, nil, true, i)
	if len(tests) != 5 && len(tests) != 0 { // pytest may not finish a collection with errors
		t.Errorf("%d tests: %v\n%s", len(tests), tests, out)
	}
	a := filepath.Join(r, "tests", "test_a.py")
	res, tests, out := runTests(t, "pytest", r, []string{a}, false, i)
	if len(tests) != 5 || tests[0].Line != 3 || tests[0].ID != a+"::test_ok" {
		t.Errorf("tests %v\n%s", tests, out)
	}
	want := map[string]string{"test_ok": "passed", "TestC::test_no": "failed", "test_p[1]": "passed", "test_p[2]": "failed", "test_s": "skipped"}
	for n, outcome := range want {
		if e := res[filepath.Join("tests", "test_a.py")+"::"+n]; e.Outcome != outcome {
			t.Errorf("%s: %+v", n, e)
		}
	}
	if e := res[filepath.Join("tests", "test_a.py")+"::TestC::test_no"]; e.Line != 9 || !strings.Contains(e.Message, "assert 1 == 2") {
		t.Errorf("failure %+v", e)
	}
	if res, _, _ := runTests(t, "pytest", r, []string{a + "::TestC::test_no"}, false, i); len(res) != 1 {
		t.Errorf("one test asked for, %v ran", res)
	}
	if res, _, _ := runTests(t, "pytest", r, nil, false, i); res["test_broken.py"].Event != "broken" {
		t.Errorf("a broken file: %v", res)
	}
}

func TestUnittest(t *testing.T) {
	t.Parallel()
	r := root(t)
	i := testkit.Venv(t, r)
	if f, err := Framework("auto", r, i); f != "unittest" || err != nil {
		t.Fatalf("%s, %v", f, err)
	}
	if _, err := Framework("pytest", r, i); err != ErrNoPytest {
		t.Errorf("pytest without pytest: %v", err)
	}
	testkit.Write(t, r, map[string]string{
		"calc.py":            "def add(a, b): return a + b\n",
		"tests/test_calc.py": "import unittest\nfrom calc import add\n\nclass Calc(unittest.TestCase):\n    def test_add(self):\n        self.assertEqual(add(1, 2), 3)\n    def test_no(self):\n        self.assertEqual(add(1, 2), 4)\n    @unittest.skip('later')\n    def test_s(self): pass\n",
	})
	res, tests, out := runTests(t, "unittest", r, nil, false, i)
	at := filepath.Join("tests", "test_calc.py") + "::Calc::"
	if len(tests) != 3 || res[at+"test_add"].Outcome != "passed" || res[at+"test_s"].Outcome != "skipped" {
		t.Errorf("tests %v, results %v\n%s", tests, res, out)
	}
	if e := res[at+"test_no"]; e.Outcome != "failed" || e.Line != 8 || !strings.Contains(e.Message, "3 != 4") {
		t.Errorf("failure %+v", e)
	}
	if res, _, _ := runTests(t, "unittest", r, []string{filepath.Join(r, at+"test_add")}, false, i); len(res) != 1 {
		t.Errorf("one test asked for, %v ran", res)
	}
}
