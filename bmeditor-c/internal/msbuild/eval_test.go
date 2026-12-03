package msbuild

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpand_PropertiesEnvironmentAndMetadata(t *testing.T) {
	// Arrange
	p := props{}
	p.set("Configuration", "Debug")
	p.set("SolutionDir", `C:\w\`)
	t.Setenv("BMEDITOR_SDK", "/sdk")
	meta := func(name string) string {
		if name == "AdditionalIncludeDirectories" {
			return "base"
		}
		return ""
	}

	// Act
	got := p.expand(`$(SolutionDir)bin\$(configuration);$(BMEDITOR_SDK);$(Missing);$([System.IO.Path]::GetFullPath('x'));%(AdditionalIncludeDirectories)`, meta)

	// Assert
	if want := `C:\w\bin\Debug;/sdk;;;base`; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCond_TheConditionsProjectFilesUse(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "user.props"), nil, 0o644)
	p := props{}
	p.set("Configuration", "Debug")
	p.set("Platform", "x64")
	p.set("Count", "12")
	cases := map[string]bool{
		"": true,
		`'$(Configuration)|$(Platform)'=='Debug|x64'`:   true,
		`'$(Configuration)|$(Platform)'=='debug|X64'`:   true,
		`'$(Configuration)|$(Platform)'=='Release|x64'`: false,
		`'$(Missing)' == ''`:                            true,
		`'$(Missing)' != '' and '$(Platform)'=='x64'`:   false,
		`'$(Missing)' != '' or '$(Platform)'=='x64'`:    true,
		`!('$(Platform)'=='Win32')`:                     true,
		`Exists('user.props')`:                          true,
		`!Exists('$(Configuration)\missing.props')`:     true,
		`HasTrailingSlash('$(Platform)\')`:              true,
		`$(Count) >= 10`:                                true,
		`'$(Count)' < '3'`:                              false,
		`true`:                                          true,
		`'$(Configuration)' == `:                        false,
		`$([MSBuild]::VersionGreaterThan(1, 2))`:        false,
	}
	for c, want := range cases {
		// Act
		got := p.cond(c, dir)

		// Assert
		if got != want {
			t.Errorf("%s = %v, want %v", c, got, want)
		}
	}
}

func TestList_SkipsEmptyParts(t *testing.T) {
	got := list(" a; ;b;;%(X) ")
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "%(X)" {
		t.Fatalf("got %q", got)
	}
}
