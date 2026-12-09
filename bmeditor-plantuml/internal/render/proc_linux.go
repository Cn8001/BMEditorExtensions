package render

import "syscall"

// On Linux PlantUML also goes when the backend does, however it ends.
func procAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}
