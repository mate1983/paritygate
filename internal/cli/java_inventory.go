package cli

import (
	"fmt"
	"io"
	"time"

	"github.com/mate1983/paritygate/internal/gate"
	"github.com/mate1983/paritygate/internal/javainventory"
)

func cmdJavaInventory(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("java-inventory", stderr)
	root := fs.String("root", ".", "Java source root (read-only)")
	java := fs.String("java", "java", "JDK java executable")
	javac := fs.String("javac", "javac", "JDK javac executable")
	timeout := fs.Int("timeout", 300, "timeout in seconds")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	if *timeout < 1 || *timeout > 3600 || len(fs.Args()) != 0 {
		fmt.Fprintln(stderr, "parity: invalid Java inventory arguments")
		return gate.ExitBroken
	}
	if err := javainventory.Run(*root, *java, *javac, time.Duration(*timeout)*time.Second, stdout); err != nil {
		fmt.Fprintln(stderr, "parity:", err)
		return gate.ExitBroken
	}
	return gate.ExitPass
}
