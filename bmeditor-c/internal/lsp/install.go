package lsp

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"time"
)

// installing is clangd's answer to initialize, as the clangd internal/clangd
// installs gives it. While clangd is being installed the editor gets this
// at once: it waits only seconds for an answer, a download takes longer,
// and it never asks a server that failed to start again.
//
//go:embed installing.json
var installing []byte

// InstalledMethod is the notification that clangd was installed: the
// frontend loads the workspace again, which now has a clangd.
const InstalledMethod = "bmeditor/clangdInstalled"

const progressToken = "bmeditor-clangd-install"

// install is serve's start when there is no clangd yet: the editor is
// answered at once, its requests are answered as out of date, its
// documents are kept, and once clangd is installed it starts as after a
// restart, with the documents opened in it.
func (r *relay) install(first []byte) {
	if m := parse(first); m.ID != nil {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": json.RawMessage(installing)})
		_ = r.out.Write(body)
	}
	r.installing = true
	ctx, cancel := context.WithTimeout(context.Background(), installTimeout)
	go func() {
		<-r.done
		cancel()
	}()
	go func() {
		title := "Installing clangd"
		if r.o.version != "" {
			title += " " + r.o.version
		}
		fmt.Fprintln(r.o.log, "clangd: not found;", title)
		r.progress(map[string]any{"kind": "begin", "title": title, "message": "downloading", "percentage": 0, "cancellable": false})
		last := -1
		err := r.o.install(ctx, func(done, total int64) {
			if total <= 0 {
				return
			}
			pct := int(done * 100 / total)
			if pct == last {
				return
			}
			last = pct
			r.progress(map[string]any{"kind": "report", "message": fmt.Sprintf("%.0f of %.0f MB", float64(done)/1e6, float64(total)/1e6), "percentage": pct})
		})
		r.progress(map[string]any{"kind": "end"})
		select {
		case <-r.done: // the editor has gone
			return
		default:
		}
		r.mu.Lock()
		r.installing = false
		if err != nil {
			fmt.Fprintln(r.o.log, "clangd: install:", err)
			r.die("clangd could not be installed: " + err.Error() + ". " + manual)
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()
		fmt.Fprintln(r.o.log, "clangd: installed")
		r.notify(InstalledMethod, map[string]any{"version": r.o.version})
		r.notify("window/showMessage", map[string]any{"type": 3, "message": "clangd " + r.o.version + " was installed for C and C++."})
		r.restart()
	}()
}

func (r *relay) progress(value map[string]any) {
	r.notify("$/progress", map[string]any{"token": progressToken, "value": value})
}

func (r *relay) notify(method string, params any) {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	_ = r.out.Write(body)
}

// installTimeout bounds a download that keeps going but never ends.
const installTimeout = 30 * time.Minute
