package render

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config says what draws the diagrams. With: "server" is the PlantUML
// server at Server; "jar" is Jar run with Java; else the plantuml command.
// A PlantUML the renderer runs runs in Dir, so that !include finds the
// project's files.
type Config struct {
	With   string
	Server string
	Jar    string
	Dir    string
}

// Diagram is one block drawn. A diagram PlantUML cannot read is still
// drawn, as the error; Error says what it is and Line where, counted from
// 0 in the file.
type Diagram struct {
	SVG   string `json:"svg"`
	Error string `json:"error,omitempty"`
	Line  int    `json:"line"`
}

// DefaultServer is the server the Server setting starts with.
const DefaultServer = "https://www.plantuml.com/plantuml"

// ErrNoPlantUML is a local PlantUML that is not there.
var ErrNoPlantUML = errors.New("no plantuml command on the PATH: install PlantUML, or pick plantuml.jar or a PlantUML server in Settings")

// Renderer draws diagrams, keeping the PlantUML it runs between calls, so
// Java starts once.
type Renderer struct {
	mu     sync.Mutex
	config Config
	local  *local
	client http.Client
}

func New() *Renderer {
	return &Renderer{client: http.Client{Timeout: 30 * time.Second}}
}

// Render draws every diagram of text.
func (r *Renderer) Render(ctx context.Context, c Config, text string) ([]Diagram, error) {
	base, err := r.base(c)
	if err != nil {
		return nil, err
	}
	out := []Diagram{}
	for _, b := range Blocks(text) {
		d, err := r.draw(ctx, base, b)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// base is the server's URL, under which /svg/<diagram> draws one, after
// starting the local one when that is what c asks for.
func (r *Renderer) base(c Config) (string, error) {
	if c.With == "server" {
		// The local PlantUML is no longer needed.
		r.Close()
		if s := strings.TrimRight(strings.TrimSpace(c.Server), "/"); s != "" {
			return s, nil
		}
		return DefaultServer, nil
	}
	// Only what the local PlantUML runs from restarts it.
	c.Server = ""
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.local != nil && (r.config != c || !r.local.alive()) {
		r.local.stop()
		r.local = nil
	}
	if r.local == nil {
		l, err := startLocal(c)
		if err != nil {
			return "", err
		}
		r.local, r.config = l, c
	}
	return r.local.url, nil
}

func (r *Renderer) draw(ctx context.Context, base string, b Block) (Diagram, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/svg/"+Encode(b.Text), nil)
	if err != nil {
		return Diagram{}, err
	}
	res, err := r.client.Do(req)
	if err != nil {
		return Diagram{}, fmt.Errorf("PlantUML at %s: %w", base, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return Diagram{}, err
	}
	// A diagram with an error comes back as 400, drawn as the error.
	if !strings.Contains(res.Header.Get("Content-Type"), "svg") {
		return Diagram{}, fmt.Errorf("PlantUML at %s answered %s", base, res.Status)
	}
	d := Diagram{SVG: string(body), Line: b.Line}
	if e := res.Header.Get("X-PlantUML-Diagram-Error"); e != "" {
		d.Error = e
		if n, err := strconv.Atoi(res.Header.Get("X-PlantUML-Diagram-Error-Line")); err == nil && n > 0 {
			d.Line = b.Line + n - 1
		}
	}
	if d.Line < 0 {
		d.Line = 0
	}
	return d, nil
}

// Close stops the local PlantUML.
func (r *Renderer) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.local != nil {
		r.local.stop()
		r.local = nil
	}
}
