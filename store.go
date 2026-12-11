package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Bot Data Structures & Functions. To store in memory rather than read/write json continually.
type BotData struct {
	Metadata map[string]interface{}
	Players  map[string]interface{}
	Matches  map[string]interface{}
	Season   map[string]interface{}

	Mutex sync.RWMutex
}

var botData BotData

// functions for loading .json data at bot startup
func loadMetadata() error {
	data, err := os.ReadFile(filepath.Join(dataDir, "metadata.json"))
	if err != nil {
		return err
	}

	err = json.Unmarshal(data, &botData.Metadata)
	if err != nil {
		return err
	}
	log.Println("metadata.json loaded")
	return nil
}

func loadPlayers() error {
	data, err := os.ReadFile(filepath.Join(dataDir, "players.json"))
	if err != nil {
		return err
	}

	err = json.Unmarshal(data, &botData.Players)
	if err != nil {
		return err
	}
	log.Println("players.json loaded")
	return nil
}

func loadMatches() error {
	data, err := os.ReadFile(filepath.Join(dataDir, "matches.json"))
	if err != nil {
		return err
	}

	err = json.Unmarshal(data, &botData.Matches)
	if err != nil {
		return err
	}
	log.Println("matches.json loaded")
	return nil
}

func loadSeason() error {
	data, err := os.ReadFile(filepath.Join(dataDir, "season.json"))
	if err != nil {
		return err
	}

	err = json.Unmarshal(data, &botData.Season)
	if err != nil {
		return err
	}
	log.Println("season.json loaded")
	return nil
}

// defaultDataDir is where the live JSON files shared with the Hugo site live.
// It is relative, so the bot must be run from the repo root unless DATA_DIR
// says otherwise.
const defaultDataDir = "site/data"

// dataDir is the folder the bot loads and saves its JSON files in. main sets
// it from Config.DataDir before anything is read.
var dataDir = defaultDataDir

// dataFile is one of the JSON files in dataDir that the bot saves.
type dataFile struct {
	name   string                 // file name inside dataDir
	encode func() ([]byte, error) // renders the current botData for this file
}

var (
	metadataFile = dataFile{"metadata.json", encodeMetadata}
	playersFile  = dataFile{"players.json", encodePlayers}
	matchesFile  = dataFile{"matches.json", encodeMatches}
	seasonFile   = dataFile{"season.json", encodeSeason}
)

// The encode functions render botData as indented JSON. They only read
// botData (plus bump last_updated), so callers hold the lock as before.
func encodeMetadata() ([]byte, error) {
	data, err := json.MarshalIndent(
		botData.Metadata,
		"",
		"    ",
	)

	if err != nil {
		log.Printf("Error saving metadata.json: %v", err)
	}
	return data, err
}

func encodePlayers() ([]byte, error) {
	//update last_updated metadata
	metadata := botData.Players["metadata"].(map[string]interface{})
	metadata["last_updated"] = time.Now().UTC().Format(time.RFC3339)

	data, err := json.MarshalIndent(
		botData.Players,
		"",
		"    ",
	)

	if err != nil {
		log.Printf("Error saving players.json: %v", err)
	}
	return data, err
}

func encodeMatches() ([]byte, error) {
	//update last_updated metadata
	metadata := botData.Matches["metadata"].(map[string]interface{})
	metadata["last_updated"] = time.Now().UTC().Format(time.RFC3339)

	data, err := json.MarshalIndent(
		botData.Matches,
		"",
		"    ",
	)

	if err != nil {
		log.Printf("Error saving matches.json: %v", err)
	}
	return data, err
}

func encodeSeason() ([]byte, error) {
	data, err := json.MarshalIndent(
		botData.Season,
		"",
		"    ",
	)

	if err != nil {
		log.Printf("Error saving season.json: %v", err)
	}
	return data, err
}

// functions for saving/writing json data back. Each saves one file. When a
// change touches several files (players.json is only ever saved together with
// season.json), call saveFiles with all of them instead of calling these one
// after another, so a crash cannot leave the files disagreeing with each other.
func saveMetadata() error { return saveFiles(metadataFile) }
func saveMatches() error  { return saveFiles(matchesFile) }
func saveSeason() error   { return saveFiles(seasonFile) }

// saveFiles writes the given files to dataDir as one all-or-nothing unit.
func saveFiles(files ...dataFile) error {
	return saveFilesIn(dataDir, files...)
}

// saveFilesIn is saveFiles with the target directory as a parameter, so tests
// can use a temporary one.
func saveFilesIn(dir string, files ...dataFile) error {
	// Render everything first. If any file cannot be encoded, nothing has
	// touched the disk yet.
	out := make([]namedData, 0, len(files))
	for _, f := range files {
		data, err := f.encode()
		if err != nil {
			return err
		}
		out = append(out, namedData{name: f.name, data: data})
	}
	return commitFiles(dir, out)
}

// functionsto load & save all data at once
func loadAllData() error {
	if err := loadMetadata(); err != nil {
		return err
	}
	if err := loadPlayers(); err != nil {
		return err
	}
	if err := loadMatches(); err != nil {
		return err
	}
	if err := loadSeason(); err != nil {
		return err
	}
	return nil
}

func saveAllData() error {
	if err := saveFiles(metadataFile, playersFile, matchesFile, seasonFile); err != nil {
		return err
	}
	log.Println("All data saved to .json")
	return nil
}

// newSeasonPlayer returns the season.json entry for a player who has just
// signed up for the season in the given role ("battler" or "jammer").
//
// Every number is a float64, because that is what encoding/json produces when
// the file is read back. Handlers such as /round close read these with
// .(float64), so an int here would make them panic until the bot restarted.
func newSeasonPlayer(role string) map[string]interface{} {
	return map[string]interface{}{
		"active": true,
		"decklist": map[string]interface{}{
			"url":      "Not Submitted",
			"name":     "",
			"approved": false,
		},
		"dropped":      false,
		"pairings":     []interface{}{},
		"opponents":    []interface{}{},
		"received_bye": false,
		"role":         role,
		"standings": map[string]interface{}{
			"points":                float64(0),
			"wins":                  float64(0),
			"losses":                float64(0),
			"game_wins":             float64(0),
			"game_losses":           float64(0),
			"wins_nonbounty":        float64(0),
			"losses_nonbounty":      float64(0),
			"game_wins_nonbounty":   float64(0),
			"game_losses_nonbounty": float64(0),
		},
	}
}

// newHistoryPlayer returns the players.json entry for a player who is new to
// the league. The numbers are float64 for the same reason as in
// newSeasonPlayer: /league new-season adds the season's results to them.
func newHistoryPlayer(nickname string) map[string]interface{} {
	return map[string]interface{}{
		"discord_nickname": nickname,
		"historical_record": map[string]interface{}{
			"game_losses":           float64(0),
			"game_wins":             float64(0),
			"losses":                float64(0),
			"wins":                  float64(0),
			"wins_nonbounty":        float64(0),
			"losses_nonbounty":      float64(0),
			"game_wins_nonbounty":   float64(0),
			"game_losses_nonbounty": float64(0),
		},
		"last_decklist": map[string]interface{}{
			"name": "",
			"url":  "",
		},
		"seasons_played": []interface{}{},
	}
}
