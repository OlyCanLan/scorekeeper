package main

import (
	"fmt"
	"os"
	"strings"
)

// Config holds the settings the bot reads from its environment, normally a
// .env file (see .env.example). It is loaded once at startup by loadConfig, so
// a missing setting is reported immediately instead of surfacing later as a
// role or channel that silently never matches.
type Config struct {
	DiscordToken string // bot token from the Discord Developer Portal
	GuildID      string // server to register slash commands in; empty means global commands

	// Role IDs
	BattlerRoleID   string
	JammerRoleID    string
	OrganizerRoleID string
	InactiveRoleID  string

	// Channel IDs
	AdminChannelID   string
	BountyChannelID  string
	MatchesChannelID string
	SeasonChannelID  string

	// DataDir is the folder holding the JSON state files. It defaults to
	// defaultDataDir, which the Hugo site reads. Point it somewhere else (for
	// example .data) to run the bot without touching the tracked files.
	DataDir string
}

// loadConfig reads a Config from the environment variables named in
// .env.example. Every variable except GUILD_ID and DATA_DIR is required, and an empty value
// counts as missing. All missing variables are reported together, so one
// failed start is enough to fix a whole .env file.
func loadConfig() (Config, error) {
	var cfg Config

	vars := []struct {
		name     string
		dest     *string
		required bool
	}{
		{"DISCORD_TOKEN", &cfg.DiscordToken, true},
		{"GUILD_ID", &cfg.GuildID, false}, // optional: empty registers global commands
		{"BATTLER_ID", &cfg.BattlerRoleID, true},
		{"JAMMER_ID", &cfg.JammerRoleID, true},
		{"ORGANIZER_ID", &cfg.OrganizerRoleID, true},
		{"INACTIVE_ID", &cfg.InactiveRoleID, true},
		{"ADMIN_CHNL_ID", &cfg.AdminChannelID, true},
		{"BOUNTY_CHNL_ID", &cfg.BountyChannelID, true},
		{"MATCHES_CHNL_ID", &cfg.MatchesChannelID, true},
		{"SEASON_CHNL_ID", &cfg.SeasonChannelID, true},
	}

	// Optional settings with a default. Unlike the table above, an empty value
	// falls back to the default instead of being an error.
	cfg.DataDir = os.Getenv("DATA_DIR")
	if cfg.DataDir == "" {
		cfg.DataDir = defaultDataDir
	}

	var missing []string
	for _, v := range vars {
		*v.dest = os.Getenv(v.name)
		if v.required && *v.dest == "" {
			missing = append(missing, v.name)
		}
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s (see .env.example)", strings.Join(missing, ", "))
	}
	return cfg, nil
}
