package pkgs

import (
	"testing"

	"bmeditor-python/internal/testkit"
)

func TestChoose(t *testing.T) {
	for _, c := range []struct {
		files       map[string]string
		setting, uv string
		want        Kind
	}{
		{nil, "auto", "", Pip},
		{nil, "auto", "/uv", UVPip},
		{map[string]string{"uv.lock": ""}, "auto", "", UVProject},
		{map[string]string{"pyproject.toml": "[project]\nname='x'\n[tool.uv]\npackage=false"}, "auto", "/uv", UVProject},
		{map[string]string{"pyproject.toml": "[project]\nname='x'"}, "auto", "/uv", UVPip},
		{map[string]string{"pyproject.toml": "[project]\nname='x'"}, "uv", "/uv", UVProject},
		{map[string]string{"uv.lock": ""}, "pip", "/uv", Pip},
	} {
		root := t.TempDir()
		testkit.Write(t, root, c.files)
		if got := Choose(root, c.setting, c.uv).Kind; got != c.want {
			t.Errorf("%v %s %q: %s, not %s", c.files, c.setting, c.uv, got, c.want)
		}
	}
}
