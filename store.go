package main

import (
	"encoding/json"
	"log"
	"os"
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
	data, err := os.ReadFile("site/data/metadata.json")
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
	data, err := os.ReadFile("site/data/players.json")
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
	data, err := os.ReadFile("site/data/matches.json")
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
	data, err := os.ReadFile("site/data/season.json")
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

// functions for saving/writing json data back
func saveMetadata() error {
	data, err := json.MarshalIndent(
		botData.Metadata,
		"",
		"    ",
	)

	if err != nil {
		log.Printf("Error saving metadata.json: %v", err)
		return err
	}

	return writeFileAtomic(
		"site/data/metadata.json",
		data,
		0644,
	)
}

func savePlayers() error {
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
		return err
	}

	return writeFileAtomic(
		"site/data/players.json",
		data,
		0644,
	)
}

func saveMatches() error {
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
		return err
	}

	return writeFileAtomic(
		"site/data/matches.json",
		data,
		0644,
	)
}

func saveSeason() error {
	data, err := json.MarshalIndent(
		botData.Season,
		"",
		"    ",
	)

	if err != nil {
		log.Printf("Error saving season.json: %v", err)
		return err
	}

	return writeFileAtomic(
		"site/data/season.json",
		data,
		0644,
	)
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
	if err := saveMetadata(); err != nil {
		return err
	}
	if err := savePlayers(); err != nil {
		return err
	}
	if err := saveMatches(); err != nil {
		return err
	}
	if err := saveSeason(); err != nil {
		return err
	}
	log.Println("All data saved to .json")
	return nil
}
