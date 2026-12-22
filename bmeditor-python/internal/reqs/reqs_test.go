package reqs

import (
	"path/filepath"
	"slices"
	"testing"

	"bmeditor-python/internal/pkgs"
	"bmeditor-python/internal/testkit"
)

func TestReadAndMissing(t *testing.T) {
	dir := t.TempDir()
	testkit.Write(t, dir, map[string]string{
		"requirements.txt": "# a comment\nFlask[async]>=3 ; python_version > '3.8'  # web\nPy_YAML==6.0 \\\n  --hash=sha256:00\n-r more.txt\n--index-url https://x\n-r requirements.txt\n",
		"more.txt":         "requests\n",
	})
	want, err := Read(filepath.Join(dir, "requirements.txt"))
	if err != nil || len(want) != 3 {
		t.Fatalf("%v, %v", want, err)
	}
	got := Missing(want, []pkgs.Package{{Name: "flask", Version: "3.1"}, {Name: "py-yaml", Version: "5.0"}})
	if len(got) != 2 || !slices.ContainsFunc(got, func(s string) bool { return pkgs.Normal(s)[:7] == "py-yaml" }) {
		t.Errorf("missing %v", got)
	}
}

func TestProject(t *testing.T) {
	dir := t.TempDir()
	testkit.Write(t, dir, map[string]string{"pyproject.toml": "[project]\nname='x'\ndependencies=['django>=6.1,<6.2', 'allauth[mfa,x]==65.19', \"win ; sys_platform == 'win32'\"]\n"})
	got := Missing(Project(dir), []pkgs.Package{{Name: "Django", Version: "6.1"}})
	if !slices.Equal(got, []string{"allauth"}) && !slices.Equal(got, []string{"allauth==65.19"}) {
		t.Errorf("missing %v", got)
	}
}

func TestFreeze(t *testing.T) {
	have := []pkgs.Package{{Name: "idna", Version: "3.6"}, {Name: "requests", Version: "2.0", Top: true}}
	if got := Freeze(have, false); got != "requests==2.0\n" {
		t.Errorf("top %q", got)
	}
	if got := Freeze(have, true); got != "idna==3.6\nrequests==2.0\n" {
		t.Errorf("all %q", got)
	}
}
