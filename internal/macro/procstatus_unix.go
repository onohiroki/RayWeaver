//go:build !windows

package macro

import (
	"os"
	"syscall"
)

func processStatus(ps *os.ProcessState) (int, int) {
	if ps == nil {
		return 1, 0
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		sig := int(ws.Signal())
		return -sig, sig
	}
	return ps.ExitCode(), 0
}

func macroSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}

func signalExitCode(sig os.Signal) int {
	if sig == os.Interrupt {
		return 130
	}
	return 143
}
