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

func TestNewPlayerRecordsHoldOnlyFloat64NumbersAndEveryStat(t *testing.T) {
	season := newSeasonPlayer("battler")
	standings := season["standings"].(map[string]interface{})
	wantStats := []string{"points", "wins", "losses", "game_wins", "game_losses",
		"wins_nonbounty", "losses_nonbounty", "game_wins_nonbounty", "game_losses_nonbounty"}
	if len(standings) != len(wantStats) {
		t.Errorf("standings has %d fields, want %d", len(standings), len(wantStats))
	}
	for _, k := range wantStats {
		if _, ok := standings[k].(float64); !ok {
			t.Errorf("standings[%q] = %#v, want a float64 (what JSON gives back after a reload)", k, standings[k])
		}
	}
	if season["role"] != "battler" || newSeasonPlayer("jammer")["role"] != "jammer" {
		t.Error("the role must be the one asked for")
	}

	hist := newHistoryPlayer("Nick")
	record := hist["historical_record"].(map[string]interface{})
	for _, k := range []string{"wins", "losses", "game_wins", "game_losses",
		"wins_nonbounty", "losses_nonbounty", "game_wins_nonbounty", "game_losses_nonbounty"} {
		if _, ok := record[k].(float64); !ok {
			t.Errorf("historical_record[%q] = %#v, want a float64", k, record[k])
		}
	}
	if hist["discord_nickname"] != "Nick" {
		t.Errorf("nickname = %v, want Nick", hist["discord_nickname"])
	}
}

func TestPlayersSignedUpByAnyRouteCanFinishASeasonWithoutARestart(t *testing.T) {
	// Sign up by every route, close signups, then start the next season. All
	// of it happens in memory, with no reload from disk in between, so any int
	// or missing stat in a new record would panic here.
	bot := newTestBot(t, freshLeague)
	d := newFakeDiscord()
	for _, id := range []string{"2001", "2002", "2003", "2004"} {
		d.addMember(id)
	}
	bot.handleSignup(d, signupCmd("2001", nil, "battler"))
	bot.handleSignup(d, signupCmd("2002", nil, "jammer"))
	bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "2003"), stringOpt("role", "battler")))
	bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "2004"), stringOpt("role", "jammer")))
	bot.handleLeague(d, leagueCmd(bot, "org", organizerRoles(bot), "close-signups"))

	bot.handleAdmin(d, pointsCmd(bot, "2003", 5, "add")) // reads points as float64
	bot.handleLeague(d, newSeasonCmd(bot, "01-15-2026"))

	if got := seasonMeta()["season"]; got != float64(9) {
		t.Fatalf("season = %v, want 9: starting the new season did not complete", got)
	}
	for _, id := range []string{"2001", "2002", "2003", "2004"} {
		seasons := historyPlayer(id)["seasons_played"].([]interface{})
		if len(seasons) != 1 || seasons[0] != float64(8) {
			t.Errorf("player %s seasons_played = %v, want [8]", id, seasons)
		}
	}
}

func TestAdminSignupAndSelfSignupCreateTheSameRecords(t *testing.T) {
	bot := newTestBot(t, freshLeague)
	d := newFakeDiscord()
	d.addNamedMember("2001", "Nick", "", "u")
	d.addNamedMember("2002", "Nick", "", "u")

	bot.handleSignup(d, signupCmd("2001", nil, "battler"))
	bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "2002"), stringOpt("role", "battler")))

	self, byAdmin := seasonPlayer(t, "2001"), seasonPlayer(t, "2002")
	if len(self) != len(byAdmin) {
		t.Errorf("season entries differ: self %v, admin %v", self, byAdmin)
	}
	if a, b := self["standings"].(map[string]interface{}), byAdmin["standings"].(map[string]interface{}); len(a) != len(b) {
		t.Errorf("standings differ: self has %d fields, admin has %d", len(a), len(b))
	}
	if a, b := historyPlayer("2001"), historyPlayer("2002"); len(a["historical_record"].(map[string]interface{})) != len(b["historical_record"].(map[string]interface{})) {
		t.Error("historical records differ between self signup and admin signup")
	}
}
