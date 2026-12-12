// Package run executes one side of a case with a timeout.
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
)

// DefaultTimeout applies when a case does not set timeout_ms.
const DefaultTimeout = 30 * time.Second

// MaxOutput limits each captured command stream independently.
const MaxOutput = 32 << 20

var errOutputLimit = errors.New("command output limit exceeded")

type limitedBuffer struct {
	buffer   bytes.Buffer
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := MaxOutput - b.buffer.Len()
	if len(p) > remaining {
		b.exceeded = true
		if remaining > 0 {
			_, _ = b.buffer.Write(p[:remaining])
		}
		return remaining, errOutputLimit
	}
	return b.buffer.Write(p)
}

func (b *limitedBuffer) Bytes() []byte { return b.buffer.Bytes() }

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
	return execute(root, side, stdin, timeout, nil, false)
}

// ExecuteIsolated runs a process with exactly the supplied environment, with
// no inherited variables or case-level overrides.
func ExecuteIsolated(root string, side casefile.Side, stdin []byte, timeout time.Duration, environment []string) Result {
	if len(side.Env) != 0 {
		return Result{ExitCode: -1, Err: errors.New("case environment conflicts with process contract")}
	}
	return execute(root, side, stdin, timeout, environment, true)
}

func execute(root string, side casefile.Side, stdin []byte, timeout time.Duration, environment []string, isolated bool) Result {
	ctx := context.Background()
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	base, err := filepath.Abs(root)
	if err != nil {
		return Result{ExitCode: -1, Err: err}
	}
	if side.Dir != "" {
		if filepath.IsAbs(side.Dir) {
			base = side.Dir
		} else {
			base = filepath.Join(base, side.Dir)
		}
	}
	argv := append([]string(nil), side.Argv...)
	if strings.ContainsAny(argv[0], `/\`) {
		if !filepath.IsAbs(argv[0]) {
			argv[0] = filepath.Join(base, argv[0])
		}
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	configureProcess(cmd)
	cmd.Dir = base
	if isolated {
		cmd.Env = make([]string, len(environment))
		copy(cmd.Env, environment)
	} else {
		cmd.Env = append(os.Environ(), side.Env...)
	}
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}

	var stdout, stderr limitedBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if stdout.exceeded || stderr.exceeded {
		res.ExitCode = -1
		res.Err = fmt.Errorf("command output exceeds %d-byte stream limit", MaxOutput)
		return res
	}
	if err == nil {
		return res
	}
	// A process killed by CommandContext commonly returns *exec.ExitError.
	// Check the context first so two timed-out processes cannot compare equal.
	if ctx.Err() == context.DeadlineExceeded {
		res.ExitCode = -1
		res.Err = errors.New("timed out")
		return res
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res
	}
	res.ExitCode = -1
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
