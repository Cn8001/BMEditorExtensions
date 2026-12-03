package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// installer is an install the test lets finish.
type installer struct {
	finish chan error
	ran    chan struct{}
}

func newInstaller() *installer {
	return &installer{finish: make(chan error, 1), ran: make(chan struct{})}
}

func (i *installer) options() options {
	return options{launch: fake, version: "9.9.9", install: func(ctx context.Context, progress func(done, total int64)) error {
		close(i.ran)
		progress(50, 100)
		select {
		case err := <-i.finish:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
}

func methods(msgs []map[string]any) map[string][]map[string]any {
	out := map[string][]map[string]any{}
	for _, m := range msgs {
		if name, ok := m["method"].(string); ok {
			out[name] = append(out[name], m)
		}
	}
	return out
}

func TestInstall_AnswersAtOnceThenStartsTheInstalledClangd(t *testing.T) {
	// Arrange
	i := newInstaller()
	e := openWith(t, i.options(), initialize)

	// Act: the editor is answered before clangd is there.
	init := e.start()
	<-i.ran
	e.send(didOpen("file:///w/a.cpp", "cpp", "int a;"))
	early, seen := e.await2(2, hover(2, "file:///w/a.cpp"))
	e.send(`{"jsonrpc":"2.0","id":3,"method":"bmeditor/restart","params":{}}`)
	restart, before := e.await(3)
	seen = append(seen, before...)
	e.send(`{"jsonrpc":"2.0","method":"textDocument/didChange","params":{"textDocument":{"uri":"file:///w/a.cpp","version":2},"contentChanges":[{"text":"int b;"}]}}`)
	i.finish <- nil
	var after map[string]any
	for id := 4; after == nil; id++ {
		m, before := e.await2(id, hover(id, "file:///w/a.cpp"))
		seen = append(seen, before...)
		if _, ok := m["result"]; ok {
			after = m
		}
	}

	// Assert
	caps := result(t, init)["capabilities"].(map[string]any)
	if caps["completionProvider"] == nil || caps["semanticTokensProvider"] == nil || caps["documentFormattingProvider"] != true {
		t.Fatalf("the answer while installing lacks clangd's capabilities: %v", caps)
	}
	if code := early["error"].(map[string]any)["code"]; code != float64(contentModified) {
		t.Fatalf("a request while installing got %v", early)
	}
	if _, ok := restart["result"]; !ok {
		t.Fatalf("a restart while installing got %v", restart)
	}
	r := result(t, after)
	if r["text"] != "int b;" || r["version"] != float64(2) || r["open"] != float64(1) {
		t.Fatalf("the installed clangd has %v", r)
	}
	got := methods(seen)
	if len(got[InstalledMethod]) != 1 {
		t.Errorf("want one %s, got %v", InstalledMethod, seen)
	}
	var kinds []string
	for _, p := range got["$/progress"] {
		kinds = append(kinds, p["params"].(map[string]any)["value"].(map[string]any)["kind"].(string))
	}
	if len(kinds) < 2 || kinds[len(kinds)-1] != "end" {
		t.Errorf("progress %v", kinds)
	}
}

func TestInstall_ProgressBeginsBeforeTheDownloadEnds(t *testing.T) {
	i := newInstaller()
	e := openWith(t, i.options(), initialize)
	e.start()
	<-i.ran
	// The first messages after the answer are the begin and a report.
	var got []string
	for len(got) < 2 {
		m := <-e.msgs
		if m["method"] == "$/progress" {
			v := m["params"].(map[string]any)["value"].(map[string]any)
			got = append(got, v["kind"].(string))
			if v["kind"] == "report" && v["percentage"] != float64(50) {
				t.Errorf("report %v", v)
			}
		}
	}
	if got[0] != "begin" || got[1] != "report" {
		t.Fatalf("progress %v", got)
	}
	i.finish <- nil
}

func TestInstall_AFailureIsShownAndRequestsFail(t *testing.T) {
	// Arrange
	i := newInstaller()
	e := openWith(t, i.options(), initialize)
	e.start()
	<-i.ran

	// Act
	i.finish <- errors.New("no network")
	var shown map[string]any
	for shown == nil {
		m := <-e.msgs
		if m["method"] == "window/showMessage" {
			shown = m
		}
	}
	failed, _ := e.await2(2, hover(2, "file:///w/a.cpp"))

	// Assert
	msg := shown["params"].(map[string]any)["message"].(string)
	if p := shown["params"].(map[string]any); p["type"] != float64(1) || !strings.Contains(msg, "no network") || !strings.Contains(msg, "Install LLVM's clangd") {
		t.Fatalf("shown %v", shown)
	}
	if code := failed["error"].(map[string]any)["code"]; code != float64(requestFailed) {
		t.Fatalf("a request after a failed install got %v", failed)
	}
}

func TestInstall_ExitWhileInstallingEndsServe(t *testing.T) {
	i := newInstaller()
	e := openWith(t, i.options(), initialize)
	e.start()
	<-i.ran
	shut, _ := e.await2(2, `{"jsonrpc":"2.0","id":2,"method":"shutdown"}`)
	if _, ok := shut["result"]; !ok {
		t.Fatalf("shutdown got %v", shut)
	}
	e.send(`{"jsonrpc":"2.0","method":"exit"}`)
	if err := <-e.served; err != nil {
		t.Fatal(err)
	}
}

func TestInstalling_IsClangdsAnswer(t *testing.T) {
	var r struct {
		Capabilities map[string]json.RawMessage `json:"capabilities"`
		ServerInfo   struct{ Name string }      `json:"serverInfo"`
	}
	if err := json.Unmarshal(installing, &r); err != nil || r.ServerInfo.Name != "clangd" || r.Capabilities["textDocumentSync"] == nil {
		t.Fatalf("installing.json: %v %+v", err, r)
	}
}
