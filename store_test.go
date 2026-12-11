package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useDataDir points the bot at dir for the duration of the test and restores
// the global state afterwards. dataDir and botData are globals (for now), so
// tests that use them must not run in parallel.
func useDataDir(t *testing.T, dir string) {
	t.Helper()
	oldDir := dataDir
	dataDir = dir
	t.Cleanup(func() {
		dataDir = oldDir
		botData.Metadata, botData.Players = nil, nil
		botData.Matches, botData.Season = nil, nil
	})
}

// copyFixture copies testing/<src> to <dir>/<dst>, so a fixture stage such as
// season_C_mid_season.json can be loaded under the name the bot expects.
func copyFixture(t *testing.T, dir, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testing", src))
	if err != nil {
		t.Fatalf("reading fixture %s: %v", src, err)
	}
	if err := os.WriteFile(filepath.Join(dir, dst), data, 0644); err != nil {
		t.Fatalf("writing %s: %v", dst, err)
	}
}

func TestDataDirIsUsedForLoadAndSave(t *testing.T) {
	// The tracked files must be untouched, so record them first.
	before := readTracked(t)

	dir := t.TempDir()
	copyFixture(t, dir, "metadata_C_mid_season.json", "metadata.json")
	copyFixture(t, dir, "players_B_full.json", "players.json")
	copyFixture(t, dir, "matches_B_mid_season.json", "matches.json")
	copyFixture(t, dir, "season_C_mid_season.json", "season.json")
	useDataDir(t, dir)

	if err := loadAllData(); err != nil {
		t.Fatalf("loadAllData from %s: %v", dir, err)
	}
	if len(botData.Season) == 0 {
		t.Fatal("season data is empty after loading the fixture")
	}

	// Change something, save, and check it landed in dir, not site/data.
	botData.Season["test_marker"] = "offline"
	if err := saveAllData(); err != nil {
		t.Fatalf("saveAllData: %v", err)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "season.json"))
	if err != nil {
		t.Fatalf("reading saved season.json: %v", err)
	}
	if !strings.Contains(string(saved), "test_marker") {
		t.Error("saved season.json in the temp dir does not contain the change")
	}

	after := readTracked(t)
	for name, b := range before {
		if after[name] != b {
			t.Errorf("tracked file site/data/%s changed during the test", name)
		}
	}
}

// readTracked returns the contents of the tracked data files, or an empty
// string for any that don't exist.
func readTracked(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range []string{"metadata.json", "players.json", "matches.json", "season.json"} {
		data, err := os.ReadFile(filepath.Join(defaultDataDir, name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatalf("reading tracked %s: %v", name, err)
		}
		out[name] = string(data)
	}
	return out
}
