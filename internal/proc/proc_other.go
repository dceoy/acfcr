//go:build !unix

package proc

import (
	"os"
	"os/exec"
)

func configureCmd(_ *exec.Cmd) {}

func terminateGroup(p *os.Process) {
	_ = p.Kill()
}

func killGroup(p *os.Process) {
	_ = p.Kill()
}

func processGroupAlive(_ *os.Process) bool {
	return false
}

func exitSignal(_ *os.ProcessState) string {
	return ""
}
