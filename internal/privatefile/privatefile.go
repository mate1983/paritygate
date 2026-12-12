// Package privatefile writes local parity evidence with restrictive permissions.
package privatefile

import (
	"fmt"
	"os"
	"path/filepath"
)

// Write replaces a file atomically. Captures may contain raw response values;
// restrictive permissions do not make them safe to commit or distribute.
func Write(root, subdir, name string, data []byte) error {
	base := filepath.Join(root, ".parity")
	dir := filepath.Join(base, subdir)
	for _, path := range []string{base, dir} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("evidence directory is not a regular directory")
		}
		if err := os.Chmod(path, 0o700); err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, name))
}
