package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// newDry wraps a fake Discord in a dry-run wrapper and collects its log lines.
func newDry() (*dryRunDiscord, *fakeDiscord, *[]string) {
	inner := newFakeDiscord()
	var logs []string
	dry := newDryRunDiscord(inner, func(format string, args ...interface{}) {
		logs = append(logs, fmt.Sprintf(format, args...))
	})
	return dry, inner, &logs
}

func TestDryRunLogsAndSkipsEveryChangeToDiscord(t *testing.T) {
	dry, inner, logs := newDry()

	_ = dry.GuildMemberRoleAdd("g", "u1", "r1")
	_ = dry.GuildMemberRoleRemove("g", "u1", "r2")
	_, _ = dry.ChannelMessageSend("c1", "hello")
	_, _ = dry.ChannelMessageSendComplex("c2", &discordgo.MessageSend{
		Content: "@everyone", Embeds: []*discordgo.MessageEmbed{{Title: "Round 1"}},
	})
	_, _ = dry.ChannelMessageSendEmbed("c3", &discordgo.MessageEmbed{Title: "Result"})
	embeds := []*discordgo.MessageEmbed{{Title: "Edited"}}
	_, _ = dry.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: "m1", Channel: "c4", Embeds: &embeds})
	_, _ = dry.UserChannelCreate("u2")

	// Nothing reached the real Discord.
	inner.noDiscordCalls(t)

	// Each change was logged, naming what and where.
	wants := []string{
		"add role r1 to user u1 in guild g",
		"remove role r2 from user u1 in guild g",
		`send to channel c1: "hello"`,
		`send to channel c2: "@everyone" with embed(s) "Round 1"`,
		`send to channel c3: "" with embed(s) "Result"`,
		`edit message m1 in channel c4: "" with embed(s) "Edited"`,
		"open a DM with user u2",
	}
	if len(*logs) != len(wants) {
		t.Fatalf("logged %d lines, want %d:\n%s", len(*logs), len(wants), strings.Join(*logs, "\n"))
	}
	for i, want := range wants {
		if line := (*logs)[i]; !strings.HasPrefix(line, "[dry-run] would ") || !strings.Contains(line, want) {
			t.Errorf("log line %d = %q, want '[dry-run] would ' and %q", i, line, want)
		}
	}
}

func TestDryRunHandsBackMessagesWithUniqueFakeIDs(t *testing.T) {
	dry, _, _ := newDry()

	a, errA := dry.ChannelMessageSend("c1", "one")
	b, errB := dry.ChannelMessageSendEmbed("c2", &discordgo.MessageEmbed{})
	c, errC := dry.ChannelMessageSendComplex("c3", &discordgo.MessageSend{})

	if errA != nil || errB != nil || errC != nil {
		t.Fatalf("dry-run sends must succeed: %v %v %v", errA, errB, errC)
	}
	ids := map[string]bool{}
	for _, m := range []*discordgo.Message{a, b, c} {
		if !strings.HasPrefix(m.ID, "dry-run-") || ids[m.ID] {
			t.Errorf("message ID %q should be a unique dry-run-N", m.ID)
		}
		ids[m.ID] = true
	}
	if a.ChannelID != "c1" || b.ChannelID != "c2" || c.ChannelID != "c3" {
		t.Error("each fake message should name the channel it was meant for")
	}
	if ch, _ := dry.UserChannelCreate("u9"); ch.ID != "dry-run-dm-u9" {
		t.Errorf("DM channel ID = %q, want dry-run-dm-u9", ch.ID)
	}
}

func TestDryRunStillLooksThingsUpAndRepliesToTheUser(t *testing.T) {
	dry, inner, logs := newDry()
	inner.addMember("1001", "role-battler")
	inner.users["1001"] = &discordgo.User{ID: "1001", Username: "alpha"}
	inner.messages["c/m"] = &discordgo.Message{ID: "m"}

	member, err := dry.GuildMember("g", "1001")
	if err != nil || len(member.Roles) != 1 {
		t.Errorf("GuildMember = %+v, %v; want the real member", member, err)
	}
	if u, _ := dry.User("1001"); u.Username != "alpha" {
		t.Errorf("User = %+v, want the real profile", u)
	}
	if m, err := dry.ChannelMessage("c", "m"); err != nil || m.ID != "m" {
		t.Errorf("ChannelMessage = %+v, %v; want the real message", m, err)
	}
	if members, _ := dry.GuildMembers("g", "", 10); len(members) != 1 {
		t.Errorf("GuildMembers = %d, want 1", len(members))
	}
	if dry.BotUserID() != inner.botID {
		t.Errorf("BotUserID = %q, want %q", dry.BotUserID(), inner.botID)
	}

	// Replies to the person running the command go through.
	content := "done"
	_ = dry.InteractionRespond(nil, &discordgo.InteractionResponse{Data: &discordgo.InteractionResponseData{Content: "hi"}})
	_, _ = dry.InteractionResponseEdit(nil, &discordgo.WebhookEdit{Content: &content})
	if len(inner.responses) != 1 || len(inner.edits) != 1 {
		t.Errorf("replies reaching Discord = %d responses, %d edits; want 1 and 1", len(inner.responses), len(inner.edits))
	}

	// Looking and replying are not changes, so nothing is logged.
	if len(*logs) != 0 {
		t.Errorf("logged %q, want nothing for lookups and replies", *logs)
	}
}

func TestDryRunPassesDiscordErrorsOnLookupsThrough(t *testing.T) {
	dry, inner, _ := newDry()
	inner.failOn["GuildMember"] = errFake

	if _, err := dry.GuildMember("g", "1"); err == nil {
		t.Error("a failed lookup should still fail in a dry run")
	}
}

func TestBotUsesTheDryRunWrapperOnlyWhenConfiguredTo(t *testing.T) {
	live := &Bot{cfg: Config{DryRun: false}}
	dry := &Bot{cfg: Config{DryRun: true}}

	if _, ok := live.discord(nil).(liveDiscord); !ok {
		t.Errorf("DryRun=false gave %T, want liveDiscord", live.discord(nil))
	}
	if _, ok := dry.discord(nil).(*dryRunDiscord); !ok {
		t.Errorf("DryRun=true gave %T, want *dryRunDiscord", dry.discord(nil))
	}
}

// ---------------------------------------------------------------------------
// real handlers, run in a dry run

// runDry runs fn with a dry-run wrapper around a fake Discord, and returns the
// fake (to check nothing changed) and the log.
func runDry(t *testing.T, fn func(s Discord, inner *fakeDiscord)) (*fakeDiscord, []string) {
	t.Helper()
	dry, inner, logs := newDry()
	fn(dry, inner)
	return inner, *logs
}

func TestDryRunDropChangesNoRolesAndPostsNothingButStillUpdatesTheData(t *testing.T) {
	bot := newTestBot(t, midSeason)

	inner, logs := runDry(t, func(s Discord, inner *fakeDiscord) {
		inner.addMember("1001", bot.cfg.BattlerRoleID)
		bot.handleDrop(s, slashInteraction("1001", []string{bot.cfg.BattlerRoleID}, "drop", stringOpt("reason", "testing")))
	})

	inner.noDiscordCalls(t)
	joined := strings.Join(logs, "\n")
	for _, want := range []string{
		"remove role " + bot.cfg.BattlerRoleID + " from user 1001",
		"add role " + bot.cfg.InactiveRoleID + " to user 1001",
		"send to channel " + bot.cfg.AdminChannelID,
		"testing",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("log is missing %q:\n%s", want, joined)
		}
	}
	// The player still gets their answer, and the data still changes.
	if r := inner.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "You have been dropped") {
		t.Errorf("replies = %q, want the drop confirmation", r)
	}
	if seasonPlayer(t, "1001")["dropped"] != true {
		t.Error("data files are still updated in a dry run")
	}
}

func TestDryRunResultStillRunsToTheEndWithAFakeMessageID(t *testing.T) {
	bot, _ := activeRoundThree(t)

	inner, logs := runDry(t, func(s Discord, inner *fakeDiscord) {
		bot.handleResult(s, resultCmd(bot, "1001", "1005", "2-1", false))
	})

	inner.noDiscordCalls(t)
	m := matchRecord("S08-021")
	if m == nil || !strings.HasPrefix(m["msg_id"].(string), "dry-run-") {
		t.Fatalf("match = %+v, want it recorded with a dry-run message ID", m)
	}
	if r := inner.ephemeralReplies(); len(r) != 1 || !strings.Contains(r[0], "Match Recorded Successfully") || !strings.Contains(r[0], m["msg_id"].(string)) {
		t.Errorf("replies = %q, want success naming the fake message", r)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "Match Result Recorded") {
		t.Errorf("log = %q, want the announcement that would have been posted", logs)
	}
}

func TestDryRunNewSeasonChangesNoRolesAndPingsNoOne(t *testing.T) {
	bot := newTestBot(t, newSeasonStage)
	addMissingStatFields()

	inner, logs := runDry(t, func(s Discord, inner *fakeDiscord) {
		inner.addMember("1001", bot.cfg.BattlerRoleID)
		inner.addMember("1017", bot.cfg.JammerRoleID)
		bot.handleLeague(s, newSeasonCmd(bot, "01-15-2026"))
	})

	inner.noDiscordCalls(t)
	joined := strings.Join(logs, "\n")
	for _, want := range []string{"remove role " + bot.cfg.BattlerRoleID + " from user 1001", `"@everyone"`} {
		if !strings.Contains(joined, want) {
			t.Errorf("log is missing %q:\n%s", want, joined)
		}
	}
	if seasonMeta()["season"] != float64(9) {
		t.Error("the new season should still start in the data")
	}
}

func TestDryRunMakesNoDiscordChangesAcrossEveryChangingCommand(t *testing.T) {
	cases := map[string]func(bot *Bot, s Discord, inner *fakeDiscord){
		"signup battler": func(bot *Bot, s Discord, inner *fakeDiscord) {
			inner.addMember("2001")
			bot.handleSignup(s, signupCmd("2001", nil, "battler"))
		},
		"signup jammer": func(bot *Bot, s Discord, inner *fakeDiscord) {
			inner.addMember("2002")
			bot.handleSignup(s, signupCmd("2002", nil, "jammer"))
		},
		"signup decklist": func(bot *Bot, s Discord, inner *fakeDiscord) {
			bot.handleSignup(s, decklistCmd("1001", []string{bot.cfg.BattlerRoleID}, stringOpt("url", "https://x.example/d")))
		},
		"admin player-signup": func(bot *Bot, s Discord, inner *fakeDiscord) {
			inner.addMember("2003")
			bot.handleAdmin(s, adminCmd(bot, "player-signup", userOpt("player", "2003"), stringOpt("role", "battler")))
		},
		"admin player-drop": func(bot *Bot, s Discord, inner *fakeDiscord) {
			inner.addMember("1003", bot.cfg.BattlerRoleID)
			bot.handleAdmin(s, adminCmd(bot, "player-drop", userOpt("player", "1003")))
		},
		"admin player-points": func(bot *Bot, s Discord, inner *fakeDiscord) {
			bot.handleAdmin(s, pointsCmd(bot, "1001", 5, "add"))
		},
		"admin match-edit": func(bot *Bot, s Discord, inner *fakeDiscord) {
			bot.handleAdmin(s, editCmd(bot, editedMatch, stringOpt("result", "2-1")))
		},
		"admin match-delete": func(bot *Bot, s Discord, inner *fakeDiscord) {
			bot.handleAdmin(s, deleteCmd(bot, editedMatch))
		},
		"league open-signups": func(bot *Bot, s Discord, inner *fakeDiscord) {
			seasonMeta()["signups"] = false
			bot.handleLeague(s, leagueCmd(bot, "org", organizerRoles(bot), "open-signups"))
		},
		"round check": func(bot *Bot, s Discord, inner *fakeDiscord) {
			setCurrentRound(3)
			bot.handleRound(s, organizerRound(bot, "check"))
		},
		"reminder button": func(bot *Bot, s Discord, inner *fakeDiscord) {
			msg := &discordgo.Message{ID: "x", Embeds: []*discordgo.MessageEmbed{{Title: "Unreported Bounties"}}}
			bot.handlePostReminder(s, buttonInteraction("org", "post_reminder", bot.cfg.AdminChannelID, msg))
		},
		"decklist approve button": func(bot *Bot, s Discord, inner *fakeDiscord) {
			msg := reviewMessage(inner, bot.cfg.AdminChannelID)
			bot.handleDecklistReview(s, buttonInteraction("org", "approved", bot.cfg.AdminChannelID, msg))
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			bot := newTestBot(t, roundThreeActive)
			inner, _ := runDry(t, func(s Discord, inner *fakeDiscord) { run(bot, s, inner) })

			inner.noDiscordCalls(t)
			if len(inner.responses)+len(inner.edits) == 0 {
				t.Error("the person who ran the command should still get a reply")
			}
		})
	}
}

func TestDryRunRoundWorkflowChangesNoDiscordState(t *testing.T) {
	bot := newTestBot(t, signupsClosed)

	inner, logs := runDry(t, func(s Discord, inner *fakeDiscord) {
		bot.handleRound(s, organizerRound(bot, "new"))
		bot.handleRound(s, organizerRound(bot, "post"))
	})

	inner.noDiscordCalls(t)
	if len(logs) != 1 || !strings.Contains(logs[0], "Round 1 Pairings") || !strings.Contains(logs[0], "send to channel "+bot.cfg.MatchesChannelID) {
		t.Errorf("log = %q, want the round announcement that would have been posted", logs)
	}
	if seasonMeta()["current_round"] != float64(1) {
		t.Error("the round should still start in the data")
	}
}
