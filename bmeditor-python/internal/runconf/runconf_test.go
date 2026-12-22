package runconf

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/testkit"
)

func TestSplit(t *testing.T) {
	got, err := Split(`a "b c" 'd "e' f\ g ""`)
	if err != nil || !slices.Equal(got, []string{"a", "b c", `d "e`, "f g", ""}) {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := Split(`"open`); err == nil {
		t.Error("an open quote was taken")
	}
}

func TestDotenv(t *testing.T) {
	got := Dotenv("# x\nexport A=1\nB=\"two words\"\nC='$A'\n\nD=4 # note\nbad\n")
	if !slices.Equal(got, []string{"A=1", "B=two words", "C=$A", "D=4"}) {
		t.Errorf("%q", got)
	}
}

func TestFindsFrameworksAndTasks(t *testing.T) {
	root := t.TempDir()
	testkit.Write(t, root, map[string]string{
		"main.py":        "from fastapi import FastAPI\napp = FastAPI()\n",
		"manage.py":      "import django\n",
		"pyproject.toml": "[project]\nname='x'\n[project.scripts]\nserve='main:app'\n",
	})
	all, err := All(root)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, c := range all {
		kinds[c.Kind] = c.Target
	}
	if kinds["fastapi"] != "main:app" || kinds["django"] == "" || kinds["script"] != "main:app" {
		t.Errorf("%+v", all)
	}
	own := Config{Name: "Mine", Kind: "module", Target: "x"}
	if err := Save(root, []Config{own}); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(root); err != nil || len(got) != 1 || got[0].Target != "x" {
		t.Errorf("%v, %v", got, err)
	}
}

func TestResolve(t *testing.T) {
	root := t.TempDir()
	testkit.Write(t, root, map[string]string{"app.py": "", "manage.py": "", ".env": "A=1\nB=2\n"})
	i := interp.Interpreter{Path: "/py"}
	argv := func(c Config, p Purpose) string {
		t.Helper()
		l, err := Resolve(c, root, filepath.Join(root, "app.py"), i, p)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		return strings.ReplaceAll(strings.Join(l.Command().Argv, " "), root+string(filepath.Separator), "")
	}
	for _, c := range []struct {
		c    Config
		p    Purpose
		want string
	}{
		{CurrentFile, Run, "app.py"},
		{Config{Kind: "file", Target: "app.py", Args: "a 'b c'", PythonArgs: "-X dev"}, Run, "-X dev app.py a b c"},
		{Config{Kind: "django", Target: "manage.py"}, Debug, "manage.py runserver --noreload"},
		{Config{Kind: "fastapi", Target: "main:app"}, Run, "-m uvicorn main:app --reload"},
		{Config{Kind: "fastapi", Target: "main:app", Args: "--reload --port 1"}, Debug, "-m uvicorn main:app --port 1"},
		{Config{Kind: "flask", Target: "app"}, Run, "-m flask --app app --debug run"},
	} {
		if got := argv(c.c, c.p); !strings.HasSuffix(got, " "+c.want) {
			t.Errorf("%+v: %s", c.c, got)
		}
	}
	l, err := Resolve(Config{Kind: "file", Target: "app.py", EnvFile: ".env", Env: []string{"B=3"}}, root, "", i, Debug)
	if err != nil {
		t.Fatal(err)
	}
	if env := l.DebugArgs(true)["env"].(map[string]string); env["A"] != "1" || env["B"] != "3" {
		t.Errorf("env %v", env)
	}
	if _, err := Resolve(Config{Kind: "command", Target: "ls"}, root, "", i, Debug); err == nil {
		t.Error("a shell command was debugged")
	}
}
