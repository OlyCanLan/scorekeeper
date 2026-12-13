package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// seasonPlayer returns one player's entry from the loaded season data.
func seasonPlayer(t *testing.T, id string) map[string]interface{} {
	t.Helper()
	players := botData.Season["season_players"].(map[string]interface{})
	p, ok := players[id].(map[string]interface{})
	if !ok {
		t.Fatalf("no season player %q", id)
	}
	return p
}

func TestDropMarksBattlerDroppedAndSwapsRoles(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("1001", bot.cfg.BattlerRoleID)

	i := slashInteraction("1001", []string{bot.cfg.BattlerRoleID}, "drop")
	bot.handleDrop(d, i)

	// What the player was told.
	replies := d.ephemeralReplies()
	if len(replies) != 1 || !strings.Contains(replies[0], "You have been dropped as a Battler") {
		t.Errorf("replies = %q, want one 'dropped as a Battler' message", replies)
	}

	// Which Discord calls were made: battler role off, inactive role on.
	wantRemove := roleChange{testGuildID, "1001", bot.cfg.BattlerRoleID}
	if len(d.roleRemoves) != 1 || d.roleRemoves[0] != wantRemove {
		t.Errorf("role removes = %+v, want [%+v]", d.roleRemoves, wantRemove)
	}
	wantAdd := roleChange{testGuildID, "1001", bot.cfg.InactiveRoleID}
	if len(d.roleAdds) != 1 || d.roleAdds[0] != wantAdd {
		t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, wantAdd)
	}

	// Organizers were told, in the admin channel, with the default reason.
	if len(d.sent) != 1 || d.sent[0].channelID != bot.cfg.AdminChannelID {
		t.Fatalf("sent = %+v, want one message to the admin channel", d.sent)
	}
	if !strings.Contains(d.sent[0].content, "No Reason Provided") {
		t.Errorf("admin message %q should say no reason was given", d.sent[0].content)
	}

	// In memory.
	p := seasonPlayer(t, "1001")
	if p["dropped"] != true || p["active"] != false {
		t.Errorf("player = dropped %v, active %v; want true, false", p["dropped"], p["active"])
	}

	// And on disk, in the temp data directory.
	saved, err := os.ReadFile(filepath.Join(dataDir, "season.json"))
	if err != nil {
		t.Fatalf("reading saved season.json: %v", err)
	}
	var season map[string]interface{}
	if err := json.Unmarshal(saved, &season); err != nil {
		t.Fatalf("saved season.json is not valid JSON: %v", err)
	}
	onDisk := season["season_players"].(map[string]interface{})["1001"].(map[string]interface{})
	if onDisk["dropped"] != true {
		t.Errorf("saved player dropped = %v, want true", onDisk["dropped"])
	}
}

func TestDropReportsGivenReasonToOrganizers(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("1002", bot.cfg.BattlerRoleID)

	i := slashInteraction("1002", []string{bot.cfg.BattlerRoleID}, "drop", stringOpt("reason", "moving house"))
	bot.handleDrop(d, i)

	if len(d.sent) != 1 || !strings.Contains(d.sent[0].content, "moving house") {
		t.Errorf("sent = %+v, want an admin message containing the reason", d.sent)
	}
}

func TestDropByNonParticipantIsRejectedWithoutChanges(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("9999") // in the server, but no battler or jammer role

	i := slashInteraction("9999", nil, "drop")
	bot.handleDrop(d, i)

	replies := d.ephemeralReplies()
	if len(replies) != 1 || !strings.Contains(replies[0], "already not an active participant") {
		t.Errorf("replies = %q, want the 'not an active participant' message", replies)
	}
	if len(d.roleAdds)+len(d.roleRemoves)+len(d.sent) != 0 {
		t.Errorf("a rejected drop must not touch Discord: adds %+v removes %+v sent %+v",
			d.roleAdds, d.roleRemoves, d.sent)
	}
	// An existing player is unaffected.
	if p := seasonPlayer(t, "1001"); p["dropped"] != false {
		t.Errorf("player 1001 dropped = %v, want false", p["dropped"])
	}
}

// ---------------------------------------------------------------------------
// /signup battler

func signupCmd(userID string, roles []string, sub string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return slashInteraction(userID, roles, "signup", subcommand(sub, opts...))
}

func TestSignupBattlerNewPlayerGetsRoleAndFreshRecords(t *testing.T) {
	bot := newTestBot(t, freshLeague)
	d := newFakeDiscord()
	d.addNamedMember("2001", "Newbie", "Global Newbie", "newbie_user")

	bot.handleSignup(d, signupCmd("2001", nil, "battler"))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Thanks for signing up as a Battler") {
		t.Errorf("replies = %q, want the battler thank-you", r)
	}
	want := roleChange{testGuildID, "2001", bot.cfg.BattlerRoleID}
	if len(d.roleAdds) != 1 || d.roleAdds[0] != want {
		t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, want)
	}

	// A fresh season entry with the documented defaults.
	p := seasonPlayer(t, "2001")
	if p["role"] != "battler" || p["active"] != true || p["dropped"] != false || p["received_bye"] != false {
		t.Errorf("season entry = %+v, want an active, undropped battler with no bye", p)
	}
	deck := p["decklist"].(map[string]interface{})
	if deck["url"] != "Not Submitted" || deck["approved"] != false {
		t.Errorf("decklist = %+v, want Not Submitted and unapproved", deck)
	}
	if st := p["standings"].(map[string]interface{}); st["points"] != float64(0) || st["wins"] != float64(0) {
		t.Errorf("standings = %+v, want all zero", st)
	}

	// A fresh league-history entry, using the server nickname.
	h := historyPlayer("2001")
	if h == nil || h["discord_nickname"] != "Newbie" {
		t.Fatalf("history entry = %+v, want one with nickname Newbie", h)
	}

	// Both files reached the disk.
	if _, ok := readSaved(t, "season.json")["season_players"].(map[string]interface{})["2001"]; !ok {
		t.Error("season.json on disk has no entry for 2001")
	}
	if _, ok := readSaved(t, "players.json")["players"].(map[string]interface{})["2001"]; !ok {
		t.Error("players.json on disk has no entry for 2001")
	}
}

func TestSignupNicknameFallsBackFromNickToGlobalNameToUsername(t *testing.T) {
	tests := []struct {
		name                   string
		nick, global, username string
		want                   string
	}{
		{"server nickname wins", "Nick", "Global", "user", "Nick"},
		{"then display name", "", "Global", "user", "Global"},
		{"then username", "", "", "user", "user"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bot := newTestBot(t, freshLeague)
			d := newFakeDiscord()
			d.addNamedMember("2002", tc.nick, tc.global, tc.username)

			bot.handleSignup(d, signupCmd("2002", nil, "battler"))

			if got := historyPlayer("2002")["discord_nickname"]; got != tc.want {
				t.Errorf("nickname = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestSignupBattlerReturningPlayerIsUpdatedNotDuplicated(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	d.addNamedMember("1001", "Alpha Renamed", "", "alpha")
	before := len(botData.Season["season_players"].(map[string]interface{}))
	beforeHistory := len(botData.Players["players"].(map[string]interface{}))

	bot.handleSignup(d, signupCmd("1001", nil, "battler"))

	if n := len(botData.Season["season_players"].(map[string]interface{})); n != before {
		t.Errorf("season players = %d, want %d (no duplicate)", n, before)
	}
	if n := len(botData.Players["players"].(map[string]interface{})); n != beforeHistory {
		t.Errorf("history players = %d, want %d (no duplicate)", n, beforeHistory)
	}
	if got := historyPlayer("1001")["discord_nickname"]; got != "Alpha Renamed" {
		t.Errorf("nickname = %v, want it updated to Alpha Renamed", got)
	}
	// The history that came from earlier seasons is kept.
	rec := historyPlayer("1001")["historical_record"].(map[string]interface{})
	if rec["wins"] != float64(12) {
		t.Errorf("historical wins = %v, want the existing 12 kept", rec["wins"])
	}
	// Signing up again for a new season clears last season's decklist.
	deck := seasonPlayer(t, "1001")["decklist"].(map[string]interface{})
	if deck["url"] != "Not Submitted" {
		t.Errorf("decklist url = %v, want reset to Not Submitted", deck["url"])
	}
}

func TestSignupBattlerWhenAlreadyBattlerChangesNothing(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	d.addMember("1001", bot.cfg.BattlerRoleID)

	bot.handleSignup(d, signupCmd("1001", []string{bot.cfg.BattlerRoleID}, "battler"))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "already signed up as a Battler") {
		t.Errorf("replies = %q, want 'already signed up as a Battler'", r)
	}
	d.noDiscordCalls(t)
}

func TestSignupBattlerFromJammerSwapsRoles(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	d.addMember("1017", bot.cfg.JammerRoleID)

	bot.handleSignup(d, signupCmd("1017", []string{bot.cfg.JammerRoleID}, "battler"))

	if want := (roleChange{testGuildID, "1017", bot.cfg.JammerRoleID}); len(d.roleRemoves) != 1 || d.roleRemoves[0] != want {
		t.Errorf("role removes = %+v, want [%+v]", d.roleRemoves, want)
	}
	if want := (roleChange{testGuildID, "1017", bot.cfg.BattlerRoleID}); len(d.roleAdds) != 1 || d.roleAdds[0] != want {
		t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, want)
	}
	if got := seasonPlayer(t, "1017")["role"]; got != "battler" {
		t.Errorf("season role = %v, want battler", got)
	}
}

func TestSignupBattlerIsRefusedWhenSignupsAreClosed(t *testing.T) {
	bot := newTestBot(t, signupsClosed)
	d := newFakeDiscord()
	d.addMember("2003")

	bot.handleSignup(d, signupCmd("2003", nil, "battler"))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Signups are currently closed") {
		t.Errorf("replies = %q, want the signups-closed message", r)
	}
	d.noDiscordCalls(t)
	if _, ok := botData.Season["season_players"].(map[string]interface{})["2003"]; ok {
		t.Error("a refused signup must not create a season entry")
	}
}

func TestSignupUpdatesTheSignupEmbedWhenOneExists(t *testing.T) {
	bot := newTestBot(t, freshLeague)
	seasonMeta()["signup_message_id"] = "msg-signup-embed"
	d := newFakeDiscord()
	d.addMember("2004")

	bot.handleSignup(d, signupCmd("2004", nil, "battler"))

	if len(d.messageEdit) != 1 {
		t.Fatalf("message edits = %d, want 1 (the signup embed)", len(d.messageEdit))
	}
	e := d.messageEdit[0]
	if e.ID != "msg-signup-embed" || e.Channel != bot.cfg.SeasonChannelID {
		t.Errorf("edited %s/%s, want msg-signup-embed in the season channel", e.Channel, e.ID)
	}
}

// ---------------------------------------------------------------------------
// /signup jammer

func TestSignupJammerNewPlayer(t *testing.T) {
	bot := newTestBot(t, freshLeague)
	d := newFakeDiscord()
	d.addNamedMember("2005", "", "", "jam_user")

	bot.handleSignup(d, signupCmd("2005", nil, "jammer"))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Thanks for signing up as a Jammer") {
		t.Errorf("replies = %q, want the jammer thank-you", r)
	}
	if want := (roleChange{testGuildID, "2005", bot.cfg.JammerRoleID}); len(d.roleAdds) != 1 || d.roleAdds[0] != want {
		t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, want)
	}
	if p := seasonPlayer(t, "2005"); p["role"] != "jammer" || p["active"] != true {
		t.Errorf("season entry = %+v, want an active jammer", p)
	}
	if h := historyPlayer("2005"); h == nil || h["discord_nickname"] != "jam_user" {
		t.Errorf("history entry = %+v, want nickname jam_user", h)
	}
}

func TestSignupJammerIsAllowedAfterSignupsClose(t *testing.T) {
	bot := newTestBot(t, signupsClosed)
	d := newFakeDiscord()
	d.addMember("2006")

	bot.handleSignup(d, signupCmd("2006", nil, "jammer"))

	if p := seasonPlayer(t, "2006"); p["role"] != "jammer" {
		t.Errorf("role = %v, want jammer", p["role"])
	}
}

func TestSignupJammerWhenAlreadyJammerChangesNothing(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	d.addMember("1017", bot.cfg.JammerRoleID)

	bot.handleSignup(d, signupCmd("1017", []string{bot.cfg.JammerRoleID}, "jammer"))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "already signed up as a Jammer") {
		t.Errorf("replies = %q, want 'already signed up as a Jammer'", r)
	}
	d.noDiscordCalls(t)
}

func TestSignupJammerFromBattlerSwapsRoles(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	d.addMember("1001", bot.cfg.BattlerRoleID)

	bot.handleSignup(d, signupCmd("1001", []string{bot.cfg.BattlerRoleID}, "jammer"))

	if want := (roleChange{testGuildID, "1001", bot.cfg.BattlerRoleID}); len(d.roleRemoves) != 1 || d.roleRemoves[0] != want {
		t.Errorf("role removes = %+v, want [%+v]", d.roleRemoves, want)
	}
	if want := (roleChange{testGuildID, "1001", bot.cfg.JammerRoleID}); len(d.roleAdds) != 1 || d.roleAdds[0] != want {
		t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, want)
	}
	if got := seasonPlayer(t, "1001")["role"]; got != "jammer" {
		t.Errorf("season role = %v, want jammer", got)
	}
}

// ---------------------------------------------------------------------------
// /signup decklist

func decklistCmd(userID string, roles []string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return signupCmd(userID, roles, "decklist", opts...)
}

func deckOf(t *testing.T, id string) map[string]interface{} {
	t.Helper()
	return seasonPlayer(t, id)["decklist"].(map[string]interface{})
}

func TestDecklistIsRefusedForNonBattlers(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()

	bot.handleSignup(d, decklistCmd("1017", []string{bot.cfg.JammerRoleID}, stringOpt("url", "https://x.example/d")))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Only Battlers") {
		t.Errorf("replies = %q, want the battlers-only message", r)
	}
	d.noDiscordCalls(t)
}

func TestDecklistSubmissionIsStoredAndSentForReview(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()

	bot.handleSignup(d, decklistCmd("1001", []string{bot.cfg.BattlerRoleID},
		stringOpt("url", "https://moxfield.com/decks/new"), stringOpt("name", "Fresh Brew")))

	deck := deckOf(t, "1001")
	if deck["url"] != "https://moxfield.com/decks/new" || deck["name"] != "Fresh Brew" {
		t.Errorf("decklist = %+v, want the submitted url and name", deck)
	}
	if deck["approved"] != false {
		t.Errorf("approved = %v, want false until an organizer approves", deck["approved"])
	}
	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Your decklist has been submitted") {
		t.Errorf("replies = %q, want the confirmation", r)
	}
	saved := readSaved(t, "season.json")["season_players"].(map[string]interface{})["1001"].(map[string]interface{})["decklist"].(map[string]interface{})
	if saved["url"] != "https://moxfield.com/decks/new" {
		t.Errorf("saved decklist url = %v, want the new one", saved["url"])
	}

	// An organizer review message with Approve and Reject buttons.
	if len(d.sent) != 1 || d.sent[0].channelID != bot.cfg.AdminChannelID || d.sent[0].send == nil {
		t.Fatalf("sent = %+v, want one review message in the admin channel", d.sent)
	}
	msg := d.sent[0].send
	if !strings.Contains(msg.Content, bot.cfg.OrganizerRoleID) {
		t.Errorf("review content %q should ping the organizer role", msg.Content)
	}
	if msg.Embed == nil || msg.Embed.Title != "Decklist Review Needed" || msg.Embed.Footer.Text != "1001" {
		t.Errorf("review embed = %+v, want the review title and footer 1001", msg.Embed)
	}
	row := msg.Components[0].(discordgo.ActionsRow)
	var ids []string
	for _, c := range row.Components {
		ids = append(ids, c.(discordgo.Button).CustomID)
	}
	if strings.Join(ids, ",") != "approved,rejected" {
		t.Errorf("button IDs = %v, want approved and rejected", ids)
	}
}

func TestDecklistURLWithoutSchemeGetsHTTPS(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()

	bot.handleSignup(d, decklistCmd("1001", []string{bot.cfg.BattlerRoleID}, stringOpt("url", "moxfield.com/decks/abc")))

	if got := deckOf(t, "1001")["url"]; got != "https://moxfield.com/decks/abc" {
		t.Errorf("url = %v, want https:// added", got)
	}
}

func TestDecklistWithoutNameIsCalledDECKLIST(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()

	bot.handleSignup(d, decklistCmd("1001", []string{bot.cfg.BattlerRoleID}, stringOpt("url", "https://moxfield.com/decks/abc")))

	if got := deckOf(t, "1001")["name"]; got != "DECKLIST" {
		t.Errorf("name = %v, want the DECKLIST default", got)
	}
}

func TestDecklistResubmissionOverwritesTheOldOne(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	roles := []string{bot.cfg.BattlerRoleID}

	bot.handleSignup(d, decklistCmd("1001", roles, stringOpt("url", "https://a.example/1"), stringOpt("name", "First")))
	bot.handleSignup(d, decklistCmd("1001", roles, stringOpt("url", "https://a.example/2"), stringOpt("name", "Second")))

	deck := deckOf(t, "1001")
	if deck["url"] != "https://a.example/2" || deck["name"] != "Second" {
		t.Errorf("decklist = %+v, want the second submission", deck)
	}
}

func TestDecklistWithAnInvalidURLIsRejected(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()
	before := deckOf(t, "1001")["url"]

	bot.handleSignup(d, decklistCmd("1001", []string{bot.cfg.BattlerRoleID}, stringOpt("url", "not a valid url")))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "URL provided is invalid") {
		t.Errorf("replies = %q, want the invalid-URL message", r)
	}
	if got := deckOf(t, "1001")["url"]; got != before {
		t.Errorf("url = %v, want unchanged %v", got, before)
	}
	d.noDiscordCalls(t)
}

func TestDecklistFromBattlerWithNoSeasonDataAlertsOrganizers(t *testing.T) {
	bot := newTestBot(t, signupsOpen)
	d := newFakeDiscord()

	// Has the Battler role in Discord, but no entry in season.json.
	bot.handleSignup(d, decklistCmd("3001", []string{bot.cfg.BattlerRoleID}, stringOpt("url", "https://a.example/1")))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "No seasonal player data found") {
		t.Errorf("replies = %q, want the no-data message", r)
	}
	if len(d.sent) != 1 || d.sent[0].channelID != bot.cfg.AdminChannelID || !strings.Contains(d.sent[0].content, "<@3001>") {
		t.Errorf("sent = %+v, want an admin-channel alert naming 3001", d.sent)
	}
}

func TestDecklistAfterSignupsCloseIsRefused(t *testing.T) {
	t.Run("with no decklist on file", func(t *testing.T) {
		bot := newTestBot(t, signupsClosed)
		d := newFakeDiscord()
		deckOf(t, "1001")["url"] = "Not Submitted"

		bot.handleSignup(d, decklistCmd("1001", []string{bot.cfg.BattlerRoleID}, stringOpt("url", "https://a.example/1")))

		if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "do not have a submitted decklist") {
			t.Errorf("replies = %q, want the no-decklist message", r)
		}
		if got := deckOf(t, "1001")["url"]; got != "Not Submitted" {
			t.Errorf("url = %v, want unchanged", got)
		}
	})
	t.Run("with a decklist already on file", func(t *testing.T) {
		bot := newTestBot(t, signupsClosed)
		d := newFakeDiscord()
		original := deckOf(t, "1001")["url"].(string)

		bot.handleSignup(d, decklistCmd("1001", []string{bot.cfg.BattlerRoleID}, stringOpt("url", "https://a.example/1")))

		if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], original) {
			t.Errorf("replies = %q, want a message quoting the original %s", r, original)
		}
		if got := deckOf(t, "1001")["url"]; got != original {
			t.Errorf("url = %v, want unchanged %v", got, original)
		}
		d.noDiscordCalls(t)
	})
}
