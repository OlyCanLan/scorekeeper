package main

import (
	"sort"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// The handlers read options and subcommands by name or position, so a schema
// that drifts from them only shows up as a failed command in Discord. These
// tests pin the schema to what the handlers (and the other tests) expect.

// schemaOf lists, for every command, its subcommands and options as
// "name" or "sub/option" strings.
func schemaOf() map[string][]string {
	out := map[string][]string{}
	for _, c := range commands {
		var parts []string
		for _, o := range c.Options {
			if o.Type == discordgo.ApplicationCommandOptionSubCommand {
				parts = append(parts, o.Name)
				for _, so := range o.Options {
					parts = append(parts, o.Name+"/"+so.Name)
				}
				continue
			}
			parts = append(parts, o.Name)
		}
		sort.Strings(parts)
		out[c.Name] = parts
	}
	return out
}

func TestSlashCommandSchemaMatchesWhatTheHandlersExpect(t *testing.T) {
	want := map[string][]string{
		"result": {"bounty", "loser", "result", "winner"},
		"signup": {"battler", "decklist", "decklist/name", "decklist/url", "jammer"},
		"drop":   {"reason"},
		"league": {"close-signups", "new-season", "new-season/start-date", "open-signups"},
		"round":  {"check", "close", "new", "post"},
		"admin": {
			"match-delete", "match-delete/matchid",
			"match-edit", "match-edit/bounty", "match-edit/loser", "match-edit/matchid", "match-edit/result", "match-edit/winner",
			"player-decklist", "player-decklist/decklist", "player-decklist/name", "player-decklist/player",
			"player-drop", "player-drop/player",
			"player-info", "player-info/player",
			"player-points", "player-points/player", "player-points/points", "player-points/type",
			"player-signup", "player-signup/player", "player-signup/role",
		},
	}
	got := schemaOf()
	for name, parts := range want {
		sort.Strings(parts)
		if strings.Join(got[name], " ") != strings.Join(parts, " ") {
			t.Errorf("/%s:\n got  %v\n want %v", name, got[name], parts)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("/%s is in the schema but has no handler expectations; add it to this test", name)
		}
	}
}

func TestSlashCommandsAreValidForDiscord(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range commands {
		if seen[c.Name] {
			t.Errorf("command /%s is defined twice", c.Name)
		}
		seen[c.Name] = true
		if c.Name != strings.ToLower(c.Name) || strings.Contains(c.Name, " ") {
			t.Errorf("command name %q must be lowercase with no spaces", c.Name)
		}
		if c.Description == "" || len(c.Description) > 100 {
			t.Errorf("/%s description must be 1-100 characters, got %d", c.Name, len(c.Description))
		}
		if len(c.Options) > 25 {
			t.Errorf("/%s has %d options, Discord allows 25", c.Name, len(c.Options))
		}
		// Required options must come before optional ones, or Discord rejects the command.
		checkOrder := func(where string, opts []*discordgo.ApplicationCommandOption) {
			optional := false
			for _, o := range opts {
				if o.Type == discordgo.ApplicationCommandOptionSubCommand {
					continue
				}
				if o.Description == "" {
					t.Errorf("%s option %q has no description", where, o.Name)
				}
				if !o.Required {
					optional = true
				} else if optional {
					t.Errorf("%s: required option %q comes after an optional one", where, o.Name)
				}
			}
		}
		checkOrder("/"+c.Name, c.Options)
		for _, o := range c.Options {
			if o.Type == discordgo.ApplicationCommandOptionSubCommand {
				checkOrder("/"+c.Name+" "+o.Name, o.Options)
			}
		}
	}
}

func TestResultChoicesAreTheOnlyScoresPlayersCanReport(t *testing.T) {
	// Round close splits "X-Y" on the dash, so every choice must be that shape.
	for _, c := range commands {
		if c.Name != "result" {
			continue
		}
		for _, o := range c.Options {
			if o.Name != "result" {
				continue
			}
			var values []string
			for _, ch := range o.Choices {
				values = append(values, ch.Value.(string))
			}
			sort.Strings(values)
			if strings.Join(values, ",") != "0-0,2-0,2-1" {
				t.Errorf("result choices = %v, want 0-0, 2-0, 2-1 (a concession is 0-0)", values)
			}
		}
	}
}
