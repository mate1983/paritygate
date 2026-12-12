package runtimecheck

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// DigestPath hashes a regular file or a tree of regular files. Tree hashes
// bind sorted relative names, directory entries and binary file digests.
// Symlinks and special files fail closed; no source or artifact is modified.
func DigestPath(path string) (kind, digest string, err error) {
	if !filepath.IsAbs(path) {
		return "", "", errors.New("artifact path must be absolute")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", "", err
	}
	if info.Mode().IsRegular() {
		sum, err := digestFile(path)
		return "file", sum, err
	}
	if !info.IsDir() {
		return "", "", errors.New("artifact must be a regular file or directory")
	}
	h := sha256.New()
	files, entries := 0, 0
	err = filepath.WalkDir(path, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if current == path {
			return nil
		}
		entries++
		if entries > 200000 {
			return errors.New("artifact tree too large")
		}
		rel, err := filepath.Rel(path, current)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			_, _ = io.WriteString(h, "D\x00"+rel+"\x00")
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("artifact tree contains a symlink or special file")
		}
		sum, err := digestFile(current)
		if err != nil {
			return err
		}
		binary, err := hex.DecodeString(sum)
		if err != nil {
			return err
		}
		_, _ = io.WriteString(h, "F\x00"+rel+"\x00")
		_, _ = h.Write(binary)
		files++
		return nil
	})
	if err != nil {
		return "", "", err
	}
	if files == 0 {
		return "", "", errors.New("artifact tree has no files")
	}
	return "tree", hex.EncodeToString(h.Sum(nil)), nil
}

func digestFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("artifact file unavailable")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", errors.New("artifact file changed")
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	after, err := f.Stat()
	if err != nil || after.Size() != opened.Size() || !after.ModTime().Equal(opened.ModTime()) {
		return "", errors.New("artifact file changed while hashing")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
