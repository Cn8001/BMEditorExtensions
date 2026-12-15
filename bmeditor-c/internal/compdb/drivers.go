package compdb

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"bmeditor-c/internal/model"
)

// DriversName is the file beside the database that names its compilers for
// clangd's --query-driver. It is written with the database, from the
// commands in hand, so that clangd's start reads a few lines instead of the
// database, which for Unreal's engine has tens of thousands of commands.
const DriversName = "drivers.json"

// Drivers are the compilers the commands run that clangd must ask for their
// system headers, by absolute path, each once. A compiler named without a
// folder is looked up on PATH once a name, a miss too: on Windows each
// lookup tries every folder of PATH with every PATHEXT. MSVC's (cl,
// clang-cl) are left out: clangd knows their folders without asking.
func Drivers(cmds []model.Command, lookPath func(string) (string, error)) []string {
	found := map[string]string{}
	seen := map[string]bool{}
	var out []string
	for _, c := range cmds {
		if len(c.Arguments) == 0 {
			continue
		}
		bin := c.Arguments[0]
		if !filepath.IsAbs(bin) {
			p, ok := found[bin]
			if !ok {
				p, _ = lookPath(bin) // "" when it is not found
				found[bin] = p
			}
			if p == "" {
				continue
			}
			bin = p
		}
		if msvcDriver(bin) || seen[bin] {
			continue
		}
		seen[bin] = true
		out = append(out, filepath.ToSlash(bin))
	}
	return out
}

// msvcDriver is cl or clang-cl, whose folders clangd knows.
func msvcDriver(bin string) bool {
	base := strings.ToLower(filepath.Base(bin))
	return strings.HasPrefix(base, "clang-cl") || strings.HasPrefix(base, "cl.") || base == "cl"
}

// WriteDrivers puts drivers in dir/drivers.json, and leaves the file alone
// when it would not change. It answers whether the file changed.
func WriteDrivers(dir string, drivers []string) (bool, error) {
	if drivers == nil {
		drivers = []string{}
	}
	raw, err := json.MarshalIndent(drivers, "", "  ")
	if err != nil {
		return false, err
	}
	raw = append(raw, '\n')
	path := filepath.Join(dir, DriversName)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, raw) {
		return false, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return false, err
	}
	return true, os.Rename(tmp, path)
}

// ReadDrivers reads dir/drivers.json; none (a database an older version
// wrote) or one it cannot read is no drivers.
func ReadDrivers(dir string) []string {
	raw, err := os.ReadFile(filepath.Join(dir, DriversName))
	if err != nil {
		return nil
	}
	var out []string
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}
