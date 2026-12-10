package main

import (
	"os"
	"path/filepath"
)

// writeFileAtomic writes data to path so that a crash part-way through can
// never leave path empty or half-written. It has the same shape as
// os.WriteFile, so it can be swapped in directly.
//
// os.WriteFile truncates the target before writing, so a crash in between
// loses the old contents. Here the data goes to a temporary file in the same
// directory first, and only a finished file is renamed over path. Within one
// filesystem the rename is atomic: path is always either the complete old
// file or the complete new one.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	// The temp file must be in the same directory as path, because rename is
	// only atomic within one filesystem. The name does not end in .json, so
	// Hugo never mistakes a leftover for data.
	dir, base := filepath.Dir(path), filepath.Base(path)
	tmp, err := os.CreateTemp(dir, "."+base+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()

	// Remove the temp file on every failure path. After a successful rename
	// it no longer exists under this name, so it is skipped.
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	// Flush to disk before the rename, so the new name never points at data
	// that was only in memory.
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// CreateTemp makes files with mode 0600. Restore the mode the caller asked
	// for so Hugo and other readers can still open the file.
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	renamed = true
	return nil
}

// namedData is the new contents for one file inside a data directory.
type namedData struct {
	name string
	data []byte
}

// commitFiles writes each file in dir in turn. Every file is written
// atomically, but a crash between two files leaves them out of step.
func commitFiles(dir string, files []namedData) error {
	for _, f := range files {
		if err := writeFileAtomic(filepath.Join(dir, f.name), f.data, 0644); err != nil {
			return err
		}
	}
	return nil
}
