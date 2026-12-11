package main

import (
	"os"
	"strings"
	"testing"
)

// configEnvNames is every variable loadConfig reads.
var configEnvNames = []string{
	"DISCORD_TOKEN", "GUILD_ID",
	"BATTLER_ID", "JAMMER_ID", "ORGANIZER_ID", "INACTIVE_ID",
	"ADMIN_CHNL_ID", "BOUNTY_CHNL_ID", "MATCHES_CHNL_ID", "SEASON_CHNL_ID",
	"DATA_DIR",
}

// clearConfigEnv unsets every config variable for the duration of the test, so
// the developer's real environment or .env cannot leak into the result.
func clearConfigEnv(t *testing.T) {
	t.Helper()
	// DRY_RUN is deliberately not in configEnvNames, because the tests that set
	// every name to a placeholder would make it an invalid boolean. Clear it too.
	for _, name := range append([]string{"DRY_RUN"}, configEnvNames...) {
		// t.Setenv records the original value and restores it when the test
		// ends; the Unsetenv then makes the variable genuinely absent.
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatalf("unsetting %s: %v", name, err)
		}
	}
}

func TestLoadConfigReadsEveryVariable(t *testing.T) {
	clearConfigEnv(t)
	// A different value for each variable, so a field wired to the wrong
	// variable is caught.
	for _, name := range configEnvNames {
		t.Setenv(name, "value-of-"+name)
	}

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}

	want := Config{
		DiscordToken:     "value-of-DISCORD_TOKEN",
		GuildID:          "value-of-GUILD_ID",
		BattlerRoleID:    "value-of-BATTLER_ID",
		JammerRoleID:     "value-of-JAMMER_ID",
		OrganizerRoleID:  "value-of-ORGANIZER_ID",
		InactiveRoleID:   "value-of-INACTIVE_ID",
		AdminChannelID:   "value-of-ADMIN_CHNL_ID",
		BountyChannelID:  "value-of-BOUNTY_CHNL_ID",
		MatchesChannelID: "value-of-MATCHES_CHNL_ID",
		SeasonChannelID:  "value-of-SEASON_CHNL_ID",
		DataDir:          "value-of-DATA_DIR",
	}
	if cfg != want {
		t.Errorf("config = %+v\nwant     %+v", cfg, want)
	}
}

func TestLoadConfigGuildIDIsOptional(t *testing.T) {
	clearConfigEnv(t)
	for _, name := range configEnvNames {
		if name != "GUILD_ID" && name != "DATA_DIR" {
			t.Setenv(name, "x")
		}
	}

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig without GUILD_ID: %v", err)
	}
	if cfg.GuildID != "" {
		t.Errorf("GuildID = %q, want empty", cfg.GuildID)
	}
}

func TestLoadConfigDataDirDefaultsToSiteData(t *testing.T) {
	clearConfigEnv(t)
	for _, name := range configEnvNames {
		if name != "DATA_DIR" {
			t.Setenv(name, "x")
		}
	}

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig without DATA_DIR: %v", err)
	}
	if cfg.DataDir != defaultDataDir {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, defaultDataDir)
	}
}

func TestLoadConfigReportsAllMissingVariables(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DISCORD_TOKEN", "x")
	t.Setenv("BATTLER_ID", "x")
	// Everything else is unset.

	_, err := loadConfig()
	if err == nil {
		t.Fatal("expected an error for missing variables")
	}

	msg := err.Error()
	for _, name := range []string{"JAMMER_ID", "ORGANIZER_ID", "INACTIVE_ID",
		"ADMIN_CHNL_ID", "BOUNTY_CHNL_ID", "MATCHES_CHNL_ID", "SEASON_CHNL_ID"} {
		if !strings.Contains(msg, name) {
			t.Errorf("error %q does not mention %s", msg, name)
		}
	}
	// Variables that were set, and the optional GUILD_ID, are not reported.
	for _, name := range []string{"DISCORD_TOKEN", "BATTLER_ID", "GUILD_ID"} {
		if strings.Contains(msg, name) {
			t.Errorf("error %q wrongly mentions %s", msg, name)
		}
	}
}

func TestLoadConfigTreatsEmptyAsMissing(t *testing.T) {
	clearConfigEnv(t)
	for _, name := range configEnvNames {
		t.Setenv(name, "x")
	}
	t.Setenv("JAMMER_ID", "") // set, but empty

	_, err := loadConfig()
	if err == nil || !strings.Contains(err.Error(), "JAMMER_ID") {
		t.Errorf("error = %v, want one mentioning JAMMER_ID", err)
	}
}

func setRequiredConfigEnv(t *testing.T) {
	t.Helper()
	for _, name := range configEnvNames {
		t.Setenv(name, "x")
	}
}

func TestLoadConfigDryRunIsOffByDefault(t *testing.T) {
	clearConfigEnv(t)
	setRequiredConfigEnv(t)

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.DryRun {
		t.Error("DryRun = true, want false when DRY_RUN is unset")
	}
}

func TestLoadConfigReadsDryRun(t *testing.T) {
	tests := []struct {
		value string
		want  bool
	}{
		{"true", true}, {"TRUE", true}, {"1", true}, {"t", true},
		{"false", false}, {"0", false}, {"", false},
	}
	for _, tc := range tests {
		t.Run("DRY_RUN="+tc.value, func(t *testing.T) {
			clearConfigEnv(t)
			setRequiredConfigEnv(t)
			t.Setenv("DRY_RUN", tc.value)

			cfg, err := loadConfig()
			if err != nil {
				t.Fatalf("loadConfig: %v", err)
			}
			if cfg.DryRun != tc.want {
				t.Errorf("DryRun = %v, want %v", cfg.DryRun, tc.want)
			}
		})
	}
}

func TestLoadConfigRejectsADryRunValueThatIsNotABoolean(t *testing.T) {
	// A typo must stop the bot, not quietly start a real run.
	for _, bad := range []string{"ture", "yes", "on", "dry"} {
		t.Run(bad, func(t *testing.T) {
			clearConfigEnv(t)
			setRequiredConfigEnv(t)
			t.Setenv("DRY_RUN", bad)

			_, err := loadConfig()
			if err == nil || !strings.Contains(err.Error(), "DRY_RUN must be true or false") {
				t.Errorf("error = %v, want one saying DRY_RUN must be true or false", err)
			}
		})
	}
}

func TestLoadConfigReportsABadDryRunTogetherWithMissingVariables(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DRY_RUN", "ture")

	_, err := loadConfig()
	if err == nil || !strings.Contains(err.Error(), "DISCORD_TOKEN") || !strings.Contains(err.Error(), "DRY_RUN must be true or false") {
		t.Errorf("error = %v, want both the missing variables and the bad DRY_RUN", err)
	}
}
