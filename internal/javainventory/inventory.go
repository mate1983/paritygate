// Package javainventory runs the JDK parser without building the source tree.
package javainventory

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed Inventory.java
var helper []byte

// Run writes a candidate-only source inventory; any parse error is an error.
func Run(root, java, javac string, timeout time.Duration, stdout io.Writer) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return errors.New("invalid Java source root")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return errors.New("Java source root must be a directory")
	}
	dir, err := os.MkdirTemp("", "parity-java-inventory-")
	if err != nil {
		return errors.New("cannot create private inventory directory")
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "Inventory.java")
	if err := os.WriteFile(file, helper, 0600); err != nil {
		return errors.New("cannot prepare Java inventory helper")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	classPath := dir
	buildArgs := []string{"-proc:none", "-encoding", "UTF-8", "-d", dir}
	// The Java 8 compiler API is in the JDK's tools.jar; newer JDKs expose it
	// through their modules. Never copy or build files in the source root.
	if resolved, lookErr := exec.LookPath(javac); lookErr == nil {
		if resolved, lookErr = filepath.EvalSymlinks(resolved); lookErr == nil {
			tools := filepath.Join(filepath.Dir(filepath.Dir(resolved)), "lib", "tools.jar")
			if info, statErr := os.Stat(tools); statErr == nil && info.Mode().IsRegular() {
				classPath = strings.Join([]string{dir, tools}, string(os.PathListSeparator))
			}
		}
	}
	buildArgs = append(buildArgs, "-classpath", classPath, file)
	build := exec.CommandContext(ctx, javac, buildArgs...)
	build.Env = inventoryEnvironment()
	if err := build.Run(); err != nil {
		return fmt.Errorf("cannot compile Java inventory helper: %w", err)
	}
	cmd := exec.CommandContext(ctx, java, "-cp", classPath, "Inventory", root)
	cmd.Env = inventoryEnvironment()
	cmd.Stdout = stdout
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Java inventory incomplete: %w", err)
	}
	return nil
}

// Do not load processors, agents or alternate JVM options from the caller's
// environment while performing source-only discovery.
func inventoryEnvironment() []string {
	allowed := map[string]bool{"PATH": true, "SYSTEMROOT": true, "WINDIR": true, "TMPDIR": true, "TMP": true, "TEMP": true}
	env := make([]string, 0, len(allowed))
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		if allowed[strings.ToUpper(name)] {
			env = append(env, value)
		}
	}
	return env
}
