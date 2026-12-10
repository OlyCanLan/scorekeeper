package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// listDir returns the names of the entries in dir.
func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading dir: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestWriteFileAtomicCreatesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")

	if err := writeFileAtomic(path, []byte(`{"a":1}`), 0644); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading result: %v", err)
	}
	if string(got) != `{"a":1}` {
		t.Errorf("contents = %q, want %q", got, `{"a":1}`)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0644 {
		t.Errorf("mode = %v, want 0644", info.Mode().Perm())
	}
}

func TestWriteFileAtomicReplacesExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	if err := os.WriteFile(path, []byte("old contents that are longer"), 0644); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := writeFileAtomic(path, []byte("new"), 0644); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading result: %v", err)
	}
	if string(got) != "new" {
		t.Errorf("contents = %q, want %q", got, "new")
	}
}

func TestWriteFileAtomicLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")

	if err := writeFileAtomic(path, []byte("x"), 0644); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}

	names := listDir(t, dir)
	if len(names) != 1 || names[0] != "data.json" {
		t.Errorf("directory entries = %v, want only [data.json]", names)
	}
}

func TestWriteFileAtomicFailureKeepsOriginal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	if err := os.WriteFile(path, []byte("original"), 0644); err != nil {
		t.Fatalf("setup: %v", err)
	}

	// Make the final rename fail: the target is a non-empty directory, so a
	// file cannot be renamed over it. The temp file has already been written
	// by then, which makes this a good test of the cleanup path.
	blocked := filepath.Join(dir, "blocked")
	if err := os.Mkdir(blocked, 0755); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := os.WriteFile(filepath.Join(blocked, "keep"), []byte("x"), 0644); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := writeFileAtomic(blocked, []byte("new"), 0644); err == nil {
		t.Fatal("expected an error when the target is a non-empty directory")
	}

	// The unrelated original file is untouched.
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "original" {
		t.Errorf("original file = %q, %v; want %q", got, err, "original")
	}
	// No temp file was left behind.
	for _, name := range listDir(t, dir) {
		if name != "data.json" && name != "blocked" {
			t.Errorf("leftover entry %q", name)
		}
	}
}

func TestWriteFileAtomicMissingDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-such-dir", "data.json")

	if err := writeFileAtomic(path, []byte("x"), 0644); err == nil {
		t.Fatal("expected an error when the directory does not exist")
	}
}

// writeFile and readFile keep the multi-file tests short.
func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
		t.Fatalf("setup: %v", err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(got)
}

// assertFiles checks that dir contains exactly the given files and contents.
func assertFiles(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	names := listDir(t, dir)
	if len(names) != len(want) {
		t.Errorf("directory entries = %v, want %d files", names, len(want))
	}
	for name, contents := range want {
		if got := readFile(t, filepath.Join(dir, name)); got != contents {
			t.Errorf("%s = %q, want %q", name, got, contents)
		}
	}
}

func TestCommitFilesWritesAllFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "old a")
	writeFile(t, filepath.Join(dir, "b.json"), "old b")

	err := commitFiles(dir, []namedData{
		{name: "a.json", data: []byte("new a")},
		{name: "b.json", data: []byte("new b")},
	})
	if err != nil {
		t.Fatalf("commitFiles: %v", err)
	}

	// Only the two live files remain: no staged files, no commit marker.
	assertFiles(t, dir, map[string]string{"a.json": "new a", "b.json": "new b"})
}

func TestCommitFilesRejectsNamesOutsideDir(t *testing.T) {
	dir := t.TempDir()

	err := commitFiles(dir, []namedData{
		{name: "a.json", data: []byte("x")},
		{name: "../escape.json", data: []byte("y")},
	})
	if err == nil {
		t.Fatal("expected an error for a name that escapes the directory")
	}
	assertFiles(t, dir, map[string]string{})
}

func TestSaveFilesInEncodeFailureTouchesNothing(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "old a")
	writeFile(t, filepath.Join(dir, "b.json"), "old b")

	err := saveFilesIn(dir,
		dataFile{"a.json", func() ([]byte, error) { return []byte("new a"), nil }},
		dataFile{"b.json", func() ([]byte, error) { return nil, errors.New("cannot encode") }},
	)
	if err == nil {
		t.Fatal("expected the encode error to be returned")
	}

	// Encoding happens before any writing, so both files are exactly as before.
	assertFiles(t, dir, map[string]string{"a.json": "old a", "b.json": "old b"})
}

// Crash after the commit marker was written but before any rename.
func TestRecoverCompletesCommittedSave(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "old a")
	writeFile(t, filepath.Join(dir, "b.json"), "old b")
	writeFile(t, stagedPath(dir, "a.json"), "new a")
	writeFile(t, stagedPath(dir, "b.json"), "new b")
	writeFile(t, filepath.Join(dir, commitMarkerName), "a.json\nb.json")

	if err := recoverPendingSave(dir); err != nil {
		t.Fatalf("recoverPendingSave: %v", err)
	}

	assertFiles(t, dir, map[string]string{"a.json": "new a", "b.json": "new b"})
}

// Crash half-way through the renames: a.json is already new, b.json is not.
func TestRecoverFinishesPartialRenames(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "new a") // already renamed
	writeFile(t, filepath.Join(dir, "b.json"), "old b")
	writeFile(t, stagedPath(dir, "b.json"), "new b")
	writeFile(t, filepath.Join(dir, commitMarkerName), "a.json\nb.json")

	if err := recoverPendingSave(dir); err != nil {
		t.Fatalf("recoverPendingSave: %v", err)
	}

	assertFiles(t, dir, map[string]string{"a.json": "new a", "b.json": "new b"})
}

// Crash while staging: no commit marker, so the old files must be kept.
func TestRecoverDiscardsUncommittedSave(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "old a")
	writeFile(t, filepath.Join(dir, "b.json"), "old b")
	writeFile(t, stagedPath(dir, "a.json"), "new a")
	writeFile(t, stagedPath(dir, "b.json"), "half-written")

	if err := recoverPendingSave(dir); err != nil {
		t.Fatalf("recoverPendingSave: %v", err)
	}

	assertFiles(t, dir, map[string]string{"a.json": "old a", "b.json": "old b"})
}

func TestRecoverWithNothingPending(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "a")

	if err := recoverPendingSave(dir); err != nil {
		t.Fatalf("recoverPendingSave: %v", err)
	}
	assertFiles(t, dir, map[string]string{"a.json": "a"})
}

func TestRecoverRejectsMarkerNamingOtherDirectories(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "data")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatalf("setup: %v", err)
	}
	writeFile(t, filepath.Join(dir, commitMarkerName), "../victim.json")
	writeFile(t, filepath.Join(parent, ".victim.json.staged.tmp"), "x")

	if err := recoverPendingSave(dir); err == nil {
		t.Fatal("expected an error for a marker naming a file outside the directory")
	}
	if _, err := os.Stat(filepath.Join(parent, "victim.json")); err == nil {
		t.Error("recovery wrote a file outside the data directory")
	}
}

// A rename that fails after the commit point must leave the marker behind, so
// the next startup can finish the save.
func TestFailedRenameKeepsMarkerForRecovery(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "old a")
	// b.json is a non-empty directory, so renaming a file over it fails.
	blocked := filepath.Join(dir, "b.json")
	if err := os.Mkdir(blocked, 0755); err != nil {
		t.Fatalf("setup: %v", err)
	}
	writeFile(t, filepath.Join(blocked, "keep"), "x")

	err := commitFiles(dir, []namedData{
		{name: "a.json", data: []byte("new a")},
		{name: "b.json", data: []byte("new b")},
	})
	if err == nil {
		t.Fatal("expected the failed rename to be reported")
	}
	if _, statErr := os.Stat(filepath.Join(dir, commitMarkerName)); statErr != nil {
		t.Fatalf("commit marker should remain after a failed rename: %v", statErr)
	}

	// Clear the obstacle and "restart": recovery completes the save.
	if err := os.RemoveAll(blocked); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := recoverPendingSave(dir); err != nil {
		t.Fatalf("recoverPendingSave: %v", err)
	}
	assertFiles(t, dir, map[string]string{"a.json": "new a", "b.json": "new b"})
}

// If the commit marker cannot be written, the save never became final, so the
// live files must still be the old ones.
func TestMarkerWriteFailureLeavesLiveFilesUntouched(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "old a")
	writeFile(t, filepath.Join(dir, "b.json"), "old b")
	// Make the marker unwritable: its path is a non-empty directory.
	marker := filepath.Join(dir, commitMarkerName)
	if err := os.Mkdir(marker, 0755); err != nil {
		t.Fatalf("setup: %v", err)
	}
	writeFile(t, filepath.Join(marker, "keep"), "x")

	err := commitFiles(dir, []namedData{
		{name: "a.json", data: []byte("new a")},
		{name: "b.json", data: []byte("new b")},
	})
	if err == nil {
		t.Fatal("expected an error when the commit marker cannot be written")
	}

	if got := readFile(t, filepath.Join(dir, "a.json")); got != "old a" {
		t.Errorf("a.json = %q, want it untouched", got)
	}
	if got := readFile(t, filepath.Join(dir, "b.json")); got != "old b" {
		t.Errorf("b.json = %q, want it untouched", got)
	}
	// The staged copies are cleaned up, not left for recovery to trip over.
	for _, name := range []string{"a.json", "b.json"} {
		if _, err := os.Stat(stagedPath(dir, name)); err == nil {
			t.Errorf("staged file for %s was left behind", name)
		}
	}
}

// If staging the second file fails, the first file's staged copy is removed
// and nothing live changes.
func TestStagingFailureCleansUpAndKeepsOldFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), "old a")
	writeFile(t, filepath.Join(dir, "b.json"), "old b")
	// Make b's staged path unwritable.
	blocked := stagedPath(dir, "b.json")
	if err := os.Mkdir(blocked, 0755); err != nil {
		t.Fatalf("setup: %v", err)
	}
	writeFile(t, filepath.Join(blocked, "keep"), "x")

	err := commitFiles(dir, []namedData{
		{name: "a.json", data: []byte("new a")},
		{name: "b.json", data: []byte("new b")},
	})
	if err == nil {
		t.Fatal("expected an error when staging fails")
	}

	if got := readFile(t, filepath.Join(dir, "a.json")); got != "old a" {
		t.Errorf("a.json = %q, want it untouched", got)
	}
	if _, err := os.Stat(stagedPath(dir, "a.json")); err == nil {
		t.Error("staged copy of a.json was left behind")
	}
	if _, err := os.Stat(filepath.Join(dir, commitMarkerName)); err == nil {
		t.Error("a commit marker exists for a save that never committed")
	}
}
