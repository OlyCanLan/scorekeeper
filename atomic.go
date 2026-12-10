package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// Saving several files as one unit.
//
// writeFileAtomic makes each file safe on its own, but a change that touches
// several files (a signup updates season.json and players.json) would still
// be vulnerable: a crash between the two writes leaves one file new and the
// other old. commitFiles closes that gap with a small commit protocol:
//
//  1. Write every new file under a staged name (.<name>.staged.tmp). The live
//     files are not touched, so a crash here changes nothing.
//  2. Write a commit marker listing the files. Once the marker exists the
//     save is decided: it will be completed even if the process dies.
//  3. Rename each staged file over its live file, then remove the marker.
//
// If the process dies after step 2, recoverPendingSave finishes the renames
// at the next startup. If it dies before, the staged files are discarded.
// Either way the files are all old or all new.

// namedData is the new contents for one file inside a data directory.
type namedData struct {
	name string
	data []byte
}

// commitMarkerName is the file whose existence means a multi-file save has
// been decided and must be completed. It ends in .tmp so it is gitignored.
const commitMarkerName = ".save-commit.tmp"

// saveMu serialises saves, because they share the staged and marker names.
var saveMu sync.Mutex

func stagedPath(dir, name string) string {
	return filepath.Join(dir, "."+name+".staged.tmp")
}

// commitFiles saves all the files in dir as one unit: afterwards either every
// file has its new contents or (after a crash and recoverPendingSave) none do.
func commitFiles(dir string, files []namedData) error {
	saveMu.Lock()
	defer saveMu.Unlock()

	// One file needs no protocol: writeFileAtomic alone is enough.
	if len(files) == 1 {
		return writeFileAtomic(filepath.Join(dir, files[0].name), files[0].data, 0644)
	}

	names := make([]string, 0, len(files))
	for _, f := range files {
		if filepath.Base(f.name) != f.name {
			return fmt.Errorf("invalid data file name %q", f.name)
		}
		names = append(names, f.name)
	}

	// 1. Stage every file. Nothing live has changed yet.
	for _, f := range files {
		if err := writeFileAtomic(stagedPath(dir, f.name), f.data, 0644); err != nil {
			discardStaged(dir, names)
			return err
		}
	}

	// 2. Commit marker. After this the save will be completed.
	marker := filepath.Join(dir, commitMarkerName)
	if err := writeFileAtomic(marker, []byte(strings.Join(names, "\n")), 0644); err != nil {
		discardStaged(dir, names)
		return err
	}

	// 3. Move the staged files into place. If this fails part-way the marker
	// stays, and recoverPendingSave finishes the job at the next startup.
	return rollForward(dir, names)
}

// rollForward renames each staged file over its live file, then removes the
// commit marker. It is safe to repeat: a staged file that is already gone
// was renamed on an earlier attempt.
func rollForward(dir string, names []string) error {
	for _, name := range names {
		err := os.Rename(stagedPath(dir, name), filepath.Join(dir, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.Remove(filepath.Join(dir, commitMarkerName))
}

// discardStaged removes staged files after a failed save. Removal errors are
// ignored because the originals are what matter and they were never touched.
func discardStaged(dir string, names []string) {
	for _, name := range names {
		_ = os.Remove(stagedPath(dir, name))
	}
}

// recoverPendingSave repairs the data directory after a crash during a
// multi-file save. Call it once at startup, before loading any data.
//
// If a commit marker exists the save was decided, so it is completed. If not,
// any staged files are leftovers from a save that never committed, and they
// are deleted, which leaves the old files exactly as they were.
func recoverPendingSave(dir string) error {
	saveMu.Lock()
	defer saveMu.Unlock()

	marker := filepath.Join(dir, commitMarkerName)
	raw, err := os.ReadFile(marker)
	if errors.Is(err, fs.ErrNotExist) {
		leftovers, globErr := filepath.Glob(filepath.Join(dir, ".*.staged.tmp"))
		if globErr != nil {
			return globErr
		}
		for _, p := range leftovers {
			log.Printf("Discarding unfinished save file %s", p)
			if err := os.Remove(p); err != nil {
				return err
			}
		}
		return nil
	}
	if err != nil {
		return err
	}

	names := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for _, name := range names {
		// The marker is our own file, but never trust a name to stay inside dir.
		if name == "" || filepath.Base(name) != name {
			return fmt.Errorf("commit marker lists invalid file name %q", name)
		}
	}
	log.Printf("Completing interrupted save of %s", strings.Join(names, ", "))
	return rollForward(dir, names)
}
