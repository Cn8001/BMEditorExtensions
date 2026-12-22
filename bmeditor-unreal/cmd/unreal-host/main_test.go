package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"bmeditor-unreal/bmext/host"
)

type note struct {
	method string
	params string
}

func connect(t *testing.T, c host.Context) (*host.Client, chan note) {
	t.Helper()
	s := host.New()
	register(s, &state{})
	toServer, fromClient := io.Pipe()
	toClient, fromServer := io.Pipe()
	go func() {
		_ = s.Serve(t.Context(), toServer, fromServer)
		fromServer.Close()
	}()
	t.Cleanup(func() { fromClient.Close() })
	notes := make(chan note, 100)
	cl := host.NewClient(toClient, fromClient, func(m string, p json.RawMessage) { notes <- note{m, string(p)} })
	if _, err := cl.Call(t.Context(), "initialize", c); err != nil {
		t.Fatal(err)
	}
	return cl, notes
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestProject_AnotherFolderIsNone(t *testing.T) {
	c, _ := connect(t, host.Context{Folder: t.TempDir()})

	raw, err := c.Call(t.Context(), "project", nil)
	_, refused := c.Call(t.Context(), "package", nil)

	if err != nil || string(raw) != "null" || refused == nil {
		t.Errorf("project %s, %v; package %v", raw, err, refused)
	}
}

func TestPackage_RunsTheEnginesScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the script is a shell's")
	}
	// Arrange
	engine, dir := t.TempDir(), filepath.Join(t.TempDir(), "My Game")
	write(t, filepath.Join(engine, "Engine", "Build", "BatchFiles", "RunUAT.sh"), "#!/bin/sh\necho \"$2\"\necho '/g/A.cpp:3:9: error: no'\nexit 6\n")
	write(t, filepath.Join(dir, "Game.uproject"), "{}")
	c, notes := connect(t, host.Context{Folder: dir, Settings: map[string]string{"enginePath": engine}})

	// Act
	if _, err := c.Call(t.Context(), "package", map[string]string{}); err != nil {
		t.Fatal(err)
	}

	// Assert
	var all []note
	for len(all) == 0 || all[len(all)-1].method != "unreal/exit" {
		select {
		case n := <-notes:
			all = append(all, n)
		case <-time.After(10 * time.Second):
			t.Fatalf("no exit after %v", all)
		}
	}
	text := ""
	for _, n := range all {
		text += n.method + " " + n.params + "\n"
	}
	for _, want := range []string{`"text":"-project=` + filepath.Join(dir, "Game.uproject") + `"`, `unreal/problem {"file":"/g/A.cpp","line":3`, `unreal/exit {"error":"exit status 6"`} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s in\n%s", want, text)
		}
	}
	if all[0].method != "unreal/started" {
		t.Errorf("first heard %v", all[0])
	}
}

func TestStop_EndsWhatTheScriptStarted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the script is a shell's")
	}
	// Arrange
	engine, dir := t.TempDir(), t.TempDir()
	beat := filepath.Join(dir, "beat")
	write(t, filepath.Join(engine, "Engine", "Build", "BatchFiles", "RunUAT.sh"), "#!/bin/sh\n(while :; do echo x >> '"+beat+"'; sleep 0.02; done) &\necho up\nwait\n")
	write(t, filepath.Join(dir, "Game.uproject"), "{}")
	c, notes := connect(t, host.Context{Folder: dir, Settings: map[string]string{"enginePath": engine}})
	wait := func(what string) {
		t.Helper()
		for {
			select {
			case n := <-notes:
				if strings.Contains(n.method+n.params, what) {
					return
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("no %s", what)
			}
		}
	}
	size := func() int64 {
		i, err := os.Stat(beat)
		if err != nil {
			return 0
		}
		return i.Size()
	}
	if _, err := c.Call(t.Context(), "package", map[string]string{}); err != nil {
		t.Fatal(err)
	}
	wait(`"text":"up"`)

	// Act
	_, err := c.Call(t.Context(), "stop", nil)
	wait("unreal/exit")
	time.Sleep(100 * time.Millisecond)
	before := size()
	time.Sleep(200 * time.Millisecond)

	// Assert
	if err != nil || size() != before {
		t.Errorf("stop %v; the script's own process still writes: %d, then %d", err, before, size())
	}
}
