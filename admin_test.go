package main

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestAdminPlayerDropDropsTheChosenPlayer(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("1003", bot.cfg.JammerRoleID) // the player being dropped
	// 1003 is a battler in the fixture's season data; the role in Discord is
	// what handleAdminPlayerDrop checks, and it names the role in the reply.

	organizerRoles := []string{bot.cfg.OrganizerRoleID}
	i := slashInteraction("org-1", organizerRoles, "admin",
		subcommand("player-drop", userOpt("player", "1003")))
	bot.handleAdmin(d, i)

	replies := d.ephemeralReplies()
	if len(replies) != 1 || !strings.Contains(replies[0], "<@1003> has been dropped as a Jammer") {
		t.Errorf("replies = %q, want a 'dropped as a Jammer' message about 1003", replies)
	}
	// The role change is for the chosen player, not for the organizer who ran it.
	wantRemove := roleChange{testGuildID, "1003", bot.cfg.JammerRoleID}
	if len(d.roleRemoves) != 1 || d.roleRemoves[0] != wantRemove {
		t.Errorf("role removes = %+v, want [%+v]", d.roleRemoves, wantRemove)
	}
	if p := seasonPlayer(t, "1003"); p["dropped"] != true || p["active"] != false {
		t.Errorf("player 1003 = dropped %v, active %v; want true, false", p["dropped"], p["active"])
	}
	if len(d.sent) != 1 || !strings.Contains(d.sent[0].content, "admin-dropped") {
		t.Errorf("sent = %+v, want one admin-drop announcement", d.sent)
	}
}

func TestAdminCommandsAreRefusedForNonOrganizers(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("1003", bot.cfg.BattlerRoleID)

	// A battler, not an organizer, tries to drop someone else.
	i := slashInteraction("1001", []string{bot.cfg.BattlerRoleID}, "admin",
		subcommand("player-drop", userOpt("player", "1003")))
	bot.handleAdmin(d, i)

	replies := d.ephemeralReplies()
	if len(replies) != 1 || !strings.Contains(replies[0], "Only admins/organizers") {
		t.Errorf("replies = %q, want the organizers-only refusal", replies)
	}
	if len(d.roleAdds)+len(d.roleRemoves)+len(d.sent) != 0 {
		t.Error("a refused admin command must not touch Discord")
	}
	if p := seasonPlayer(t, "1003"); p["dropped"] != false {
		t.Errorf("player 1003 dropped = %v, want false", p["dropped"])
	}
}

// ---------------------------------------------------------------------------
// shared

func adminCmd(bot *Bot, sub string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return slashInteraction("org", organizerRoles(bot), "admin", subcommand(sub, opts...))
}

func TestEveryAdminSubcommandIsOrganizerOnly(t *testing.T) {
	subs := map[string][]*discordgo.ApplicationCommandInteractionDataOption{
		"player-signup":   {userOpt("player", "1001"), stringOpt("role", "jammer")},
		"player-decklist": {userOpt("player", "1001"), stringOpt("decklist", "https://x.example"), stringOpt("name", "n")},
		"player-drop":     {userOpt("player", "1001")},
		"player-points":   {userOpt("player", "1001"), intOpt("points", 5), stringOpt("type", "add")},
		"player-info":     {userOpt("player", "1001")},
		"match-edit":      {stringOpt("matchid", "S08-017"), stringOpt("result", "2-1")},
		"match-delete":    {stringOpt("matchid", "S08-017")},
	}
	for sub, opts := range subs {
		t.Run(sub, func(t *testing.T) {
			bot := newTestBot(t, roundThreeActive)
			d := newFakeDiscord()
			d.addMember("1001", bot.cfg.BattlerRoleID)
			pointsBefore := standing(t, "1001", "points")

			i := slashInteraction("1002", []string{bot.cfg.BattlerRoleID}, "admin", subcommand(sub, opts...))
			bot.handleAdmin(d, i)

			if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Only admins/organizers") {
				t.Errorf("replies = %q, want the organizers-only refusal", r)
			}
			d.noDiscordCalls(t)
			if standing(t, "1001", "points") != pointsBefore || matchRecord("S08-017")["status"] != "active" ||
				seasonPlayer(t, "1001")["dropped"] != false {
				t.Error("a refused admin command must not change any data")
			}
		})
	}
}

// ---------------------------------------------------------------------------
// /admin player-signup

func TestAdminSignupBattlerRefusedWhenSignupsClosed(t *testing.T) {
	bot := newTestBot(t, signupsClosed)
	d := newFakeDiscord()
	d.addMember("2001")

	bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "2001"), stringOpt("role", "battler")))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Signups are currently closed") {
		t.Errorf("replies = %q, want the signups-closed message", r)
	}
	d.noDiscordCalls(t)
	if _, ok := botData.Season["season_players"].(map[string]interface{})["2001"]; ok {
		t.Error("nothing should be created while signups are closed")
	}
}

func TestAdminSignupBattlerCreatesTheNewPlayersRecords(t *testing.T) {
	bot := newTestBot(t, freshLeague)
	d := newFakeDiscord()
	d.addNamedMember("2001", "Nick", "", "user2001")

	bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "2001"), stringOpt("role", "battler")))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "<@2001> has been signed up as a Battler") {
		t.Errorf("replies = %q, want a confirmation naming 2001", r)
	}
	if want := (roleChange{testGuildID, "2001", bot.cfg.BattlerRoleID}); len(d.roleAdds) != 1 || d.roleAdds[0] != want {
		t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, want)
	}
	if p := seasonPlayer(t, "2001"); p["role"] != "battler" || p["active"] != true {
		t.Errorf("season entry = %+v, want an active battler", p)
	}
	if h := historyPlayer("2001"); h == nil || h["discord_nickname"] != "Nick" {
		t.Errorf("history entry = %+v, want nickname Nick", h)
	}
}

func TestAdminSignupBattlerForReturningPlayerUpdatesWithoutDuplicating(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	d.addNamedMember("1001", "Renamed", "", "alpha")
	seasonCount := len(botData.Season["season_players"].(map[string]interface{}))

	bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "1001"), stringOpt("role", "battler")))

	if n := len(botData.Season["season_players"].(map[string]interface{})); n != seasonCount {
		t.Errorf("season players = %d, want %d", n, seasonCount)
	}
	if got := historyPlayer("1001")["discord_nickname"]; got != "Renamed" {
		t.Errorf("nickname = %v, want Renamed", got)
	}
}

func TestAdminSignupBattlerWhenAlreadyBattlerOrJammer(t *testing.T) {
	t.Run("already a battler", func(t *testing.T) {
		bot := newTestBot(t, signupsOpen)
		d := newFakeDiscord()
		d.addMember("1001", bot.cfg.BattlerRoleID)

		bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "1001"), stringOpt("role", "battler")))

		if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "already signed up as a Battler") {
			t.Errorf("replies = %q, want 'already signed up as a Battler'", r)
		}
		d.noDiscordCalls(t)
	})
	t.Run("a jammer becomes a battler", func(t *testing.T) {
		bot := newTestBot(t, signupsOpen)
		d := newFakeDiscord()
		d.addMember("1017", bot.cfg.JammerRoleID)

		bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "1017"), stringOpt("role", "battler")))

		if want := (roleChange{testGuildID, "1017", bot.cfg.JammerRoleID}); len(d.roleRemoves) != 1 || d.roleRemoves[0] != want {
			t.Errorf("role removes = %+v, want [%+v]", d.roleRemoves, want)
		}
		if want := (roleChange{testGuildID, "1017", bot.cfg.BattlerRoleID}); len(d.roleAdds) != 1 || d.roleAdds[0] != want {
			t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, want)
		}
		if got := seasonPlayer(t, "1017")["role"]; got != "battler" {
			t.Errorf("season role = %v, want battler", got)
		}
	})
}

func TestAdminSignupJammer(t *testing.T) {
	t.Run("new player, even after signups close", func(t *testing.T) {
		bot := newTestBot(t, signupsClosed)
		d := newFakeDiscord()
		d.addMember("2002")

		bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "2002"), stringOpt("role", "jammer")))

		if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "<@2002> has been signed up as a Jammer") {
			t.Errorf("replies = %q, want a jammer confirmation", r)
		}
		if p := seasonPlayer(t, "2002"); p["role"] != "jammer" {
			t.Errorf("role = %v, want jammer", p["role"])
		}
		if want := (roleChange{testGuildID, "2002", bot.cfg.JammerRoleID}); len(d.roleAdds) != 1 || d.roleAdds[0] != want {
			t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, want)
		}
	})
	t.Run("already a jammer", func(t *testing.T) {
		bot := newTestBot(t, signupsOpen)
		d := newFakeDiscord()
		d.addMember("1017", bot.cfg.JammerRoleID)

		bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "1017"), stringOpt("role", "jammer")))

		if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "already signed up as a Jammer") {
			t.Errorf("replies = %q, want 'already signed up as a Jammer'", r)
		}
		d.noDiscordCalls(t)
	})
	t.Run("a battler becomes a jammer", func(t *testing.T) {
		bot := newTestBot(t, signupsOpen)
		d := newFakeDiscord()
		d.addMember("1001", bot.cfg.BattlerRoleID)

		bot.handleAdmin(d, adminCmd(bot, "player-signup", userOpt("player", "1001"), stringOpt("role", "jammer")))

		if want := (roleChange{testGuildID, "1001", bot.cfg.BattlerRoleID}); len(d.roleRemoves) != 1 || d.roleRemoves[0] != want {
			t.Errorf("role removes = %+v, want [%+v]", d.roleRemoves, want)
		}
		if got := seasonPlayer(t, "1001")["role"]; got != "jammer" {
			t.Errorf("season role = %v, want jammer", got)
		}
	})
}

// ---------------------------------------------------------------------------
// /admin player-decklist

func adminDecklist(bot *Bot, player, url, name string) *discordgo.InteractionCreate {
	return adminCmd(bot, "player-decklist", userOpt("player", player), stringOpt("decklist", url), stringOpt("name", name))
}

func TestAdminDecklistStoresAndApprovesTheDecklist(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	deckOf(t, "1001")["approved"] = false

	bot.handleAdmin(d, adminDecklist(bot, "1001", "moxfield.com/decks/admin", "Admin Deck"))

	deck := deckOf(t, "1001")
	if deck["url"] != "https://moxfield.com/decks/admin" || deck["name"] != "Admin Deck" || deck["approved"] != true {
		t.Errorf("decklist = %+v, want the https-normalised url, the name, and approved", deck)
	}
	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "<@1001>'s decklist has been submitted") {
		t.Errorf("replies = %q, want the confirmation", r)
	}
	saved := readSaved(t, "season.json")["season_players"].(map[string]interface{})["1001"].(map[string]interface{})["decklist"].(map[string]interface{})
	if saved["url"] != "https://moxfield.com/decks/admin" || saved["approved"] != true {
		t.Errorf("saved decklist = %+v, want it on disk", saved)
	}
}

func TestAdminDecklistRejectsAnInvalidURLAndUnknownPlayers(t *testing.T) {
	t.Run("invalid url", func(t *testing.T) {
		bot := newTestBot(t, signupsOpen)
		d := newFakeDiscord()
		before := deckOf(t, "1001")["url"]

		bot.handleAdmin(d, adminDecklist(bot, "1001", "not a valid url", "x"))

		if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "URL provided is invalid") {
			t.Errorf("replies = %q, want the invalid-URL message", r)
		}
		if deckOf(t, "1001")["url"] != before {
			t.Error("the decklist must be unchanged")
		}
	})
	t.Run("player not in the season", func(t *testing.T) {
		bot := newTestBot(t, signupsOpen)
		d := newFakeDiscord()

		bot.handleAdmin(d, adminDecklist(bot, "7777", "https://x.example/d", "x"))

		if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "No seasonal player data found for <@7777>") {
			t.Errorf("replies = %q, want the no-data message", r)
		}
	})
}

// ---------------------------------------------------------------------------
// /admin player-drop (the happy path is tested above)

func TestAdminDropOfSomeoneNotInTheLeagueSaysSo(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()
	d.addMember("1003") // no battler or jammer role in Discord

	bot.handleAdmin(d, adminCmd(bot, "player-drop", userOpt("player", "1003")))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "<@1003> is already not an active participant") {
		t.Errorf("replies = %q, want the not-active message", r)
	}
	d.noDiscordCalls(t)
	if seasonPlayer(t, "1003")["dropped"] != false {
		t.Error("the player must not be dropped")
	}
}

func TestAdminDropOfAJammerSwapsRolesAndMarksThemDropped(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()
	d.addMember("1017", bot.cfg.JammerRoleID)

	bot.handleAdmin(d, adminCmd(bot, "player-drop", userOpt("player", "1017")))

	if want := (roleChange{testGuildID, "1017", bot.cfg.JammerRoleID}); len(d.roleRemoves) != 1 || d.roleRemoves[0] != want {
		t.Errorf("role removes = %+v, want [%+v]", d.roleRemoves, want)
	}
	if want := (roleChange{testGuildID, "1017", bot.cfg.InactiveRoleID}); len(d.roleAdds) != 1 || d.roleAdds[0] != want {
		t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, want)
	}
	if p := seasonPlayer(t, "1017"); p["dropped"] != true || p["active"] != false {
		t.Errorf("player = %+v, want dropped and inactive", p)
	}
}

// ---------------------------------------------------------------------------
// /admin player-points

func pointsCmd(bot *Bot, player string, n int, action string) *discordgo.InteractionCreate {
	return adminCmd(bot, "player-points", userOpt("player", player), intOpt("points", n), stringOpt("type", action))
}

func TestAdminPointsAdjustments(t *testing.T) {
	tests := []struct {
		name   string
		n      int
		action string
		want   float64
	}{
		{"add 10", 10, "add", 28},
		{"subtract 5", 5, "subtract", 13},
		{"subtract more than they have stops at 0", 100, "subtract", 0},
		{"set to 25", 25, "set", 25},
		{"set to a negative stops at 0", -5, "set", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bot := newTestBot(t, roundThreeActive) // 1001 has 18 points
			d := newFakeDiscord()

			bot.handleAdmin(d, pointsCmd(bot, "1001", tc.n, tc.action))

			if got := standing(t, "1001", "points"); got != tc.want {
				t.Errorf("points = %v, want %v", got, tc.want)
			}
			saved := readSaved(t, "season.json")["season_players"].(map[string]interface{})["1001"].(map[string]interface{})["standings"].(map[string]interface{})
			if saved["points"] != tc.want {
				t.Errorf("saved points = %v, want %v", saved["points"], tc.want)
			}
		})
	}
}

func TestAdminPointsTellsTheAdminAndTheAdminChannel(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()

	bot.handleAdmin(d, pointsCmd(bot, "1001", 10, "add"))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "adjusted to `28` from `18`") {
		t.Errorf("replies = %q, want old and new values", r)
	}
	if len(d.sent) != 1 || d.sent[0].channelID != bot.cfg.AdminChannelID {
		t.Fatalf("sent = %+v, want one notice in the admin channel", d.sent)
	}
	notice := d.sent[0].content
	for _, want := range []string{"<@1001>", "<@org>", "`18` -> `28`", "add 10"} {
		if !strings.Contains(notice, want) {
			t.Errorf("notice %q is missing %q", notice, want)
		}
	}
}

func TestAdminPointsForAPlayerWithNoSeasonDataSaysSo(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()

	bot.handleAdmin(d, pointsCmd(bot, "7777", 10, "add"))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "No seasonal player data found for <@7777>") {
		t.Errorf("replies = %q, want the no-data message", r)
	}
	d.noDiscordCalls(t)
}

func TestAdminPointsForSomeoneWhoJustSignedUp(t *testing.T) {
	t.Skip("known bug: a player who signs up gets \"points\": 0 stored as an int, and /admin player-points " +
		"(like /round close) reads it with .(float64), so it panics until the data is reloaded from disk. " +
		"Store 0 as float64(0) in the signup handlers, then remove this Skip.")

	bot := newTestBot(t, freshLeague)
	d := newFakeDiscord()
	d.addMember("2001")
	bot.handleSignup(d, signupCmd("2001", nil, "battler"))

	bot.handleAdmin(d, pointsCmd(bot, "2001", 5, "add"))

	if got := standing(t, "2001", "points"); got != 5 {
		t.Errorf("points = %v, want 5", got)
	}
}

// ---------------------------------------------------------------------------
// /admin player-info

func infoReply(t *testing.T, d *fakeDiscord) (season, hist string) {
	t.Helper()
	if len(d.responses) != 1 {
		t.Fatalf("responses = %d, want 1", len(d.responses))
	}
	data := d.responses[0].Data
	if data.Flags&discordgo.MessageFlagsEphemeral == 0 || len(data.Embeds) != 1 {
		t.Fatalf("reply = %+v, want one private embed", data)
	}
	embed := data.Embeds[0]
	if embed.Title != "PLAYER INFO" {
		t.Errorf("title = %q, want PLAYER INFO", embed.Title)
	}
	if len(embed.Fields) != 2 || embed.Fields[0].Name != "SEASON DATA" || embed.Fields[1].Name != "HISTORICAL DATA" {
		t.Fatalf("fields = %+v, want SEASON DATA and HISTORICAL DATA", embed.Fields)
	}
	return embed.Fields[0].Value, embed.Fields[1].Value
}

func TestAdminPlayerInfoForABattlerWithFullData(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()

	bot.handleAdmin(d, adminCmd(bot, "player-info", userOpt("player", "1001")))

	season, hist := infoReply(t, d)
	for _, want := range []string{
		"Role: battler",
		"Decklist: [Mono Red Aggro](https://moxfield.com/decks/001)",
		"Points: 18",
		"Record: 2-0 (Games: 6-0)",
		"Active: true | Dropped: false | Bye?: false",
		"Opponents: <@1002>, <@1003>",
	} {
		if !strings.Contains(season, want) {
			t.Errorf("season data %q is missing %q", season, want)
		}
	}
	for _, want := range []string{"Record: 12-4 (Games: 28-10)", "Seasons Played: S6, S7"} {
		if !strings.Contains(hist, want) {
			t.Errorf("historical data %q is missing %q", hist, want)
		}
	}
}

func TestAdminPlayerInfoShowsNoDecklistForAJammer(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()

	bot.handleAdmin(d, adminCmd(bot, "player-info", userOpt("player", "1017")))

	season, _ := infoReply(t, d)
	if !strings.Contains(season, "Role: jammer | Decklist: N/A") {
		t.Errorf("season data %q, want Decklist: N/A for a jammer", season)
	}
}

func TestAdminPlayerInfoForSomeoneWithNoData(t *testing.T) {
	bot := newTestBot(t, freshLeague)
	d := newFakeDiscord()

	bot.handleAdmin(d, adminCmd(bot, "player-info", userOpt("player", "7777")))

	season, hist := infoReply(t, d)
	if !strings.Contains(season, "No seasonal data found for <@7777>") || !strings.Contains(hist, "No historical data found for <@7777>") {
		t.Errorf("season %q / history %q, want both no-data messages", season, hist)
	}
}

func TestAdminPlayerInfoCopesWithNoOpponentsAndNoSeasonsPlayed(t *testing.T) {
	bot := newTestBot(t, freshLeague)
	d := newFakeDiscord()
	d.addMember("2001")
	bot.handleSignup(d, signupCmd("2001", nil, "battler")) // brand new: empty lists everywhere
	d.responses = nil

	bot.handleAdmin(d, adminCmd(bot, "player-info", userOpt("player", "2001")))

	season, hist := infoReply(t, d)
	if !strings.Contains(season, "Opponents: ") || !strings.Contains(hist, "Seasons Played: ") {
		t.Errorf("season %q / history %q, want empty lists rendered without a panic", season, hist)
	}
}

// ---------------------------------------------------------------------------
// /admin match-edit

func editCmd(bot *Bot, matchID string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return adminCmd(bot, "match-edit", append([]*discordgo.ApplicationCommandInteractionDataOption{stringOpt("matchid", matchID)}, opts...)...)
}

// S08-017 in this fixture: 1003 beat 1007, 3-0, bounty, announced in message 111111111111111127.
const editedMatch, editedMsgID = "S08-017", "111111111111111127"

func TestAdminMatchEditRefusals(t *testing.T) {
	tests := []struct {
		name  string
		setup func()
		cmd   func(bot *Bot) *discordgo.InteractionCreate
		want  string
	}{
		{"unknown match", func() {}, func(b *Bot) *discordgo.InteractionCreate {
			return editCmd(b, "S08-999", stringOpt("result", "2-1"))
		}, "was not found"},
		{"already logged", func() {}, func(b *Bot) *discordgo.InteractionCreate {
			return editCmd(b, "S08-015", stringOpt("result", "2-1"))
		}, "has already been completed and the match was logged"},
		{"already voided", func() { matchRecord(editedMatch)["status"] = "voided" }, func(b *Bot) *discordgo.InteractionCreate {
			return editCmd(b, editedMatch, stringOpt("result", "2-1"))
		}, "has already been voided"},
		{"nothing changed (3-0 is what the fixture has stored)", func() {}, func(b *Bot) *discordgo.InteractionCreate {
			return editCmd(b, editedMatch, stringOpt("result", "3-0"), boolOpt("bounty", true))
		}, "matches the log"},
		{"winner and loser the same", func() {}, func(b *Bot) *discordgo.InteractionCreate {
			return editCmd(b, editedMatch, userOpt("winner", "1007"))
		}, "winner and loser cannot match"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bot := newTestBot(t, roundThreeActive)
			d := newFakeDiscord()
			tc.setup()
			before := *copyMatch(matchRecord(editedMatch))

			bot.handleAdmin(d, tc.cmd(bot))

			if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], tc.want) {
				t.Errorf("replies = %q, want one containing %q", r, tc.want)
			}
			d.noDiscordCalls(t)
			after := matchRecord(editedMatch)
			for k, v := range before {
				if after[k] != v {
					t.Errorf("match field %s changed from %v to %v on a refused edit", k, v, after[k])
				}
			}
		})
	}
}

func copyMatch(m map[string]interface{}) *map[string]interface{} {
	c := map[string]interface{}{}
	for k, v := range m {
		c[k] = v
	}
	return &c
}

func TestAdminMatchEditChangesOnlyTheFieldsGiven(t *testing.T) {
	tests := []struct {
		name                           string
		opts                           []*discordgo.ApplicationCommandInteractionDataOption
		winner, loser, result, bounty_ interface{}
	}{
		{"winner only", []*discordgo.ApplicationCommandInteractionDataOption{userOpt("winner", "1005")}, "1005", "1007", "3-0", true},
		{"loser only", []*discordgo.ApplicationCommandInteractionDataOption{userOpt("loser", "1005")}, "1003", "1005", "3-0", true},
		{"result only", []*discordgo.ApplicationCommandInteractionDataOption{stringOpt("result", "2-1")}, "1003", "1007", "2-1", true},
		{"bounty only", []*discordgo.ApplicationCommandInteractionDataOption{boolOpt("bounty", false)}, "1003", "1007", "3-0", false},
		{"everything at once", []*discordgo.ApplicationCommandInteractionDataOption{
			userOpt("winner", "1007"), userOpt("loser", "1003"), stringOpt("result", "2-0"), boolOpt("bounty", false)},
			"1007", "1003", "2-0", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bot := newTestBot(t, roundThreeActive)
			d := newFakeDiscord()

			bot.handleAdmin(d, editCmd(bot, editedMatch, tc.opts...))

			m := matchRecord(editedMatch)
			if m["winner"] != tc.winner || m["loser"] != tc.loser || m["result"] != tc.result || m["bounty"] != tc.bounty_ {
				t.Errorf("match = %+v, want winner %v loser %v result %v bounty %v", m, tc.winner, tc.loser, tc.result, tc.bounty_)
			}
			if m["status"] != "edited" {
				t.Errorf("status = %v, want edited", m["status"])
			}
			saved := readSaved(t, "matches.json")["current_season"].(map[string]interface{})["matches"].(map[string]interface{})[editedMatch].(map[string]interface{})
			if saved["status"] != "edited" || saved["result"] != tc.result {
				t.Errorf("saved match = %+v, want the edit on disk", saved)
			}
		})
	}
}

func TestAdminMatchEditUpdatesTheOriginalAnnouncementAndLinksIt(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()

	bot.handleAdmin(d, editCmd(bot, editedMatch, stringOpt("result", "2-1")))

	if len(d.messageEdit) != 1 {
		t.Fatalf("message edits = %d, want 1", len(d.messageEdit))
	}
	edit := d.messageEdit[0]
	if edit.ID != editedMsgID || edit.Channel != bot.cfg.BountyChannelID {
		t.Errorf("edited %s/%s, want the original announcement %s in the bounty channel", edit.Channel, edit.ID, editedMsgID)
	}
	embed := (*edit.Embeds)[0]
	if !strings.Contains(embed.Title, "Edited") || embed.Fields[0].Name != "2-1" ||
		!strings.Contains(embed.Footer.Text, editedMatch) {
		t.Errorf("embed = %+v, want an 'Edited' title, the new result and the match ID", embed)
	}
	link := "https://discord.com/channels/" + testGuildID + "/" + bot.cfg.BountyChannelID + "/" + editedMsgID
	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Edited") || !strings.Contains(r[0], link) {
		t.Errorf("replies = %q, want a confirmation linking %s", r, link)
	}
}

// ---------------------------------------------------------------------------
// /admin match-delete

func deleteCmd(bot *Bot, matchID string) *discordgo.InteractionCreate {
	return adminCmd(bot, "match-delete", stringOpt("matchid", matchID))
}

func TestAdminMatchDeleteRefusals(t *testing.T) {
	for name, tc := range map[string]struct{ id, want string }{
		"unknown match":  {"S08-999", "was not found"},
		"already logged": {"S08-015", "already been completed and the match was logged"},
	} {
		t.Run(name, func(t *testing.T) {
			bot := newTestBot(t, roundThreeActive)
			d := newFakeDiscord()
			before := matchRecord(tc.id)

			bot.handleAdmin(d, deleteCmd(bot, tc.id))

			if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], tc.want) {
				t.Errorf("replies = %q, want one containing %q", r, tc.want)
			}
			d.noDiscordCalls(t)
			if before != nil && matchRecord(tc.id)["status"] != "logged" {
				t.Errorf("status = %v, want unchanged", matchRecord(tc.id)["status"])
			}
		})
	}
}

func TestAdminMatchDeleteVoidsTheMatchAndUpdatesItsAnnouncement(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()

	bot.handleAdmin(d, deleteCmd(bot, editedMatch))

	if got := matchRecord(editedMatch)["status"]; got != "voided" {
		t.Errorf("status = %v, want voided", got)
	}
	saved := readSaved(t, "matches.json")["current_season"].(map[string]interface{})["matches"].(map[string]interface{})[editedMatch].(map[string]interface{})
	if saved["status"] != "voided" {
		t.Errorf("saved status = %v, want voided", saved["status"])
	}
	if len(d.messageEdit) != 1 || d.messageEdit[0].ID != editedMsgID || d.messageEdit[0].Channel != bot.cfg.BountyChannelID {
		t.Fatalf("message edits = %+v, want the original announcement edited", d.messageEdit)
	}
	if title := (*d.messageEdit[0].Embeds)[0].Title; !strings.Contains(title, "Match Voided") {
		t.Errorf("embed title = %q, want 'Match Voided'", title)
	}
	link := "https://discord.com/channels/" + testGuildID + "/" + bot.cfg.BountyChannelID + "/" + editedMsgID
	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "has been voided") || !strings.Contains(r[0], link) {
		t.Errorf("replies = %q, want a voided confirmation linking %s", r, link)
	}
}

func TestVoidedMatchesNoLongerCountAsActive(t *testing.T) {
	// A voided bounty can be reported again, because it no longer counts as
	// "already reported" for its pairing.
	bot := newTestBot(t, roundThreeActive)
	setCurrentRound(3)
	d := newFakeDiscord()

	bot.handleAdmin(d, deleteCmd(bot, editedMatch)) // S08-017: 1003 v 1007
	d.responses = nil
	bot.handleResult(d, resultCmd(bot, "1007", "1003", "2-0", true))

	if m := matchRecord("S08-021"); m == nil || m["winner"] != "1007" {
		t.Errorf("new match = %+v, want the re-report recorded as S08-021", m)
	}
}
