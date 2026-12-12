package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// canaryReport runs the canary against the fake server and returns its output
// and how many checks failed.
func canaryReport(t *testing.T, f *fakeDiscord, cfg Config, userID string) (string, int) {
	t.Helper()
	var out bytes.Buffer
	failures := runCanary(f, cfg, userID, &out)
	return out.String(), failures
}

// ---------------------------------------------------------------------------
// the healthy case

func TestCanaryPassesOnAHealthyServer(t *testing.T) {
	f, cfg := newHealthyServer()

	out, failures := canaryReport(t, f, cfg, canaryUserID)

	if failures != 0 {
		t.Fatalf("%d checks failed on a healthy server:\n%s", failures, out)
	}
	for _, want := range []string{
		"PASS  bot token is accepted", "PASS  GUILD_ID is set", "PASS  role IDs exist in the server",
		"PASS  bot's role is above the roles it assigns", "PASS  channels exist and the bot can post in them",
		"PASS  bot can manage roles", "PASS  server members can be listed", "PASS  slash commands are registered",
		"PASS  canary user is a member of the server",
		"PASS  /signup battler", "PASS  /league close-signups", "PASS  /round new", "PASS  /round post",
		"PASS  /round check", "PASS  /result for every table", "PASS  /round close", "PASS  /league new-season",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report is missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "17 of 17 checks passed") {
		t.Errorf("report should end with a 17-of-17 summary:\n%s", out)
	}
}

func TestCanaryShowsWhatTheDryRunWouldHaveChanged(t *testing.T) {
	f, cfg := newHealthyServer()

	out, _ := canaryReport(t, f, cfg, canaryUserID)

	for _, want := range []string{
		"[dry-run] would add role " + cfg.BattlerRoleID + " to user " + canaryUserID, // the signup
		"[dry-run] would send to channel " + cfg.MatchesChannelID,                    // the round announcement
		"[dry-run] would send to channel " + cfg.SeasonChannelID,                     // standings or the new season
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report is missing %q:\n%s", want, out)
		}
	}
}

func TestCanaryMakesNoChangesInDiscordAndSendsNoRealReplies(t *testing.T) {
	f, cfg := newHealthyServer()

	canaryReport(t, f, cfg, canaryUserID)

	f.noDiscordCalls(t)
	// Made-up interactions have no real token, so replies must be captured, not sent.
	if len(f.responses)+len(f.edits) != 0 {
		t.Errorf("the canary sent %d responses and %d edits to Discord, want none", len(f.responses), len(f.edits))
	}
}

func TestCanaryLeavesTheLiveDataAndGlobalsAlone(t *testing.T) {
	f, cfg := newHealthyServer()
	before := readTracked(t)
	dirBefore := dataDir

	canaryReport(t, f, cfg, canaryUserID)

	for name, b := range readTracked(t) {
		if before[name] != b {
			t.Errorf("tracked file site/data/%s changed during the canary", name)
		}
	}
	if dataDir != dirBefore {
		t.Errorf("dataDir = %q after the canary, want %q restored", dataDir, dirBefore)
	}
	if botData.Season != nil || botData.Players != nil {
		t.Error("the canary should clear its scratch data from memory when done")
	}
}

func TestCanaryUsesTheBotItselfWhenNoUserIsGiven(t *testing.T) {
	f, cfg := newHealthyServer()

	out, failures := canaryReport(t, f, cfg, "")

	if failures != 0 {
		t.Fatalf("%d checks failed:\n%s", failures, out)
	}
	if !strings.Contains(out, "canary user "+f.botID) {
		t.Errorf("report should say it used the bot (%s) as the canary user:\n%s", f.botID, out)
	}
}

func TestCanaryDoesNotNeedASpecificSignupOutcome(t *testing.T) {
	// A canary user who already has the Battler role gets "already signed up".
	// That is the real handler on real data, and it must still count as a pass.
	f, cfg := newHealthyServer()
	f.addMember(canaryUserID, cfg.BattlerRoleID)

	out, failures := canaryReport(t, f, cfg, canaryUserID)

	if failures != 0 || !strings.Contains(out, "already signed up as a Battler") {
		t.Errorf("failures = %d; want a pass that mentions 'already signed up as a Battler':\n%s", failures, out)
	}
}

// ---------------------------------------------------------------------------
// server problems it must notice

func TestCanaryReportsServerSetupProblems(t *testing.T) {
	tests := []struct {
		name      string
		break_    func(f *fakeDiscord, cfg *Config)
		failCheck string   // the check that must fail
		mention   []string // text the explanation must contain
	}{
		{"a role ID that does not exist", func(f *fakeDiscord, cfg *Config) {
			f.roles = f.roles[:4] // drops the inactive role
		}, "role IDs exist in the server", []string{"INACTIVE_ID=" + testConfig().InactiveRoleID}},
		{"the bot's role below a role it assigns", func(f *fakeDiscord, cfg *Config) {
			f.roles[0].Position = 2 // bot role now sits below Battler (3)
		}, "bot's role is above the roles it assigns", []string{"BATTLER_ID", "Drag the bot's role above"}},
		{"a channel that does not exist", func(f *fakeDiscord, cfg *Config) {
			delete(f.channels, cfg.SeasonChannelID)
		}, "channels exist and the bot can post in them", []string{"SEASON_CHNL_ID"}},
		{"a channel in another server", func(f *fakeDiscord, cfg *Config) {
			f.channels[cfg.BountyChannelID].GuildID = "someone-elses-server"
		}, "channels exist and the bot can post in them", []string{"BOUNTY_CHNL_ID", "different server"}},
		{"no permission to send in a channel", func(f *fakeDiscord, cfg *Config) {
			f.perms[cfg.MatchesChannelID] = discordgo.PermissionViewChannel
		}, "channels exist and the bot can post in them", []string{"MATCHES_CHNL_ID", "Send Messages", "Embed Links"}},
		{"no permission to ping @everyone in the season channel", func(f *fakeDiscord, cfg *Config) {
			f.perms[cfg.SeasonChannelID] = discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks
		}, "channels exist and the bot can post in them", []string{"SEASON_CHNL_ID", "Mention Everyone"}},
		{"no Manage Roles permission", func(f *fakeDiscord, cfg *Config) {
			f.perms[cfg.AdminChannelID] = discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks
		}, "bot can manage roles", []string{"Manage Roles"}},
		{"the member list is refused", func(f *fakeDiscord, cfg *Config) {
			f.failOn["GuildMembers"] = errors.New("403 Missing Access")
		}, "server members can be listed", []string{"Server Members Intent"}},
		{"a command that is not registered", func(f *fakeDiscord, cfg *Config) {
			f.registered = f.registered[1:] // drops /result
		}, "slash commands are registered", []string{"/result is not registered", "go run ."}},
		{"a command registered with the wrong options", func(f *fakeDiscord, cfg *Config) {
			trimmed := *f.registered[len(f.registered)-1] // /admin, minus its last subcommand
			trimmed.Options = trimmed.Options[:len(trimmed.Options)-1]
			f.registered = append(append([]*discordgo.ApplicationCommand{}, f.registered[:len(f.registered)-1]...), &trimmed)
		}, "slash commands are registered", []string{"/admin is registered differently"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, cfg := newHealthyServer()
			tc.break_(f, &cfg)

			out, failures := canaryReport(t, f, cfg, canaryUserID)

			if failures == 0 {
				t.Fatalf("the canary passed, want it to notice: %s\n%s", tc.name, out)
			}
			if !strings.Contains(out, "FAIL  "+tc.failCheck) {
				t.Errorf("want %q to fail:\n%s", tc.failCheck, out)
			}
			for _, m := range tc.mention {
				if !strings.Contains(out, m) {
					t.Errorf("explanation should mention %q:\n%s", m, out)
				}
			}
			// A setup problem must not hide the season run.
			if !strings.Contains(out, "/league new-season") {
				t.Errorf("the season run should still go ahead:\n%s", out)
			}
		})
	}
}

func TestCanaryStopsWhenTheTokenIsRefused(t *testing.T) {
	f, cfg := newHealthyServer()
	f.failOn["User"] = errors.New("401 Unauthorized")

	out, failures := canaryReport(t, f, cfg, canaryUserID)

	if failures != 1 || !strings.Contains(out, "FAIL  bot token is accepted") || !strings.Contains(out, "Stopping") {
		t.Errorf("failures = %d; want one failure and a stop:\n%s", failures, out)
	}
	if strings.Contains(out, "/signup battler") {
		t.Errorf("nothing else should run without a token:\n%s", out)
	}
}

func TestCanaryNeedsAGuildID(t *testing.T) {
	f, cfg := newHealthyServer()
	cfg.GuildID = ""

	out, failures := canaryReport(t, f, cfg, canaryUserID)

	if failures != 1 || !strings.Contains(out, "FAIL  GUILD_ID is set") {
		t.Errorf("failures = %d; want GUILD_ID reported:\n%s", failures, out)
	}
}

func TestCanaryReportsAUserWhoIsNotInTheServer(t *testing.T) {
	f, cfg := newHealthyServer()

	out, failures := canaryReport(t, f, cfg, "7777")

	if failures == 0 || !strings.Contains(out, "FAIL  canary user is a member of the server") || !strings.Contains(out, "CANARY_USER_ID") {
		t.Errorf("want a clear failure naming CANARY_USER_ID:\n%s", out)
	}
}

// ---------------------------------------------------------------------------
// how single checks behave

func newTestCanary() (*canary, *bytes.Buffer) {
	var out bytes.Buffer
	return &canary{out: &out}, &out
}

func TestACheckThatCrashesIsReportedAndTheLockIsReleased(t *testing.T) {
	c, out := newTestCanary()

	passed := c.step("crashy handler", func() (string, error) {
		botData.Mutex.Lock() // as a handler does, then crashes before unlocking
		panic("nil map")
	})

	if passed || c.failures != 1 || !strings.Contains(out.String(), "the bot crashed: nil map") {
		t.Errorf("passed=%v failures=%d output=%q; want a reported crash", passed, c.failures, out.String())
	}
	if !botData.Mutex.TryLock() {
		t.Fatal("the data lock is still held after the crash, so every later step would hang")
	}
	botData.Mutex.Unlock()
}

func TestAScenarioFailsWhenNoReplyHasTheExpectedText(t *testing.T) {
	c, out := newTestCanary()
	d := newCanaryDiscord(newFakeDiscord())

	ok := c.scenario(d, "a command", "all good", func() error {
		_ = d.InteractionRespond(nil, &discordgo.InteractionResponse{Data: &discordgo.InteractionResponseData{Content: "something else"}})
		return nil
	})

	if ok || !strings.Contains(out.String(), `expected a reply containing "all good"`) || !strings.Contains(out.String(), "something else") {
		t.Errorf("ok=%v output=%q; want the missing text and the actual replies shown", ok, out.String())
	}
}

func TestAScenarioFailsWhenDiscordWouldRefuseAMessage(t *testing.T) {
	c, out := newTestCanary()
	d := newCanaryDiscord(newFakeDiscord())

	ok := c.scenario(d, "a long post", "", func() error {
		_, _ = d.ChannelMessageSend("chan", strings.Repeat("x", maxContent+1))
		return nil
	})

	if ok || !strings.Contains(out.String(), "Discord would refuse") || !strings.Contains(out.String(), "content is 2001 characters") {
		t.Errorf("ok=%v output=%q; want the oversize message reported", ok, out.String())
	}
}

func TestAScenarioFailsWhenAReplyToTheUserIsTooBig(t *testing.T) {
	c, out := newTestCanary()
	d := newCanaryDiscord(newFakeDiscord())

	ok := c.scenario(d, "a big reply", "", func() error {
		fields := make([]*discordgo.MessageEmbedField, maxEmbedFields+1)
		for i := range fields {
			fields[i] = &discordgo.MessageEmbedField{Name: "n", Value: "v"}
		}
		_ = d.InteractionRespond(nil, &discordgo.InteractionResponse{Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{{Title: "t", Fields: fields}},
		}})
		return nil
	})

	if ok || !strings.Contains(out.String(), "reply to the command") || !strings.Contains(out.String(), "26 fields") {
		t.Errorf("ok=%v output=%q; want the oversize reply reported", ok, out.String())
	}
}

func TestCommandShapeListsSubcommandsAndOptions(t *testing.T) {
	got := commandShape([]*discordgo.ApplicationCommand{{
		Name: "x",
		Options: []*discordgo.ApplicationCommandOption{
			{Name: "b", Type: discordgo.ApplicationCommandOptionSubCommand, Options: []*discordgo.ApplicationCommandOption{{Name: "o"}}},
			{Name: "a", Type: discordgo.ApplicationCommandOptionString},
		},
	}})
	if want := "a b b/o"; strings.Join(got["x"], " ") != want {
		t.Errorf("shape = %v, want %q", got["x"], want)
	}
}

func TestLoadEnvFileReportsAMissingFile(t *testing.T) {
	err := loadEnvFile("/no/such/dir/.env.nope")
	if err == nil || !strings.Contains(err.Error(), ".env.nope") {
		t.Errorf("error = %v, want one naming the missing file", err)
	}
}

func TestCanaryFixturesExist(t *testing.T) {
	for dst, src := range canaryFixtures {
		if _, err := os.Stat(canaryFixtureDir + "/" + src); err != nil {
			t.Errorf("the canary needs %s (as %s): %v", src, dst, err)
		}
	}
}

// ---------------------------------------------------------------------------
// Discord's message limits, as dry-run enforces them

func TestPayloadProblemsEnforceDiscordsLimits(t *testing.T) {
	longText := func(n int) string { return strings.Repeat("a", n) }
	fields := func(n int) []*discordgo.MessageEmbedField {
		out := make([]*discordgo.MessageEmbedField, n)
		for i := range out {
			out[i] = &discordgo.MessageEmbedField{Name: "n", Value: "v"}
		}
		return out
	}
	tests := []struct {
		name    string
		content string
		embeds  []*discordgo.MessageEmbed
		want    string // text of the one expected problem, or "" for none
	}{
		{"empty message", "", nil, ""},
		{"content at the limit", longText(maxContent), nil, ""},
		{"content over the limit", longText(maxContent + 1), nil, "content is 2001 characters"},
		{"emoji count as one character each", strings.Repeat("🍁", maxContent), nil, ""},
		{"ten embeds is fine", "", make([]*discordgo.MessageEmbed, maxEmbedsPerMessage), ""},
		{"eleven embeds", "", make([]*discordgo.MessageEmbed, maxEmbedsPerMessage+1), "11 embeds"},
		{"title at the limit", "", []*discordgo.MessageEmbed{{Title: longText(maxEmbedTitle)}}, ""},
		{"title over the limit", "", []*discordgo.MessageEmbed{{Title: longText(maxEmbedTitle + 1)}}, "title is 257 characters"},
		{"description over the limit", "", []*discordgo.MessageEmbed{{Description: longText(maxEmbedDescription + 1)}}, "description is 4097"},
		{"25 fields is fine", "", []*discordgo.MessageEmbed{{Fields: fields(25)}}, ""},
		{"26 fields", "", []*discordgo.MessageEmbed{{Fields: fields(26)}}, "26 fields (max 25)"},
		{"field value at the limit", "", []*discordgo.MessageEmbed{{Fields: []*discordgo.MessageEmbedField{{Name: "n", Value: longText(maxFieldValue)}}}}, ""},
		{"field value over the limit", "", []*discordgo.MessageEmbed{{Fields: []*discordgo.MessageEmbedField{{Name: "n", Value: longText(maxFieldValue + 1)}}}}, "value is 1025 characters"},
		{"field name over the limit", "", []*discordgo.MessageEmbed{{Fields: []*discordgo.MessageEmbedField{{Name: longText(maxFieldName + 1), Value: "v"}}}}, "name is 257 characters"},
		{"footer over the limit", "", []*discordgo.MessageEmbed{{Footer: &discordgo.MessageEmbedFooter{Text: longText(maxFooterText + 1)}}}, "footer is 2049"},
		{"a field with no name is allowed (Discord accepts the season announcement)", "",
			[]*discordgo.MessageEmbed{{Fields: []*discordgo.MessageEmbedField{{Value: "v"}}}}, ""},
		{"a nil embed is ignored", "", []*discordgo.MessageEmbed{nil}, ""},
		{"embeds over 6000 characters in total", "", []*discordgo.MessageEmbed{
			{Description: longText(4000)}, {Description: longText(2001)},
		}, "total 6001 characters"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := payloadProblems(tc.content, tc.embeds)
			if tc.want == "" {
				if len(got) != 0 {
					t.Errorf("problems = %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0], tc.want) {
				t.Errorf("problems = %q, want one containing %q", got, tc.want)
			}
		})
	}
}

func TestPayloadProblemsReportsEveryProblemAtOnce(t *testing.T) {
	got := payloadProblems(strings.Repeat("a", maxContent+1), []*discordgo.MessageEmbed{{Title: strings.Repeat("a", maxEmbedTitle+1)}})
	if len(got) != 2 {
		t.Errorf("problems = %q, want both the content and the title reported", got)
	}
}

func TestDryRunRefusesAMessageDiscordWouldRefuse(t *testing.T) {
	dry, inner, logs := newDry()
	tooLong := strings.Repeat("x", maxContent+1)

	msg, err := dry.ChannelMessageSend("c1", tooLong)

	if err == nil || msg != nil {
		t.Errorf("got %v, %v; want an error and no message, as Discord would give", msg, err)
	}
	if len(dry.problems) != 1 || !strings.Contains(dry.problems[0], "channel c1") {
		t.Errorf("problems = %q, want the refusal recorded", dry.problems)
	}
	if len(*logs) != 1 || !strings.Contains((*logs)[0], "Discord would REJECT") {
		t.Errorf("log = %q, want a REJECT line", *logs)
	}
	inner.noDiscordCalls(t)
}

func TestDryRunRefusesEveryKindOfOversizeSend(t *testing.T) {
	bigEmbed := &discordgo.MessageEmbed{Title: strings.Repeat("t", maxEmbedTitle+1)}
	dry, _, _ := newDry()

	_, e1 := dry.ChannelMessageSendComplex("c", &discordgo.MessageSend{Embeds: []*discordgo.MessageEmbed{bigEmbed}})
	_, e2 := dry.ChannelMessageSendComplex("c", &discordgo.MessageSend{Embed: bigEmbed})
	_, e3 := dry.ChannelMessageSendEmbed("c", bigEmbed)
	embeds := []*discordgo.MessageEmbed{bigEmbed}
	_, e4 := dry.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: "m", Channel: "c", Embeds: &embeds})

	for i, err := range []error{e1, e2, e3, e4} {
		if err == nil {
			t.Errorf("send %d was accepted, want it refused", i+1)
		}
	}
	if len(dry.problems) != 4 {
		t.Errorf("problems = %d, want 4", len(dry.problems))
	}
}

func TestDryRunAcceptsWhatTheBotNormallyPosts(t *testing.T) {
	// A normal season's posts must all fit, or the canary would cry wolf.
	bot := newTestBot(t, signupsClosed)
	dry, inner, _ := newDry()

	bot.handleRound(dry, organizerRound(bot, "new"))
	bot.handleRound(dry, organizerRound(bot, "post"))

	if len(dry.problems) != 0 {
		t.Errorf("a 16-battler round was refused: %q", dry.problems)
	}
	if len(inner.responses) != 2 {
		t.Errorf("responses = %d, want the two replies to have gone through", len(inner.responses))
	}
}
