// Package settings is the extension's settings, as the backend gets them
// from the editor, and as the language server and debug adapter, which get
// none, read them back from the extension's data folder.
package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

type Settings struct {
	Manager      string   `json:"manager"`      // auto, uv or pip
	Interpreter  string   `json:"interpreter"`  // the user's pick, "" for the project's own
	UVPath       string   `json:"uvPath"`       //
	TypeChecking string   `json:"typeChecking"` // off, basic, standard, strict, recommended
	Ruff         bool     `json:"ruff"`
	Organize     bool     `json:"organizeImports"` // when formatting
	InlayHints   bool     `json:"inlayHints"`
	JustMyCode   bool     `json:"justMyCode"`
	Tests        string   `json:"testFramework"` // auto, pytest or unittest
	SampleRate   int      `json:"sampleRate"`    // samples a second
	ExtraPaths   []string `json:"extraPaths"`
}

func Defaults() Settings {
	return Settings{Manager: "auto", TypeChecking: "standard", Ruff: true, InlayHints: true, JustMyCode: true, Tests: "auto", SampleRate: 200}
}

// From reads the editor's values over the defaults. A path starting with
// ~ is the user's home; the interpreter may be relative to root.
func From(values map[string]string, root string) Settings {
	s := Defaults()
	str := func(key string, into *string) {
		if v := strings.TrimSpace(values[key]); v != "" {
			*into = v
		}
	}
	boolean := func(key string, into *bool) {
		if v := values[key]; v != "" {
			*into = v == "true"
		}
	}
	str("manager", &s.Manager)
	str("interpreter", &s.Interpreter)
	str("uvPath", &s.UVPath)
	str("typeChecking", &s.TypeChecking)
	str("testFramework", &s.Tests)
	boolean("ruff", &s.Ruff)
	boolean("organizeImports", &s.Organize)
	boolean("inlayHints", &s.InlayHints)
	boolean("justMyCode", &s.JustMyCode)
	if n, err := strconv.Atoi(strings.TrimSpace(values["sampleRate"])); err == nil && n > 0 {
		s.SampleRate = min(n, 1000)
	}
	for _, p := range strings.FieldsFunc(values["extraPaths"], func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if p = strings.TrimSpace(p); p != "" {
			s.ExtraPaths = append(s.ExtraPaths, p)
		}
	}
	s.UVPath = Home(s.UVPath)
	if s.Interpreter = Home(s.Interpreter); s.Interpreter != "" && !filepath.IsAbs(s.Interpreter) {
		s.Interpreter = filepath.Join(root, s.Interpreter)
	}
	return s
}

// Home replaces a leading ~.
func Home(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return p
}

// Folder is where the extension keeps what it knows of a project, never in
// the project itself.
func Folder(data, root string) string {
	root = filepath.Clean(root)
	if runtime.GOOS != "linux" {
		root = strings.ToLower(root)
	}
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(data, "projects", hex.EncodeToString(sum[:8]))
}

const file = "settings.json"

func Save(data, root string, s Settings) error {
	return WriteJSON(filepath.Join(Folder(data, root), file), s)
}

// Load is the settings the backend saved for root, else the defaults.
func Load(data, root string) Settings {
	s := Defaults()
	_ = ReadJSON(filepath.Join(Folder(data, root), file), &s)
	return s
}

// Above is the nearest folder from dir up the backend has opened, else dir:
// a debug session knows only the folder its program starts in.
func Above(data, dir string) string {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(Folder(data, d), file)); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return dir
		}
	}
}

func ReadJSON(path string, into any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, into)
}

// WriteJSON writes the whole file or nothing.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, append(b, '\n'))
}

func WriteFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		mode := os.FileMode(0o644)
		if info, serr := os.Stat(path); serr == nil {
			mode = info.Mode().Perm()
		}
		_ = os.Chmod(tmp.Name(), mode)
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
