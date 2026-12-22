package settings

import (
	"os"
	"path/filepath"
	"runtime"
)

// Data is the extension's folder in the editor's data: the editor sets
// BMEDITOR_DATA for what it starts; the fallback is bmext.DataDir's.
func Data() (string, error) {
	if d := os.Getenv("BMEDITOR_DATA"); d != "" {
		return filepath.Join(d, "extension-data", "python"), nil
	}
	var base string
	var err error
	switch runtime.GOOS {
	case "windows":
		base, err = os.UserCacheDir()
	case "darwin":
		base, err = os.UserConfigDir()
	default:
		base = os.Getenv("XDG_DATA_HOME")
		if base == "" || !filepath.IsAbs(base) {
			var home string
			home, err = os.UserHomeDir()
			base = filepath.Join(home, ".local", "share")
		}
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "bmeditor", "extension-data", "python"), nil
}
