// Package run executes one side of a case with a timeout.
package run

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
)

// DefaultTimeout applies when a case does not set timeout_ms.
const DefaultTimeout = 30 * time.Second

// Result is the captured outcome of one command.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
	Err      error
}

// Execute runs side with root as the working directory base. A non-zero exit
// status is data, not an error; Err is reserved for setup failures and
// timeouts.
func Execute(root string, side casefile.Side, stdin []byte, timeout time.Duration) Result {
	ctx := context.Background()
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	argv := append([]string(nil), side.Argv...)
	if strings.Contains(argv[0], "/") {
		if !filepath.IsAbs(argv[0]) {
			argv[0] = filepath.Join(root, argv[0])
		}
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = root
	if side.Dir != "" {
		cmd.Dir = filepath.Join(root, side.Dir)
	}
	cmd.Env = append(os.Environ(), side.Env...)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if err == nil {
		return res
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res
	}
	res.ExitCode = -1
	if ctx.Err() == context.DeadlineExceeded {
		res.Err = errors.New("timed out")
		return res
	}
	res.Err = err
	return res
}

// Timeout returns the timeout for a case.
func Timeout(c casefile.Case) time.Duration {
	if c.TimeoutMS > 0 {
		return time.Duration(c.TimeoutMS) * time.Millisecond
	}
	return DefaultTimeout
}
