package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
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

	// DryRun makes the bot log, and not perform, anything that changes
	// Discord: role changes, channel posts, message edits and DMs. Lookups and
	// replies to the person running a command still work. See dryRunDiscord.
	DryRun bool
}

// loadConfig reads a Config from the environment variables named in
// .env.example. Every variable except GUILD_ID, DATA_DIR and DRY_RUN is required, and an empty value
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

	// DRY_RUN is optional and off by default. A value that is not a boolean is
	// an error, because silently running for real when someone typed "ture"
	// is the one mistake dry-run exists to prevent.
	var badDryRun error
	if raw := os.Getenv("DRY_RUN"); raw != "" {
		dry, err := strconv.ParseBool(raw)
		if err != nil {
			badDryRun = fmt.Errorf("DRY_RUN must be true or false, got %q", raw)
		}
		cfg.DryRun = dry
	}

	var missing []string
	for _, v := range vars {
		*v.dest = os.Getenv(v.name)
		if v.required && *v.dest == "" {
			missing = append(missing, v.name)
		}
	}
	if len(missing) > 0 {
		err := fmt.Errorf("missing required environment variables: %s (see .env.example)", strings.Join(missing, ", "))
		if badDryRun != nil {
			err = fmt.Errorf("%w; %w", err, badDryRun)
		}
		return Config{}, err
	}
	if badDryRun != nil {
		return Config{}, badDryRun
	}
	return cfg, nil
}

// loadEnvFile loads the settings in the named env file (normally .env) into
// the environment. Variables that are already set keep their values.
func loadEnvFile(path string) error {
	if err := godotenv.Load(path); err != nil {
		return fmt.Errorf("cannot load %s: %w", path, err)
	}
	return nil
}
