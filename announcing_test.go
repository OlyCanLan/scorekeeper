package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func leagueCmd(bot *Bot, userID string, roles []string, sub string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return slashInteraction(userID, roles, "league", subcommand(sub, opts...))
}

// ---------------------------------------------------------------------------
// /league: organizer check

func TestLeagueCommandsAreRefusedForNonOrganizers(t *testing.T) {
	for _, sub := range []string{"open-signups", "close-signups", "new-season"} {
		t.Run(sub, func(t *testing.T) {
			bot := newTestBot(t, signupsClosed)
			d := newFakeDiscord()
			wasOpen := seasonMeta()["signups"]

			bot.handleLeague(d, leagueCmd(bot, "1001", []string{bot.cfg.BattlerRoleID}, sub, stringOpt("start-date", "01-15-2026")))

			if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Only admins/organizers") {
				t.Errorf("replies = %q, want the organizers-only refusal", r)
			}
			if seasonMeta()["signups"] != wasOpen || seasonMeta()["season"] != float64(8) {
				t.Error("a refused command must not change the league")
			}
			d.noDiscordCalls(t)
		})
	}
}

// ---------------------------------------------------------------------------
// /league open-signups and close-signups

func TestOpenSignupsOpensAClosedLeague(t *testing.T) {
	bot := newTestBot(t, signupsClosed)
	d := newFakeDiscord()

	bot.handleLeague(d, leagueCmd(bot, "org", organizerRoles(bot), "open-signups"))

	if seasonMeta()["signups"] != true {
		t.Error("signups = false, want true")
	}
	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "have been opened") {
		t.Errorf("replies = %q, want the opened confirmation", r)
	}
	if got := readSaved(t, "metadata.json")["current_season"].(map[string]interface{})["signups"]; got != true {
		t.Errorf("saved signups = %v, want true", got)
	}
}

func TestOpenSignupsWhenAlreadyOpenSaysSo(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()

	bot.handleLeague(d, leagueCmd(bot, "org", organizerRoles(bot), "open-signups"))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "already open") {
		t.Errorf("replies = %q, want 'already open'", r)
	}
}

func TestCloseSignupsCountsPlayersAndWorksOutRounds(t *testing.T) {
	bot := newTestBot(t, signupsOpen) // 16 battlers and 4 jammers, all active
	d := newFakeDiscord()

	bot.handleLeague(d, leagueCmd(bot, "org", organizerRoles(bot), "close-signups"))

	meta := seasonMeta()
	if meta["signups"] != false {
		t.Error("signups = true, want false")
	}
	if meta["active_players"] != float64(20) || meta["battlers"] != float64(16) {
		t.Errorf("active_players %v, battlers %v; want 20 and 16", meta["active_players"], meta["battlers"])
	}
	if meta["total_rounds"] != float64(4) {
		t.Errorf("total_rounds = %v, want 4 (log2 of 16)", meta["total_rounds"])
	}
	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "**Battlers ⚔️:** 16 | **Jammers 👊:** 4 | **Total Rounds:** 4") {
		t.Errorf("replies = %q, want the closing summary", r)
	}
	saved := readSaved(t, "metadata.json")["current_season"].(map[string]interface{})
	if saved["signups"] != false || saved["total_rounds"] != float64(4) {
		t.Errorf("saved metadata = %+v, want closed with 4 rounds", saved)
	}
}

func TestCloseSignupsTotalRoundsIsLog2OfBattlersRoundedUp(t *testing.T) {
	tests := []struct{ battlers, rounds int }{
		{0, 0}, // nobody: no rounds, and no crash
		{1, 0}, // one battler cannot play anyone
		{2, 1},
		{3, 2},
		{8, 3},
		{9, 4},
		{16, 4},
	}
	for _, tc := range tests {
		t.Run(itoa(tc.battlers)+" battlers", func(t *testing.T) {
			bot := newTestBot(t, signupsOpen)
			d := newFakeDiscord()
			// Keep the first tc.battlers battlers active, and drop the rest.
			for n := 1001; n <= 1016; n++ {
				seasonPlayer(t, itoa(n))["active"] = n-1001 < tc.battlers
			}

			bot.handleLeague(d, leagueCmd(bot, "org", organizerRoles(bot), "close-signups"))

			if got := seasonMeta()["total_rounds"]; got != float64(tc.rounds) {
				t.Errorf("%d battlers: total_rounds = %v, want %d", tc.battlers, got, tc.rounds)
			}
			if got := seasonMeta()["battlers"]; got != float64(tc.battlers) {
				t.Errorf("battlers = %v, want %d", got, tc.battlers)
			}
		})
	}
}

func TestCloseSignupsWhenAlreadyClosedSaysSo(t *testing.T) {
	bot := newTestBot(t, signupsClosed)
	d := newFakeDiscord()

	bot.handleLeague(d, leagueCmd(bot, "org", organizerRoles(bot), "close-signups"))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "already closed") {
		t.Errorf("replies = %q, want 'already closed'", r)
	}
}

// ---------------------------------------------------------------------------
// /league new-season

// newSeasonStage is a finished season 8: signups closed, matches played,
// players with history.
var newSeasonStage = fixtureStage{
	metadata: "metadata_C_mid_season.json",
	players:  "players_B_full.json",
	matches:  "matches_B_mid_season.json",
	season:   "season_C_mid_season.json",
}

func newSeasonCmd(bot *Bot, date string) *discordgo.InteractionCreate {
	return leagueCmd(bot, "org", organizerRoles(bot), "new-season", stringOpt("start-date", date))
}

func TestNewSeasonIsRefusedWhileSignupsAreOpen(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()

	bot.handleLeague(d, newSeasonCmd(bot, "01-15-2026"))

	if r := d.deferredReplies(); len(r) != 1 || !strings.Contains(r[0], "already open") {
		t.Errorf("deferred replies = %q, want 'already open'", r)
	}
	if seasonMeta()["season"] != float64(8) {
		t.Error("season changed, want it left at 8")
	}
}

func TestNewSeasonRejectsABadDate(t *testing.T) {
	for _, date := range []string{"2026-01-15", "15-01-2026", "tomorrow", ""} {
		t.Run(date, func(t *testing.T) {
			bot := newTestBot(t, newSeasonStage)
			d := newFakeDiscord()

			bot.handleLeague(d, newSeasonCmd(bot, date))

			if r := d.deferredReplies(); len(r) != 1 || !strings.Contains(r[0], "not in the correct MM-DD-YYYY format") {
				t.Errorf("deferred replies = %q, want the date-format message", r)
			}
			if seasonMeta()["season"] != float64(8) || seasonMeta()["signups"] != false {
				t.Error("a bad date must not start a new season")
			}
			if len(botData.Season["season_players"].(map[string]interface{})) == 0 {
				t.Error("a bad date must not clear the season")
			}
		})
	}
}

func TestNewSeasonStartsSeasonNineAndResetsTheLeague(t *testing.T) {
	bot := newTestBot(t, newSeasonStage)
	addMissingStatFields()
	d := newFakeDiscord()
	d.addMember("1001", bot.cfg.BattlerRoleID)
	d.addMember("1017", bot.cfg.JammerRoleID)
	d.addMember("1002", bot.cfg.BattlerRoleID, bot.cfg.InactiveRoleID) // already has the past-player role
	d.addMember("5000")                                                // never took part
	oldMatches := matchCount()
	wins1001 := seasonPlayer(t, "1001")["standings"].(map[string]interface{})["wins"].(float64)
	histWins1001 := historyPlayer("1001")["historical_record"].(map[string]interface{})["wins"].(float64)
	deck1001 := seasonPlayer(t, "1001")["decklist"].(map[string]interface{})["url"]

	bot.handleLeague(d, newSeasonCmd(bot, "01-15-2026"))

	// League metadata.
	meta := readSaved(t, "metadata.json")["current_season"].(map[string]interface{})
	if meta["season"] != float64(9) || meta["signups"] != true {
		t.Errorf("metadata = %+v, want season 9 with signups open", meta)
	}
	if meta["start_date"] != "2026-01-15T00:00:00Z" {
		t.Errorf("start_date = %v, want 2026-01-15T00:00:00Z", meta["start_date"])
	}
	for _, k := range []string{"current_round", "active_players", "battlers", "total_rounds"} {
		if meta[k] != float64(0) {
			t.Errorf("%s = %v, want reset to 0", k, meta[k])
		}
	}

	// Matches: archived with status "archived", current season emptied.
	savedMatches := readSaved(t, "matches.json")
	archive := savedMatches["archive"].(map[string]interface{})["matches"].(map[string]interface{})
	if len(archive) != oldMatches {
		t.Errorf("archived %d matches, want %d", len(archive), oldMatches)
	}
	for id, m := range archive {
		if m.(map[string]interface{})["status"] != "archived" {
			t.Errorf("archived match %s status = %v, want archived", id, m.(map[string]interface{})["status"])
		}
	}
	cur := savedMatches["current_season"].(map[string]interface{})
	if n := len(cur["matches"].(map[string]interface{})); n != 0 {
		t.Errorf("current season still has %d matches", n)
	}
	if cur["metadata"].(map[string]interface{})["next_match_id"] != float64(1) {
		t.Errorf("next_match_id = %v, want 1", cur["metadata"].(map[string]interface{})["next_match_id"])
	}

	// Players: season results folded into history.
	savedPlayers := readSaved(t, "players.json")["players"].(map[string]interface{})
	p := savedPlayers["1001"].(map[string]interface{})
	if got := p["historical_record"].(map[string]interface{})["wins"]; got != histWins1001+wins1001 {
		t.Errorf("1001 historical wins = %v, want %v", got, histWins1001+wins1001)
	}
	seasons := p["seasons_played"].([]interface{})
	if last := seasons[len(seasons)-1]; last != float64(8) {
		t.Errorf("seasons_played = %v, want 8 appended", seasons)
	}
	if got := p["last_decklist"].(map[string]interface{})["url"]; got != deck1001 {
		t.Errorf("battler's last_decklist url = %v, want %v", got, deck1001)
	}
	// A jammer submits no decklist, so their last one is kept.
	jam := savedPlayers["1017"].(map[string]interface{})
	if got := jam["last_decklist"].(map[string]interface{})["url"]; got == "Not Submitted" {
		t.Errorf("jammer's last_decklist was overwritten with %v", got)
	}

	// Season data archived, then cleared.
	archived, err := os.ReadFile(filepath.Join(dataDir, "archive", "season-8.json"))
	if err != nil || !strings.Contains(string(archived), "1001") {
		t.Errorf("archive/season-8.json missing or without the players: err %v", err)
	}
	season := readSaved(t, "season.json")
	if len(season["season_players"].(map[string]interface{})) != 0 || len(season["rounds"].(map[string]interface{})) != 0 {
		t.Errorf("season.json = %+v, want empty rounds and players", season)
	}

	// Discord roles: season roles removed, past-player role added once.
	removed := map[string][]string{}
	for _, c := range d.roleRemoves {
		removed[c.userID] = append(removed[c.userID], c.roleID)
	}
	if got := removed["1001"]; len(got) != 1 || got[0] != bot.cfg.BattlerRoleID {
		t.Errorf("1001 removals = %v, want just the battler role", got)
	}
	if got := removed["1017"]; len(got) != 1 || got[0] != bot.cfg.JammerRoleID {
		t.Errorf("1017 removals = %v, want just the jammer role", got)
	}
	if len(removed["5000"]) != 0 {
		t.Errorf("5000 had no season role but lost %v", removed["5000"])
	}
	added := map[string]int{}
	for _, c := range d.roleAdds {
		if c.roleID != bot.cfg.InactiveRoleID {
			t.Errorf("added role %s, want only the past-player role", c.roleID)
		}
		added[c.userID]++
	}
	if added["1001"] != 1 || added["1017"] != 1 {
		t.Errorf("past-player role adds = %v, want one each for 1001 and 1017", added)
	}
	if added["1002"] != 0 || added["5000"] != 0 {
		t.Errorf("past-player role adds = %v; 1002 already had it and 5000 never played", added)
	}

	// Replies and the @everyone announcement.
	if r := d.deferredReplies(); len(r) != 1 || !strings.Contains(r[0], "Season 9 is now open") {
		t.Errorf("deferred replies = %q, want 'Season 9 is now open'", r)
	}
	if len(d.sent) != 1 || d.sent[0].channelID != bot.cfg.SeasonChannelID {
		t.Fatalf("sent = %+v, want one announcement in the season channel", d.sent)
	}
	if d.sent[0].send.Content != "@everyone" || len(d.sent[0].send.Embeds) != 1 {
		t.Errorf("announcement = %+v, want an @everyone ping with an embed", d.sent[0].send)
	}
	// The announcement's ID is remembered so later signups can update it.
	if got := readSaved(t, "metadata.json")["current_season"].(map[string]interface{})["signup_message_id"]; got != "sent" {
		t.Errorf("saved signup_message_id = %v, want the announcement's ID", got)
	}
}

// ---------------------------------------------------------------------------
// decklist review buttons

// reviewMessage is the organizer review message for player 1001's decklist.
func reviewMessage(d *fakeDiscord, channelID string) *discordgo.Message {
	msg := &discordgo.Message{
		ID:        "review-1",
		ChannelID: channelID,
		Author:    &discordgo.User{ID: d.botID},
		Embeds: []*discordgo.MessageEmbed{{
			Title:  "Decklist Review Needed",
			Footer: &discordgo.MessageEmbedFooter{Text: "1001"},
		}},
	}
	d.messages[channelID+"/"+msg.ID] = msg
	return msg
}

func TestApprovingADecklistMarksItApprovedAndNotifiesThePlayer(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	deckOf(t, "1001")["approved"] = false
	msg := reviewMessage(d, bot.cfg.AdminChannelID)

	bot.handleDecklistReview(d, buttonInteraction("org", "approved", bot.cfg.AdminChannelID, msg))

	if deckOf(t, "1001")["approved"] != true {
		t.Error("decklist not marked approved")
	}
	saved := readSaved(t, "season.json")["season_players"].(map[string]interface{})["1001"].(map[string]interface{})["decklist"].(map[string]interface{})
	if saved["approved"] != true {
		t.Error("approval was not saved to disk")
	}
	if len(d.sent) != 1 || d.sent[0].channelID != "dm-1001" || !strings.Contains(d.sent[0].content, "has been approved") {
		t.Errorf("sent = %+v, want an approval DM to player 1001", d.sent)
	}
	if len(d.messageEdit) != 1 {
		t.Fatalf("message edits = %d, want 1", len(d.messageEdit))
	}
	edit := d.messageEdit[0]
	embed := (*edit.Embeds)[0]
	if embed.Title != "Decklist Approved ✅" || embed.Color != 0x00FF00 {
		t.Errorf("embed = %q color %x, want the green approved embed", embed.Title, embed.Color)
	}
	if edit.Components == nil || len(*edit.Components) != 0 {
		t.Error("the buttons should be removed")
	}
	if len(d.responses) != 1 || d.responses[0].Type != discordgo.InteractionResponseDeferredMessageUpdate {
		t.Errorf("responses = %+v, want the click acknowledged", d.responses)
	}
}

func TestRejectingADecklistLeavesItUnapprovedAndNotifiesThePlayer(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	deckOf(t, "1001")["approved"] = false
	msg := reviewMessage(d, bot.cfg.AdminChannelID)

	bot.handleDecklistReview(d, buttonInteraction("org", "rejected", bot.cfg.AdminChannelID, msg))

	if deckOf(t, "1001")["approved"] != false {
		t.Error("a rejected decklist must stay unapproved")
	}
	if len(d.sent) != 1 || d.sent[0].channelID != "dm-1001" || !strings.Contains(d.sent[0].content, "has been denied") {
		t.Errorf("sent = %+v, want a denial DM to player 1001", d.sent)
	}
	embed := (*d.messageEdit[0].Embeds)[0]
	if embed.Title != "Decklist Denied ❌" || embed.Color != 0xFF0000 {
		t.Errorf("embed = %q color %x, want the red denied embed", embed.Title, embed.Color)
	}
	if len(*d.messageEdit[0].Components) != 0 {
		t.Error("the buttons should be removed")
	}
}

func TestDecklistButtonsOnOtherMessagesAreIgnored(t *testing.T) {
	cases := map[string]func(d *fakeDiscord, m *discordgo.Message){
		"message from someone else": func(d *fakeDiscord, m *discordgo.Message) { m.Author = &discordgo.User{ID: "someone-else"} },
		"a different embed title":   func(d *fakeDiscord, m *discordgo.Message) { m.Embeds[0].Title = "Something Else" },
		"an embed with no footer":   func(d *fakeDiscord, m *discordgo.Message) { m.Embeds[0].Footer = nil },
		"a message with no embeds":  func(d *fakeDiscord, m *discordgo.Message) { m.Embeds = nil },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			bot := newTestBot(t, signupsOpen)
			d := newFakeDiscord()
			deckOf(t, "1001")["approved"] = false
			msg := reviewMessage(d, bot.cfg.AdminChannelID)
			mutate(d, msg)

			bot.handleDecklistReview(d, buttonInteraction("org", "approved", bot.cfg.AdminChannelID, msg))

			if deckOf(t, "1001")["approved"] != false {
				t.Error("an ignored button must not approve anything")
			}
			d.noDiscordCalls(t)
			if len(d.responses) != 0 {
				t.Errorf("responses = %+v, want the click ignored", d.responses)
			}
		})
	}
}

func TestDecklistButtonIsIgnoredWhenTheMessageCannotBeFetched(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	deckOf(t, "1001")["approved"] = false
	msg := reviewMessage(d, bot.cfg.AdminChannelID)
	d.failOn["ChannelMessage"] = errFake

	bot.handleDecklistReview(d, buttonInteraction("org", "approved", bot.cfg.AdminChannelID, msg))

	if deckOf(t, "1001")["approved"] != false {
		t.Error("nothing should change when the message cannot be read")
	}
	d.noDiscordCalls(t)
}

// ---------------------------------------------------------------------------
// reminder button

func TestPostReminderRepostsTheUnreportedListInTheMatchesChannel(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()
	msg := &discordgo.Message{
		ID:     "check-1",
		Embeds: []*discordgo.MessageEmbed{{Title: "Unreported Bounties", Description: "Table 1"}},
	}

	bot.handlePostReminder(d, buttonInteraction("org", "post_reminder", bot.cfg.AdminChannelID, msg))

	if len(d.sent) != 1 || d.sent[0].channelID != bot.cfg.MatchesChannelID {
		t.Fatalf("sent = %+v, want one reminder in the matches channel", d.sent)
	}
	post := d.sent[0].send
	if !strings.Contains(post.Content, "BOUNTY MATCH REMINDER") || post.Embeds[0].Title != "Unreported Bounty Reminder" {
		t.Errorf("reminder = %q / %q, want the reminder wording", post.Content, post.Embeds[0].Title)
	}
	if len(d.responses) != 1 || !strings.Contains(d.responses[0].Data.Content, "Reminder posted in <#"+bot.cfg.MatchesChannelID+">") {
		t.Errorf("responses = %+v, want a confirmation naming the matches channel", d.responses)
	}
}

func TestPostReminderIgnoresAMessageWithNoEmbed(t *testing.T) {
	bot := newTestBot(t, roundThreeActive)
	d := newFakeDiscord()

	bot.handlePostReminder(d, buttonInteraction("org", "post_reminder", bot.cfg.AdminChannelID, &discordgo.Message{ID: "x"}))

	d.noDiscordCalls(t)
	if len(d.responses) != 0 {
		t.Errorf("responses = %+v, want nothing", d.responses)
	}
}
