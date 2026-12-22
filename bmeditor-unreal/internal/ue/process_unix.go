//go:build !windows

package ue

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

func processes() ([]Process, error) {
	if runtime.GOOS == "linux" {
		return proc("/proc")
	}
	// comm is the program's full path on macOS.
	comm, err := ps("comm=")
	if err != nil {
		return nil, err
	}
	args, err := ps("args=")
	if err != nil {
		return nil, err
	}
	var all []Process
	for pid, path := range comm {
		all = append(all, Process{PID: pid, Path: path, Args: args[pid]})
	}
	return all, nil
}

func ps(column string) (map[int]string, error) {
	out, err := exec.Command("ps", "-axww", "-o", "pid=", "-o", column).Output()
	if err != nil {
		return nil, fmt.Errorf("list the processes: %w", err)
	}
	all := map[int]string{}
	for _, line := range strings.Split(string(out), "\n") {
		id, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		if pid, err := strconv.Atoi(id); err == nil {
			all[pid] = strings.TrimSpace(rest)
		}
	}
	return all, nil
}

func proc(root string) ([]Process, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("list the processes: %w", err)
	}
	var all []Process
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		path, err := os.Readlink(filepath.Join(root, e.Name(), "exe"))
		if err != nil {
			continue // another user's, or the kernel's
		}
		raw, _ := os.ReadFile(filepath.Join(root, e.Name(), "cmdline"))
		args := strings.TrimSpace(strings.ReplaceAll(string(raw), "\x00", " "))
		all = append(all, Process{PID: pid, Path: strings.TrimSuffix(path, " (deleted)"), Args: args})
	}
	return all, nil
}

var gdbVersion = regexp.MustCompile(`(\d+)\.\d+`)

// hasGDB says whether GDB is 14 or newer, the first with a debug adapter.
func hasGDB() bool {
	out, err := exec.Command("gdb", "--version").Output()
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(out), "\n")
	m := gdbVersion.FindAllStringSubmatch(first, -1)
	if m == nil {
		return false
	}
	v, _ := strconv.Atoi(m[len(m)-1][1])
	return v >= 14
}

// AttachHelp is what stops a debugger from attaching here, "" when nothing.
func AttachHelp() string {
	raw, err := os.ReadFile("/proc/sys/kernel/yama/ptrace_scope")
	if err != nil || strings.TrimSpace(string(raw)) == "0" || os.Geteuid() == 0 {
		return ""
	}
	return "This system lets a debugger attach only to what it started (kernel.yama.ptrace_scope). Allow it until the next restart with: sudo sysctl kernel.yama.ptrace_scope=0"
}

// Detach starts a program that outlives the editor.
func Detach(program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// Reveal shows a folder in the system's file manager.
func Reveal(dir string) error {
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		return Detach("open", dir)
	}
	return Detach("xdg-open", dir)
}
