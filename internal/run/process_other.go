//go:build !aix && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package run

import (
	"os/exec"
	"time"
)

func configureProcess(cmd *exec.Cmd) {
	// CommandContext still terminates the direct process on these platforms.
	cmd.WaitDelay = time.Second
}
