package main

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func resultCmd(bot *Bot, winner, loser, result string, bounty bool) *discordgo.InteractionCreate {
	return slashInteraction(winner, []string{bot.cfg.BattlerRoleID}, "result",
		userOpt("winner", winner), userOpt("loser", loser),
		stringOpt("result", result), boolOpt("bounty", bounty))
}

// activeRoundThree is round three of the fixture, with the bot pointed at it.
func activeRoundThree(t *testing.T) (*Bot, *fakeDiscord) {
	t.Helper()
	bot := newTestBot(t, roundThreeActive)
	setCurrentRound(3)
	return bot, newFakeDiscord()
}

func TestResultIsRefusedForNonMembers(t *testing.T) {
	bot, d := activeRoundThree(t)
	before := matchCount()

	i := slashInteraction("9999", nil, "result",
		userOpt("winner", "1001"), userOpt("loser", "1005"), stringOpt("result", "2-0"), boolOpt("bounty", false))
	bot.handleResult(d, i)

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Only active league members") {
		t.Errorf("replies = %q, want the league-members-only message", r)
	}
	if matchCount() != before {
		t.Error("a refused result must not record a match")
	}
	d.noDiscordCalls(t)
}

func TestResultIsRefusedWhenNoRoundIsActive(t *testing.T) {
	bot := newTestBot(t, roundThreeActive) // the metadata points at round 2, which is completed
	d := newFakeDiscord()
	before := matchCount()

	bot.handleResult(d, resultCmd(bot, "1001", "1005", "2-0", false))

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "no currently active round") {
		t.Errorf("replies = %q, want the no-active-round message", r)
	}
	if matchCount() != before {
		t.Error("a refused result must not record a match")
	}
}

func TestResultRecordsANonBountyMatch(t *testing.T) {
	bot, d := activeRoundThree(t)
	before := matchCount()

	bot.handleResult(d, resultCmd(bot, "1001", "1005", "2-1", false))

	// The new match gets the next ID: S08-021 (next_match_id was 21).
	m := matchRecord("S08-021")
	if m == nil {
		t.Fatalf("no match S08-021 recorded; matches: %d (was %d)", matchCount(), before)
	}
	if m["winner"] != "1001" || m["loser"] != "1005" || m["result"] != "2-1" || m["bounty"] != false || m["status"] != "active" {
		t.Errorf("match = %+v, want 1001 beat 1005 2-1, non-bounty, active", m)
	}
	if got := matchesSection()["metadata"].(map[string]interface{})["next_match_id"]; got != float64(22) {
		t.Errorf("next_match_id = %v, want 22", got)
	}

	// It was announced in the bounty channel, and the message ID saved back.
	if len(d.sent) != 1 || d.sent[0].channelID != bot.cfg.BountyChannelID {
		t.Fatalf("sent = %+v, want one announcement in the bounty channel", d.sent)
	}
	embed := d.sent[0].send.Embeds[0]
	if embed.Title != "Match Result Recorded" || !strings.Contains(embed.Footer.Text, "S08-021") {
		t.Errorf("embed = %q / %q, want the recorded title and match ID in the footer", embed.Title, embed.Footer.Text)
	}
	if m["msg_id"] != "sent" {
		t.Errorf("msg_id = %v, want the announcement's ID saved", m["msg_id"])
	}

	// The reporter gets a link to the announcement.
	wantLink := "https://discord.com/channels/" + testGuildID + "/" + bot.cfg.BountyChannelID + "/sent"
	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Match Recorded Successfully") || !strings.Contains(r[0], wantLink) {
		t.Errorf("replies = %q, want a success message linking %s", r, wantLink)
	}

	// And it is on disk, including the message ID.
	saved := readSaved(t, "matches.json")["current_season"].(map[string]interface{})["matches"].(map[string]interface{})["S08-021"].(map[string]interface{})
	if saved["msg_id"] != "sent" {
		t.Errorf("saved msg_id = %v, want it saved to disk", saved["msg_id"])
	}
}

func TestResultAcceptsBountyForARealPairingInEitherOrder(t *testing.T) {
	tests := []struct{ name, winner, loser string }{
		{"in pairing order", "1001", "1005"},
		{"reversed", "1005", "1001"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bot, d := activeRoundThree(t)

			bot.handleResult(d, resultCmd(bot, tc.winner, tc.loser, "2-0", true))

			m := matchRecord("S08-021")
			if m == nil || m["bounty"] != true || m["winner"] != tc.winner {
				t.Errorf("match = %+v, want a bounty match won by %s", m, tc.winner)
			}
		})
	}
}

func TestResultRejectsBountyBetweenPlayersWhoAreNotPaired(t *testing.T) {
	bot, d := activeRoundThree(t)
	before := matchCount()

	bot.handleResult(d, resultCmd(bot, "1001", "1002", "2-0", true)) // 1001 plays 1005 this round

	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "No bounty match-up found") {
		t.Errorf("replies = %q, want the no-bounty-found message", r)
	}
	if matchCount() != before {
		t.Error("a rejected bounty must not record a match")
	}
	d.noDiscordCalls(t)
}

func TestResultRejectsABountyThatWasAlreadyReported(t *testing.T) {
	// Tables 3 to 6 are already reported (S08-017 to S08-020). The loser of
	// S08-017 reporting the same pairing again, either way round, is a duplicate.
	for _, tc := range []struct{ winner, loser string }{{"1003", "1007"}, {"1007", "1003"}} {
		bot, d := activeRoundThree(t)
		before := matchCount()

		bot.handleResult(d, resultCmd(bot, tc.winner, tc.loser, "2-0", true))

		r := d.ephemeralReplies()
		if len(r) != 1 || !strings.Contains(r[0], "already submitted") || !strings.Contains(r[0], "S08-017") {
			t.Errorf("%s v %s: replies = %q, want a duplicate notice naming S08-017", tc.winner, tc.loser, r)
		}
		if !strings.Contains(r[0], "111111111111111127") {
			t.Errorf("reply %q should link to the earlier announcement", r[0])
		}
		if matchCount() != before {
			t.Error("a duplicate bounty must not record a match")
		}
	}
}

func TestResultAcceptsAConcession(t *testing.T) {
	bot, d := activeRoundThree(t)

	bot.handleResult(d, resultCmd(bot, "1001", "1005", "0-0", true))

	if m := matchRecord("S08-021"); m == nil || m["result"] != "0-0" {
		t.Errorf("match = %+v, want a recorded 0-0 concession", m)
	}
}

func TestResultStaysRecordedWhenTheAnnouncementFails(t *testing.T) {
	bot, d := activeRoundThree(t)
	d.failOn["ChannelMessageSendEmbed"] = errFake

	bot.handleResult(d, resultCmd(bot, "1001", "1005", "2-0", false))

	if matchRecord("S08-021") == nil {
		t.Error("the match should still be recorded when only the announcement fails")
	}
	if r := d.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "announcement failed") {
		t.Errorf("replies = %q, want the announcement-failed notice", r)
	}
}

func TestResultsGetConsecutiveMatchIDs(t *testing.T) {
	bot, d := activeRoundThree(t)

	bot.handleResult(d, resultCmd(bot, "1001", "1005", "2-0", false))
	bot.handleResult(d, resultCmd(bot, "1009", "1014", "2-1", false))

	if matchRecord("S08-021") == nil || matchRecord("S08-022") == nil {
		t.Errorf("want matches S08-021 and S08-022, have %d matches", matchCount())
	}
}
