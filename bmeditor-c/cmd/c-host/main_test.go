package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bmeditor-c/bmext/host"
	"bmeditor-c/internal/build"
	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/debug"
	"bmeditor-c/internal/settings"
)

type note struct {
	method string
	params json.RawMessage
}

type backend struct {
	t     *testing.T
	c     *host.Client
	notes chan note
	data  string
}

// connect starts the backend on folder, as the editor does, with its data
// folder in a temporary one.
func connect(t *testing.T, folder, data string) *backend {
	t.Helper()
	s := host.New()
	register(s, &state{data: data})
	toServer, fromClient := io.Pipe()
	toClient, fromServer := io.Pipe()
	go func() {
		_ = s.Serve(t.Context(), toServer, fromServer)
		fromServer.Close()
	}()
	t.Cleanup(func() { fromClient.Close() })
	b := &backend{t: t, notes: make(chan note, 1000), data: data}
	b.c = host.NewClient(toClient, fromClient, func(method string, params json.RawMessage) {
		b.notes <- note{method, params}
	})
	if _, err := b.c.Call(t.Context(), "initialize", host.Context{Folder: folder}); err != nil {
		t.Fatal(err)
	}
	return b
}

func call[T any](b *backend, method string, params any) T {
	b.t.Helper()
	raw, err := b.c.Call(b.t.Context(), method, params)
	if err != nil {
		b.t.Fatalf("%s: %v", method, err)
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		b.t.Fatalf("%s: %v", method, err)
	}
	return v
}

// job reads notifications up to c/exit.
func (b *backend) job() (notes []note, exit map[string]string) {
	b.t.Helper()
	for {
		select {
		case n := <-b.notes:
			notes = append(notes, n)
			if n.method == "c/exit" {
				_ = json.Unmarshal(n.params, &exit)
				return notes, exit
			}
		case <-time.After(2 * time.Minute):
			b.t.Fatalf("no c/exit; got %v", notes)
		}
	}
}

func output(notes []note) string {
	var out []string
	for _, n := range notes {
		if n.method == "c/output" {
			var l build.Line
			_ = json.Unmarshal(n.params, &l)
			out = append(out, l.Text)
		}
	}
	return strings.Join(out, "\n")
}

func copyFixture(t *testing.T, name string) string {
	t.Helper()
	src, _ := filepath.Abs(filepath.Join("..", "..", "testdata", name))
	root := filepath.Join(t.TempDir(), name)
	if err := os.CopyFS(root, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	return root
}

func need(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
}

func TestWorkspace_ASolutionAndItsDatabase(t *testing.T) {
	// Arrange
	folder, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "vs-solution"))
	b := connect(t, folder, t.TempDir())

	// Act
	ws := call[workspaceAnswer](b, "workspace", nil)

	// Assert
	if ws.Workspace.System != "msbuild" || ws.Workspace.Startup != "Game" || ws.Workspace.Active.Name != "Debug" {
		t.Fatalf("workspace %s startup %q active %v", ws.Workspace.System, ws.Workspace.Startup, ws.Workspace.Active)
	}
	if !ws.Changed {
		t.Error("the first database is a change")
	}
	cmds, err := compdb.Read(filepath.Join(settings.Folder(b.data, folder), compdb.Name))
	if err != nil || len(cmds) == 0 {
		t.Fatalf("database %d, %v", len(cmds), err)
	}
	saved := settings.Load(b.data, folder)
	if saved.HeaderInsertion != "never" {
		t.Fatalf("the language server's settings %+v", saved)
	}
}

func TestSetConfiguration_KeptForTheNextStart(t *testing.T) {
	// Arrange
	folder, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "vs-solution"))
	data := t.TempDir()
	b := connect(t, folder, data)

	// Act
	picked := call[workspaceAnswer](b, "setConfiguration", map[string]string{"configuration": "Release", "platform": "x64"})
	startup := call[workspaceAnswer](b, "setStartup", map[string]string{"target": "Core"})
	again := call[workspaceAnswer](connect(t, folder, data), "workspace", nil)

	// Assert
	if picked.Workspace.Active.Label() != "Release|x64" || !picked.Changed {
		t.Fatalf("picked %v, changed %v", picked.Workspace.Active, picked.Changed)
	}
	if startup.Workspace.Startup != "Core" {
		t.Fatalf("startup %q", startup.Workspace.Startup)
	}
	if again.Workspace.Active.Label() != "Release|x64" || again.Workspace.Startup != "Core" {
		t.Fatalf("after a restart %v %q", again.Workspace.Active, again.Workspace.Startup)
	}
	if _, err := os.Stat(filepath.Join(folder, picksFile)); err == nil {
		t.Fatal("the picks were written into the project")
	}
}

func TestJobs_BuildAndRunAMakeProject(t *testing.T) {
	// Arrange
	need(t, "make", "gcc")
	root := copyFixture(t, "make-project")
	b := connect(t, root, t.TempDir())
	call[workspaceAnswer](b, "workspace", nil)

	// Act
	if _, err := b.c.Call(t.Context(), "build", nil); err != nil {
		t.Fatal(err)
	}
	built, buildExit := b.job()
	if _, err := b.c.Call(t.Context(), "run", nil); err != nil {
		t.Fatal(err)
	}
	ran, runExit := b.job()

	// Assert
	if built[0].method != "c/started" || buildExit["error"] != "" || buildExit["what"] != "build" {
		t.Fatalf("build: first %s, exit %v\n%s", built[0].method, buildExit, output(built))
	}
	if runExit["error"] != "" || !strings.Contains(output(ran), "demo hello 42") {
		t.Fatalf("run: exit %v\n%s", runExit, output(ran))
	}
}

func TestJobs_CompilerErrorsBecomeProblems(t *testing.T) {
	// Arrange
	need(t, "gcc")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.c"), []byte("int main(void) {\n  return missing;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := connect(t, root, t.TempDir())

	// Act
	if _, err := b.c.Call(t.Context(), "build", nil); err != nil {
		t.Fatal(err)
	}
	notes, exit := b.job()

	// Assert
	var problems []build.Problem
	for _, n := range notes {
		if n.method == "c/problem" {
			var p build.Problem
			_ = json.Unmarshal(n.params, &p)
			problems = append(problems, p)
		}
	}
	if exit["error"] == "" || len(problems) == 0 {
		t.Fatalf("exit %v, problems %v\n%s", exit, problems, output(notes))
	}
	if p := problems[0]; p.File != filepath.Join(root, "main.c") || p.Line != 2 || p.Severity != "error" {
		t.Fatalf("problem %+v", p)
	}
}

func TestJobs_ACMakeProjectIsConfiguredBeforeItsBuild(t *testing.T) {
	// Arrange
	need(t, "cmake")
	root := copyFixture(t, "cmake-project")
	b := connect(t, root, t.TempDir())
	before := call[workspaceAnswer](b, "workspace", nil)

	// Act
	if _, err := b.c.Call(t.Context(), "build", map[string]string{"target": "viewer"}); err != nil {
		t.Fatal(err)
	}
	notes, exit := b.job()
	launch := call[debug.Launch](b, "debugLaunch", map[string]string{"adapter": "gdb"})

	// Assert
	if before.Workspace.State != "unconfigured" {
		t.Fatalf("before %q", before.Workspace.State)
	}
	if exit["error"] != "" {
		t.Fatalf("exit %v\n%s", exit, output(notes))
	}
	var after *workspaceAnswer
	for _, n := range notes {
		if n.method == "c/workspace" {
			after = &workspaceAnswer{}
			_ = json.Unmarshal(n.params, after)
		}
	}
	if after == nil || after.Workspace.State != "ready" || after.Workspace.Startup != "viewer" {
		t.Fatalf("no ready workspace after the configure: %+v", after)
	}
	if filepath.Base(launch.Args["program"].(string)) != "viewer" {
		t.Fatalf("launch %+v", launch)
	}
}

func TestMethods_NeedAFolder(t *testing.T) {
	// Arrange
	b := connect(t, "", t.TempDir())

	// Act
	_, err := b.c.Call(t.Context(), "workspace", nil)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "Open a folder") {
		t.Fatalf("err %v", err)
	}
}

func TestRun_ALibraryIsRefused(t *testing.T) {
	// Arrange
	folder, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "vs-solution"))
	b := connect(t, folder, t.TempDir())

	// Act
	_, err := b.c.Call(t.Context(), "debugLaunch", map[string]string{"target": "Core"})

	// Assert
	if err == nil || !strings.Contains(err.Error(), "library") {
		t.Fatalf("err %v", err)
	}
}

func TestProjectItems_ReadsUnrealsEngineWhenOpened(t *testing.T) {
	// Arrange
	root, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "unreal-project"))
	b := connect(t, root, t.TempDir())
	ws := call[workspaceAnswer](b, "workspace", nil)
	var engine string
	for _, f := range ws.Workspace.Solution.Items {
		for _, p := range f.Children {
			if p.Deferred {
				engine = p.Path
			}
		}
	}

	// Act
	got := call[struct {
		Items []struct {
			Name     string `json:"name"`
			Children []struct {
				Name string `json:"name"`
			} `json:"children"`
		} `json:"items"`
	}](b, "projectItems", map[string]string{"path": engine})

	// Assert
	if engine == "" || len(got.Items) == 0 {
		t.Fatalf("the engine %q, its items %+v", engine, got.Items)
	}
	if _, err := b.c.Call(t.Context(), "projectItems", map[string]string{"path": filepath.Join(root, "nope.vcxproj")}); err == nil {
		t.Fatal("a project the solution does not defer answered")
	}
}

func TestView_TheOpenWorkspaceAndWhatTheWindowsSay(t *testing.T) {
	// Arrange
	root := copyFixture(t, "vs-solution")
	b := connect(t, root, t.TempDir())
	opened := call[workspaceAnswer](b, "workspace", nil)

	// Act
	view := call[struct {
		workspaceAnswer
		Job string `json:"job"`
	}](b, "view", nil)
	call[any](b, "ui.do", map[string]any{"action": "start", "args": []string{"build"}})

	// Assert
	if view.Workspace == nil || view.Workspace.Name != opened.Workspace.Name || view.Changed || view.Job != "" {
		t.Fatalf("view %+v", view)
	}
	select {
	case n := <-b.notes:
		if n.method != "c/do" || !strings.Contains(string(n.params), `"start"`) {
			t.Fatalf("notified %s %s", n.method, n.params)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the other window heard nothing")
	}
}
