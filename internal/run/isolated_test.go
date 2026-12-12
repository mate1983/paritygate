package run

import (
	"strings"
	"testing"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
)

func TestIsolatedProcessEnvironmentDoesNotInherit(t *testing.T) {
	t.Setenv("PARITY_PRIVATE_CANARY", "must-not-leak")
	side := casefile.Side{Argv: []string{"/bin/sh", "-c", "printf '%s|%s' \"${PARITY_PRIVATE_CANARY-unset}\" \"$PARITY_DECLARED\""}}
	result := ExecuteIsolated(t.TempDir(), side, nil, time.Second, []string{"PARITY_DECLARED=present"})
	if result.Err != nil || result.ExitCode != 0 || strings.TrimSpace(string(result.Stdout)) != "unset|present" {
		t.Fatalf("environment isolation failed: %+v", result)
	}
	side.Env = []string{"PARITY_PRIVATE_CANARY=override"}
	if result := ExecuteIsolated(t.TempDir(), side, nil, time.Second, nil); result.Err == nil {
		t.Fatal("case environment override accepted")
	}
}
