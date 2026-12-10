package bmext

import (
	"errors"
	"testing"
)

func TestValidate_SettingOptionsAndWhen(t *testing.T) {
	// Arrange
	base := func(settings ...Setting) Manifest {
		return Manifest{Name: "ac", Version: "0.1.0", Settings: settings}
	}
	provider := Setting{Key: "provider", Label: "Server", Options: []Option{{Value: "local"}, {Value: "ollama"}}}
	cases := []struct {
		name string
		m    Manifest
		ok   bool
	}{
		{"options and when", base(provider, Setting{Key: "url", Label: "URL", When: map[string]string{"provider": "ollama"}}), true},
		{"options on a boolean", base(Setting{Key: "gpu", Label: "GPU", Type: "boolean", Options: []Option{{Value: "x"}}}), false},
		{"an option without a value", base(Setting{Key: "m", Label: "M", Options: []Option{{Label: "none"}}}), false},
		{"when names no setting", base(Setting{Key: "url", Label: "URL", When: map[string]string{"server": "ollama"}}), false},
		{"when names itself", base(Setting{Key: "url", Label: "URL", When: map[string]string{"url": "x"}}), false},
		{"a switch", base(Setting{Key: "on", Label: "On", Type: "boolean", Style: "switch"}), true},
		{"a style this version does not know", base(Setting{Key: "on", Label: "On", Type: "boolean", Style: "dial"}), true},
	}
	for _, c := range cases {
		// Act
		err := c.m.Validate()

		// Assert
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestValidate_DetectIfRules(t *testing.T) {
	// Arrange
	kind := func(rules ...DetectRule) Manifest {
		return Manifest{Name: "c", Version: "0.1.0", ProjectKinds: []ProjectKind{{Kind: "cpp", Title: "C++", DetectIf: rules}}}
	}
	cases := []struct {
		name string
		m    Manifest
		ok   bool
	}{
		{"a solution holding a GUID", kind(DetectRule{Glob: "*.sln", Contains: "8BC9CEB8-8B4A-11D0-8D11-00A0C91BC942"}), true},
		{"no text to look for", kind(DetectRule{Glob: "*.sln"}), false},
		{"no glob", kind(DetectRule{Contains: "x"}), false},
		{"a glob into a subfolder", kind(DetectRule{Glob: "src/*.vcxproj", Contains: "x"}), false},
	}
	for _, c := range cases {
		// Act
		err := c.m.Validate()

		// Assert
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestValidate_DebuggerEntryAndStdinArg(t *testing.T) {
	// Arrange
	debugger := func(entry, stdinArg string) Manifest {
		return Manifest{Name: "c", Version: "0.1.0", Debuggers: []Debugger{{ID: "gdb", Languages: []string{"c"}, Command: []string{"gdb", "-i", "dap"}, Entry: entry, StdinArg: stdinArg}}}
	}
	cases := []struct {
		name string
		m    Manifest
		ok   bool
	}{
		{"neither", debugger("", ""), true},
		{"a C# entry and Delve's stdin argument", debugger("Program.Main", "stdinFrom"), true},
		{"an entry with spaces around it", debugger(" main", ""), false},
		{"a stdin argument that is no name", debugger("", "stdin-from"), false},
	}
	for _, c := range cases {
		// Act
		err := c.m.Validate()

		// Assert
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
