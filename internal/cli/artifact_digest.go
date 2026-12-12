package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"github.com/mate1983/paritygate/internal/gate"
	"github.com/mate1983/paritygate/internal/runtimecheck"
)

func cmdArtifactDigest(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("artifact-digest", stderr)
	path := fs.String("path", "", "file or directory to fingerprint")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	if *path == "" || len(fs.Args()) != 0 {
		fmt.Fprintln(stderr, "parity: artifact-digest needs --path")
		return gate.ExitBroken
	}
	absolute, err := filepath.Abs(*path)
	if err != nil {
		fmt.Fprintln(stderr, "parity: invalid artifact path")
		return gate.ExitBroken
	}
	kind, sum, err := runtimecheck.DigestPath(absolute)
	if err != nil {
		fmt.Fprintln(stderr, "parity: cannot fingerprint artifact")
		return gate.ExitBroken
	}
	if err := json.NewEncoder(stdout).Encode(map[string]string{"kind": kind, "sha256": sum}); err != nil {
		return gate.ExitBroken
	}
	return gate.ExitPass
}
