package loose

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplySettingsOverridesProjectConfig(t *testing.T) {
	cfg := Config{Compiler: "gcc", IncludeDirs: []string{"old"}, Output: "build/app"}
	got := ApplySettings(cfg, map[string]string{
		"compiler":    "x86_64-elf-gcc",
		"includeDirs": "include\n../kernel/include\n",
		"linkDirs":    "lib",
		"output":      "build/kernel.elf",
	})
	if got.Compiler != "x86_64-elf-gcc" || got.Output != "build/kernel.elf" {
		t.Fatalf("settings not applied: %#v", got)
	}
	if len(got.IncludeDirs) != 2 || got.IncludeDirs[0] != "include" || got.IncludeDirs[1] != "../kernel/include" {
		t.Fatalf("include settings = %#v", got.IncludeDirs)
	}
}

func TestListSettingsAcceptSeparatedValues(t *testing.T) {
	cfg := ApplySettings(Config{Compiler: "gcc"}, map[string]string{
		"includeDirs":  "include; ../kernel/include",
		"linkDirs":     "lib, ../sdk/lib",
		"libraries":    "m; gcc",
		"compilerArgs": "-ffreestanding,-m32",
		"linkerArgs":   "-nostdlib; -Tkernel.ld",
	})
	if strings.Join(cfg.IncludeDirs, "|") != "include|../kernel/include" {
		t.Fatalf("includeDirs = %#v", cfg.IncludeDirs)
	}
	if strings.Join(cfg.LinkDirs, "|") != "lib|../sdk/lib" {
		t.Fatalf("linkDirs = %#v", cfg.LinkDirs)
	}
	if strings.Join(cfg.Libraries, "|") != "m|gcc" {
		t.Fatalf("libraries = %#v", cfg.Libraries)
	}
	if strings.Join(cfg.CompilerArgs, "|") != "-ffreestanding|-m32" {
		t.Fatalf("compilerArgs = %#v", cfg.CompilerArgs)
	}
	if strings.Join(cfg.LinkerArgs, "|") != "-nostdlib|-Tkernel.ld" {
		t.Fatalf("linkerArgs = %#v", cfg.LinkerArgs)
	}
}

func TestHeadersOfferStandardAndConfiguredHeaders(t *testing.T) {
	root := t.TempDir()
	include := filepath.Join(root, "include", "platform")
	if err := os.MkdirAll(include, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(include, "kernel.h"), []byte("#pragma once\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Compiler: "missing-test-compiler", IncludeDirs: []string{"include"}}
	standard := Headers(root, cfg, "", "std", true)
	if !containsHeader(standard, "stdint.h") {
		t.Fatalf("standard suggestions omit stdint.h: %#v", standard)
	}
	custom := Headers(root, cfg, "", "platform/ker", true)
	if !containsHeader(custom, "kernel.h") {
		t.Fatalf("configured include path suggestions omit kernel.h: %#v", custom)
	}
	if containsHeader(Headers(root, cfg, "", "header", true), "header") {
		t.Fatal("generic header placeholder was suggested without a matching header file")
	}
}

func TestFreestandingDoesNotOfferStandardHeaders(t *testing.T) {
	root := t.TempDir()
	cfg := Config{
		Compiler:     "missing-test-compiler",
		Freestanding: true,
		IncludeDirs:  []string{"include"},
	}
	if containsHeader(Headers(root, cfg, "", "std", true), "stdint.h") {
		t.Fatal("freestanding header completion offered a hosted standard header")
	}
	cfg.Freestanding = false
	cfg.CompilerArgs = []string{"-ffreestanding"}
	if containsHeader(Headers(root, cfg, "", "std", true), "stdint.h") {
		t.Fatal("compilerArgs -ffreestanding did not disable hosted standard header suggestions")
	}
}

func containsHeader(headers []Header, label string) bool {
	for _, header := range headers {
		if header.Label == label {
			return true
		}
	}
	return false
}
