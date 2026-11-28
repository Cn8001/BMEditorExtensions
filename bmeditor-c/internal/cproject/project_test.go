package cproject

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveLoadAndRejectOutsideOutput(t *testing.T) {
	root := t.TempDir()
	cfg := Config{Compiler: "gcc", IncludeDirs: []string{"include"}, Output: "build/kernel"}
	if err := Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Compiler != "gcc" || got.Output != "build/kernel" || len(got.IncludeDirs) != 1 {
		t.Fatalf("loaded config = %#v", got)
	}
	if err := Save(root, Config{Output: "../outside"}); err == nil {
		t.Fatal("Save accepted an output path outside the project")
	}
}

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

func TestBuildCompilesProjectSources(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.c"), []byte("int main(void) { return 0; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Compiler: gcc, Output: "build/app"}
	result, err := Build(context.Background(), root, cfg)
	if err != nil {
		t.Fatalf("Build() error = %v; output: %s", err, result.Output)
	}
	if _, err := os.Stat(filepath.Join(root, "build", "app")); err != nil {
		t.Fatalf("build output missing: %v", err)
	}
	if !strings.Contains(result.Command, gcc) {
		t.Fatalf("command %q does not include compiler", result.Command)
	}
	info := InspectCompiler(gcc)
	if info.Error != "" {
		t.Fatalf("InspectCompiler(%q) error = %s", gcc, info.Error)
	}
	if info.Executable != gcc || len(info.IncludeDirs) == 0 || len(info.LibraryDirs) == 0 {
		t.Fatalf("compiler search paths not detected: %#v", info)
	}
}

func TestRunBuildsAndExecutesProject(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	root := t.TempDir()
	source := "#include <stdio.h>\nint main(void) { puts(\"run-ok\"); return 0; }\n"
	if err := os.WriteFile(filepath.Join(root, "main.c"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Run(context.Background(), root, Config{Compiler: gcc, Output: "build/app"})
	if err != nil {
		t.Fatalf("Run() error = %v; build output: %s; program output: %s", err, result.Build.Output, result.Output)
	}
	if !strings.Contains(result.Output, "run-ok") {
		t.Fatalf("program output = %q", result.Output)
	}
	if result.Command != filepath.Join(root, "build", "app") {
		t.Fatalf("run command = %q", result.Command)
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
