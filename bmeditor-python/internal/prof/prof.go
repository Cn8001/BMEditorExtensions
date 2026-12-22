// Package prof measures Python programs: one it starts, under bmprof.py,
// or one that runs already, with py-spy. Both come to the same Profile.
package prof

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"bmeditor-python/internal/settings"
)

//go:embed bmprof.py
var script []byte

// Profile is one measurement. For cpu, nodes are a tree of calls: each has
// its parent's index (-1 at the top), its frame's, and the samples that
// ended in it. For mem, lines are where memory was allocated.
type Profile struct {
	Kind    string  `json:"kind"` // cpu or mem
	Title   string  `json:"title"`
	Seconds float64 `json:"seconds"`
	Stopped bool    `json:"stopped"`

	Rate    int      `json:"rate,omitempty"`
	Samples int      `json:"samples,omitempty"`
	Threads int      `json:"threads,omitempty"`
	Frames  []Frame  `json:"frames,omitempty"`
	Nodes   [][3]int `json:"nodes,omitempty"`
	Lines   [][4]int `json:"lines,omitempty"` // frame, line, own samples, all samples

	Peak   int64   `json:"peak,omitempty"`
	End    int64   `json:"end,omitempty"`
	AtPeak []Alloc `json:"atPeak,omitempty"`
	AtEnd  []Alloc `json:"atEnd,omitempty"`
}

// Frame is a function; it is written as [name, file, line].
type Frame struct {
	Name string
	File string
	Line int
}

func (f Frame) MarshalJSON() ([]byte, error) { return json.Marshal([]any{f.Name, f.File, f.Line}) }

func (f *Frame) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&f.Name, &f.File, &f.Line})
}

// Alloc is a line's memory, as [file, line, bytes, blocks].
type Alloc struct {
	File  string
	Line  int
	Bytes int64
	Count int64
}

func (a Alloc) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{a.File, a.Line, a.Bytes, a.Count})
}

func (a *Alloc) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&a.File, &a.Line, &a.Bytes, &a.Count})
}

// Script writes bmprof.py into data and answers its path.
func Script(data string) (string, error) {
	path := filepath.Join(data, "scripts", "bmprof.py")
	return path, settings.WriteFile(path, script)
}

// ErrNone is a program that ended without a profile: it was killed, or
// ended itself with os._exit.
var ErrNone = errors.New("the program left no profile: it was killed, or ended itself without Python's own exit")

// Read reads what bmprof.py wrote.
func Read(path string) (*Profile, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNone
	}
	if err != nil {
		return nil, err
	}
	var p Profile
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("read the profile: %w", err)
	}
	return &p, nil
}

var spyFrame = regexp.MustCompile(`^(.*) \((.*?)(?::(\d+))?\)$`)

// FromSpy reads py-spy's raw format: a line for each stack, its frames
// from the outside in with ; between, then how often it was seen.
func FromSpy(text string, rate int) *Profile {
	p := &Profile{Kind: "cpu", Rate: rate}
	frames, nodes, lines := map[string]int{}, map[[2]int]int{}, map[[2]int]int{}
	threads := map[string]bool{}
	for l := range strings.Lines(text) {
		l = strings.TrimSpace(l)
		cut := strings.LastIndexByte(l, ' ')
		if cut < 0 {
			continue
		}
		count, err := strconv.Atoi(l[cut+1:])
		if err != nil {
			continue
		}
		parent := -1
		seen := map[[2]int]bool{}
		stack := strings.Split(l[:cut], ";")
		for n, s := range stack {
			f, line := Frame{Name: s}, 0
			if m := spyFrame.FindStringSubmatch(s); m != nil {
				f.Name, f.File = m[1], m[2]
				line, _ = strconv.Atoi(m[3])
			} else if n == 0 {
				threads[s] = true
			}
			key := f.File + "\n" + f.Name
			fi, ok := frames[key]
			if !ok {
				fi = len(p.Frames)
				frames[key] = fi
				f.Line = line
				p.Frames = append(p.Frames, f)
			} else if line > 0 && line < p.Frames[fi].Line {
				p.Frames[fi].Line = line
			}
			ni, ok := nodes[[2]int{parent, fi}]
			if !ok {
				ni = len(p.Nodes)
				nodes[[2]int{parent, fi}] = ni
				p.Nodes = append(p.Nodes, [3]int{parent, fi, 0})
			}
			parent = ni
			if line == 0 {
				continue
			}
			at := [2]int{fi, line}
			li, ok := lines[at]
			if !ok {
				li = len(p.Lines)
				lines[at] = li
				p.Lines = append(p.Lines, [4]int{fi, line, 0, 0})
			}
			if !seen[at] {
				seen[at] = true
				p.Lines[li][3] += count
			}
			if n == len(stack)-1 {
				p.Lines[li][2] += count
			}
		}
		if parent >= 0 {
			p.Nodes[parent][2] += count
			p.Samples += count
		}
	}
	p.Threads = max(1, len(threads))
	return p
}

// SpyArgs records a running program for some seconds into out.
func SpyArgs(pid, seconds, rate int, out string) []string {
	return []string{"record", "--pid", strconv.Itoa(pid), "--duration", strconv.Itoa(seconds), "--rate", strconv.Itoa(rate), "--format", "raw", "--full-filenames", "--output", out}
}

// SpyHelp says what to do when py-spy may not look into a process, "" when
// its message is about something else.
func SpyHelp(output, command string) string {
	low := strings.ToLower(output)
	if !strings.Contains(low, "permission denied") && !strings.Contains(low, "operation not permitted") && !strings.Contains(low, "root") && !strings.Contains(low, "access is denied") {
		return ""
	}
	switch runtime.GOOS {
	case "windows":
		return "Windows did not let py-spy look into that process. Start BMEditor as administrator, or profile a program you start from it."
	case "darwin":
		return "macOS lets only root look into another process. Run this in a terminal, then open the file from the Profile tab:\nsudo " + command
	}
	return "Linux lets a program look only into those it started (kernel.yama.ptrace_scope). Run this in a terminal, then open the file from the Profile tab:\nsudo " + command
}
