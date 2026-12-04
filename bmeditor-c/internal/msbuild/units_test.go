package msbuild

import (
	"reflect"
	"testing"
)

func TestAdditionalOptions(t *testing.T) {
	for _, c := range []struct {
		in    string
		msvc  bool
		std   string
		extra []string
	}{
		{`/std:c++20 /W4`, true, "c++20", []string{"/W4"}},
		{`/Yu"C:\Users\me\Unreal Projects\G\SharedPCH.h" /FI"C:\a b\Def.h" /Fp"x.pch"`, true, "", []string{`/FIC:\a b\Def.h`}},
		{`/MP /Zi /FS /Fo"out\" /Fd"out\vc.pdb" -include-pch x.pch /DX=1`, true, "", []string{"/DX=1"}},
		{`/Zc:preprocessor`, true, "", conforming},
		{`/Zc:preprocessor -Wall /W4 -std=c++17`, false, "c++17", []string{"-Wall"}},
		{`%(AdditionalOptions) /bigobj`, true, "", []string{"/bigobj"}},
	} {
		std, extra := additionalOptions(c.in, c.msvc)
		if std != c.std || !reflect.DeepEqual(extra, c.extra) {
			t.Errorf("%s (msvc %v): %q %q, want %q %q", c.in, c.msvc, std, extra, c.std, c.extra)
		}
	}
}
