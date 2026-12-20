//go:build windows

package macro

import "os"

func processStatus(ps *os.ProcessState) (int, int) {
	if ps == nil {
		return 1, 0
	}
	return ps.ExitCode(), 0
}

func macroSignals() []os.Signal { return []os.Signal{os.Interrupt} }

func signalExitCode(sig os.Signal) int { return 130 }
