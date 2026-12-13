package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// This file holds the helpers shared by handler tests: a fake Discord that
// records what a handler did, builders for slash-command interactions, and
// newTestBot, which loads a fixture stage into a temp data directory.

// ---------------------------------------------------------------------------
// fakeDiscord

// errFake is the error tests inject with failOn.
var errFake = errors.New("fake discord failure")

// roleChange records one GuildMemberRoleAdd or GuildMemberRoleRemove call.
type roleChange struct{ guildID, userID, roleID string }

// sentMessage records one message posted to a channel. Content is set for
// ChannelMessageSend; Send is set for ChannelMessageSendComplex.
type sentMessage struct {
	channelID string
	content   string
	send      *discordgo.MessageSend
}

// fakeDiscord is a Discord that makes no network calls. It records what the
// handler did, so a test can check it afterwards, and serves canned data for
// the lookups handlers make.
//
// Set failOn["MethodName"] to make that method return an error, to test how a
// handler copes with a Discord failure.
type fakeDiscord struct {
	botID string

	// canned data returned by lookups
	members  map[string]*discordgo.Member  // by user ID, for GuildMember
	users    map[string]*discordgo.User    // by user ID, for User
	messages map[string]*discordgo.Message // by "channelID/messageID", for ChannelMessage

	failOn map[string]error // method name -> error to return

	// canned data for the server checks the canary makes
	roles      []*discordgo.Role
	channels   map[string]*discordgo.Channel
	perms      map[string]int64 // the bot's permissions per channel; missing means all of them
	registered []*discordgo.ApplicationCommand

	// what the handler did
	responses   []*discordgo.InteractionResponse
	edits       []*discordgo.WebhookEdit
	sent        []sentMessage
	messageEdit []*discordgo.MessageEdit
	roleAdds    []roleChange
	roleRemoves []roleChange
}

func newFakeDiscord() *fakeDiscord {
	return &fakeDiscord{
		botID:    "bot-user",
		members:  map[string]*discordgo.Member{},
		users:    map[string]*discordgo.User{},
		messages: map[string]*discordgo.Message{},
		failOn:   map[string]error{},
		channels: map[string]*discordgo.Channel{},
		perms:    map[string]int64{},
	}
}

// addMember registers a server member with the given roles, as GuildMember
// will return it.
func (f *fakeDiscord) addMember(userID string, roles ...string) {
	f.members[userID] = &discordgo.Member{
		User:  &discordgo.User{ID: userID, Username: "user-" + userID},
		Roles: roles,
	}
}

func (f *fakeDiscord) BotUserID() string { return f.botID }

func (f *fakeDiscord) InteractionRespond(_ *discordgo.Interaction, resp *discordgo.InteractionResponse, _ ...discordgo.RequestOption) error {
	f.responses = append(f.responses, resp)
	return f.failOn["InteractionRespond"]
}

func (f *fakeDiscord) InteractionResponseEdit(_ *discordgo.Interaction, e *discordgo.WebhookEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.edits = append(f.edits, e)
	return &discordgo.Message{}, f.failOn["InteractionResponseEdit"]
}

func (f *fakeDiscord) User(userID string, _ ...discordgo.RequestOption) (*discordgo.User, error) {
	if err := f.failOn["User"]; err != nil {
		return nil, err
	}
	if u, ok := f.users[userID]; ok {
		return u, nil
	}
	return &discordgo.User{ID: userID, Username: "user-" + userID}, nil
}

func (f *fakeDiscord) GuildMember(_, userID string, _ ...discordgo.RequestOption) (*discordgo.Member, error) {
	if err := f.failOn["GuildMember"]; err != nil {
		return nil, err
	}
	m, ok := f.members[userID]
	if !ok {
		return nil, fmt.Errorf("fakeDiscord: no member %q (use addMember)", userID)
	}
	return m, nil
}

func (f *fakeDiscord) GuildMembers(string, string, int, ...discordgo.RequestOption) ([]*discordgo.Member, error) {
	if err := f.failOn["GuildMembers"]; err != nil {
		return nil, err
	}
	var out []*discordgo.Member
	for _, m := range f.members {
		out = append(out, m)
	}
	return out, nil
}

func (f *fakeDiscord) GuildMemberRoleAdd(guildID, userID, roleID string, _ ...discordgo.RequestOption) error {
	f.roleAdds = append(f.roleAdds, roleChange{guildID, userID, roleID})
	return f.failOn["GuildMemberRoleAdd"]
}

func (f *fakeDiscord) GuildMemberRoleRemove(guildID, userID, roleID string, _ ...discordgo.RequestOption) error {
	f.roleRemoves = append(f.roleRemoves, roleChange{guildID, userID, roleID})
	return f.failOn["GuildMemberRoleRemove"]
}

func (f *fakeDiscord) ChannelMessageSend(channelID, content string, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.sent = append(f.sent, sentMessage{channelID: channelID, content: content})
	return &discordgo.Message{ID: "sent", ChannelID: channelID}, f.failOn["ChannelMessageSend"]
}

func (f *fakeDiscord) ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.sent = append(f.sent, sentMessage{channelID: channelID, send: data})
	return &discordgo.Message{ID: "sent", ChannelID: channelID}, f.failOn["ChannelMessageSendComplex"]
}

func (f *fakeDiscord) ChannelMessageSendEmbed(channelID string, embed *discordgo.MessageEmbed, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.sent = append(f.sent, sentMessage{channelID: channelID, send: &discordgo.MessageSend{Embeds: []*discordgo.MessageEmbed{embed}}})
	return &discordgo.Message{ID: "sent", ChannelID: channelID}, f.failOn["ChannelMessageSendEmbed"]
}

func (f *fakeDiscord) ChannelMessageEditComplex(m *discordgo.MessageEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.messageEdit = append(f.messageEdit, m)
	return &discordgo.Message{ID: m.ID, ChannelID: m.Channel}, f.failOn["ChannelMessageEditComplex"]
}

func (f *fakeDiscord) ChannelMessage(channelID, messageID string, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	if err := f.failOn["ChannelMessage"]; err != nil {
		return nil, err
	}
	m, ok := f.messages[channelID+"/"+messageID]
	if !ok {
		return nil, fmt.Errorf("fakeDiscord: no message %s/%s", channelID, messageID)
	}
	return m, nil
}

func (f *fakeDiscord) UserChannelCreate(recipientID string, _ ...discordgo.RequestOption) (*discordgo.Channel, error) {
	return &discordgo.Channel{ID: "dm-" + recipientID}, f.failOn["UserChannelCreate"]
}

// Compile-time check that the fake has every method Discord lists.
var _ Discord = (*fakeDiscord)(nil)

// ephemeralReplies returns the text of every ephemeral reply the handler sent
// with replyEphemeral.
func (f *fakeDiscord) ephemeralReplies() []string {
	var out []string
	for _, r := range f.responses {
		if r.Data != nil && r.Data.Flags&discordgo.MessageFlagsEphemeral != 0 {
			out = append(out, r.Data.Content)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// interaction builders

const testGuildID = "test-guild"

// slashInteraction builds a slash-command interaction from a user who has the
// given roles, as Discord would deliver it to a handler.
func slashInteraction(userID string, roles []string, command string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		Type:    discordgo.InteractionApplicationCommand,
		GuildID: testGuildID,
		Member: &discordgo.Member{
			User:  &discordgo.User{ID: userID, Username: "user-" + userID},
			Roles: roles,
		},
		Data: discordgo.ApplicationCommandInteractionData{
			Name:    command,
			Options: opts,
		},
	}}
}

// stringOpt is a string option, e.g. the optional reason on /drop.
func stringOpt(name, value string) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Name: name, Type: discordgo.ApplicationCommandOptionString, Value: value,
	}
}

// userOpt is a user option; the value is the chosen user's ID.
func userOpt(name, userID string) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Name: name, Type: discordgo.ApplicationCommandOptionUser, Value: userID,
	}
}

// subcommand wraps options in a subcommand, e.g. /admin player-drop <user>.
func subcommand(name string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Name: name, Type: discordgo.ApplicationCommandOptionSubCommand, Options: opts,
	}
}

// ---------------------------------------------------------------------------
// newTestBot

// testConfig is a Config with distinct, readable IDs, so a test can tell which
// role or channel a handler used.
func testConfig() Config {
	return Config{
		GuildID:          testGuildID,
		BattlerRoleID:    "role-battler",
		JammerRoleID:     "role-jammer",
		OrganizerRoleID:  "role-organizer",
		InactiveRoleID:   "role-inactive",
		AdminChannelID:   "chan-admin",
		BountyChannelID:  "chan-bounty",
		MatchesChannelID: "chan-matches",
		SeasonChannelID:  "chan-season",
	}
}

// fixtureStage names one file per data type from testing/. Each is copied into
// the temp directory under the name the bot expects.
type fixtureStage struct{ metadata, players, matches, season string }

// midSeason is season 8 after round 2: 16 battlers (IDs 1001 and up), no
// signup message, no matches reported in the current round.
var midSeason = fixtureStage{
	metadata: "metadata_C_mid_season.json",
	players:  "players_B_full.json",
	matches:  "matches_B_mid_season.json",
	season:   "season_C_mid_season.json",
}

// newTestBot loads a fixture stage into a fresh temp data directory and
// returns a Bot over it. The real site/data files are never touched. botData
// and dataDir are globals, so tests that use this must not call t.Parallel.
func newTestBot(t *testing.T, stage fixtureStage) *Bot {
	t.Helper()
	dir := t.TempDir()
	copyFixture(t, dir, stage.metadata, "metadata.json")
	copyFixture(t, dir, stage.players, "players.json")
	copyFixture(t, dir, stage.matches, "matches.json")
	copyFixture(t, dir, stage.season, "season.json")
	useDataDir(t, dir)
	if err := loadAllData(); err != nil {
		t.Fatalf("loading fixture stage: %v", err)
	}
	return &Bot{cfg: testConfig()}
}

// ---------------------------------------------------------------------------
// fixture stages and state helpers

// freshLeague is a brand new league: signups open, nobody signed up yet.
var freshLeague = fixtureStage{
	metadata: "metadata_A_preseason.json",
	players:  "players_A_empty.json",
	matches:  "matches_A_empty.json",
	season:   "season_A_empty.json",
}

// signupsOpen has signups open and 20 returning players (1001-1016 battlers,
// 1017-1020 jammers) who already have league history.
var signupsOpen = fixtureStage{
	metadata: "metadata_A_preseason.json",
	players:  "players_B_full.json",
	matches:  "matches_A_empty.json",
	season:   "season_B_signups.json",
}

// signupsClosed is the same 20 players with signups closed and round 1 not
// yet generated.
var signupsClosed = fixtureStage{
	metadata: "metadata_B_signups_closed.json",
	players:  "players_B_full.json",
	matches:  "matches_A_empty.json",
	season:   "season_B_signups.json",
}

// roundThreeActive has rounds 1 and 2 completed and round 3 active, with four
// of its eight tables still unreported (matches S08-017 to S08-020 exist).
// The metadata file says current_round is 2, so tests that need the active
// round call setCurrentRound(3).
var roundThreeActive = fixtureStage{
	metadata: "metadata_C_mid_season.json",
	players:  "players_B_full.json",
	matches:  "matches_D_round3_partial.json",
	season:   "season_D_round3_active.json",
}

// seasonMeta returns the live current_season section of metadata.json.
func seasonMeta() map[string]interface{} {
	return botData.Metadata["current_season"].(map[string]interface{})
}

// setCurrentRound changes the round number the bot thinks it is in.
func setCurrentRound(n int) { seasonMeta()["current_round"] = float64(n) }

// historyPlayer returns one player's entry from the loaded players.json data,
// or nil if there isn't one.
func historyPlayer(id string) map[string]interface{} {
	p, _ := botData.Players["players"].(map[string]interface{})[id].(map[string]interface{})
	return p
}

// readSaved reads and decodes one of the saved data files from dataDir, so a
// test can check what actually reached the disk and not just memory.
func readSaved(t *testing.T, name string) map[string]interface{} {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dataDir, name))
	if err != nil {
		t.Fatalf("reading saved %s: %v", name, err)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("saved %s is not valid JSON: %v", name, err)
	}
	return out
}

// addNamedMember registers a server member with each kind of name set, for
// testing which one the bot picks as the player's nickname.
func (f *fakeDiscord) addNamedMember(userID, nick, globalName, username string, roles ...string) {
	f.members[userID] = &discordgo.Member{
		Nick:  nick,
		User:  &discordgo.User{ID: userID, GlobalName: globalName, Username: username},
		Roles: roles,
	}
}

// noDiscordCalls fails the test if the handler made any call that changes
// something in Discord (roles or messages). Replies to the user are allowed.
func (f *fakeDiscord) noDiscordCalls(t *testing.T) {
	t.Helper()
	if n := len(f.roleAdds) + len(f.roleRemoves) + len(f.sent) + len(f.messageEdit); n != 0 {
		t.Errorf("expected no Discord changes, got adds %+v removes %+v sent %+v edits %d",
			f.roleAdds, f.roleRemoves, f.sent, len(f.messageEdit))
	}
}

// boolOpt is a boolean option, e.g. bounty on /result.
func boolOpt(name string, value bool) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Name: name, Type: discordgo.ApplicationCommandOptionBoolean, Value: value,
	}
}

// matchesSection returns the live current_season section of matches.json.
func matchesSection() map[string]interface{} {
	return botData.Matches["current_season"].(map[string]interface{})
}

// matchRecord returns one match from the current season, or nil.
func matchRecord(id string) map[string]interface{} {
	m, _ := matchesSection()["matches"].(map[string]interface{})[id].(map[string]interface{})
	return m
}

// matchCount is how many matches the current season has.
func matchCount() int {
	return len(matchesSection()["matches"].(map[string]interface{}))
}

// deferredReplies returns the text of every edit made to a deferred reply, as
// replyEphemeralDeferred does after a command defers its response.
func (f *fakeDiscord) deferredReplies() []string {
	var out []string
	for _, e := range f.edits {
		if e.Content != nil {
			out = append(out, *e.Content)
		}
	}
	return out
}

// buttonInteraction builds a button press on message msg in channel channelID.
func buttonInteraction(userID, customID, channelID string, msg *discordgo.Message) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		Type:      discordgo.InteractionMessageComponent,
		GuildID:   testGuildID,
		ChannelID: channelID,
		Message:   msg,
		Member: &discordgo.Member{
			User: &discordgo.User{ID: userID},
		},
		Data: discordgo.MessageComponentInteractionData{CustomID: customID},
	}}
}

// organizerRoles is the role list of an organizer, for building interactions.
func organizerRoles(bot *Bot) []string { return []string{bot.cfg.OrganizerRoleID} }

// itoa formats a player number as the string ID used in the data files.
func itoa(n int) string { return strconv.Itoa(n) }

// intOpt is an integer option. discordgo decodes JSON numbers as float64, so
// the value is stored that way, as it would arrive from Discord.
func intOpt(name string, value int) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Name: name, Type: discordgo.ApplicationCommandOptionInteger, Value: float64(value),
	}
}

// ---------------------------------------------------------------------------
// the extra read-only calls the canary makes (canaryAPI)

func (f *fakeDiscord) GuildRoles(string, ...discordgo.RequestOption) ([]*discordgo.Role, error) {
	if err := f.failOn["GuildRoles"]; err != nil {
		return nil, err
	}
	return f.roles, nil
}

func (f *fakeDiscord) Channel(channelID string, _ ...discordgo.RequestOption) (*discordgo.Channel, error) {
	if err := f.failOn["Channel"]; err != nil {
		return nil, err
	}
	ch, ok := f.channels[channelID]
	if !ok {
		return nil, fmt.Errorf("fakeDiscord: unknown channel %q", channelID)
	}
	return ch, nil
}

func (f *fakeDiscord) UserChannelPermissions(_, channelID string, _ ...discordgo.RequestOption) (int64, error) {
	if err := f.failOn["UserChannelPermissions"]; err != nil {
		return 0, err
	}
	if p, ok := f.perms[channelID]; ok {
		return p, nil
	}
	return allPermissions, nil
}

func (f *fakeDiscord) ApplicationCommands(string, string, ...discordgo.RequestOption) ([]*discordgo.ApplicationCommand, error) {
	if err := f.failOn["ApplicationCommands"]; err != nil {
		return nil, err
	}
	return f.registered, nil
}

var _ canaryAPI = (*fakeDiscord)(nil)

// allPermissions is every permission bit the canary looks at.
const allPermissions = discordgo.PermissionViewChannel | discordgo.PermissionSendMessages |
	discordgo.PermissionEmbedLinks | discordgo.PermissionMentionEveryone | discordgo.PermissionManageRoles

// canaryUserID is a real member of the healthy server, for the season run.
const canaryUserID = "9001"

// newHealthyServer is a fake test server set up the way the canary expects:
// the bot's role sits above the roles it hands out, every channel exists and
// is postable, all slash commands are registered, and the canary user is a member.
func newHealthyServer() (*fakeDiscord, Config) {
	cfg := testConfig()
	f := newFakeDiscord()
	f.users["@me"] = &discordgo.User{ID: f.botID, Username: "canary-bot"}
	f.roles = []*discordgo.Role{
		{ID: "role-bot", Name: "Scorekeeper", Position: 10},
		{ID: cfg.BattlerRoleID, Name: "Battler", Position: 3},
		{ID: cfg.JammerRoleID, Name: "Jammer", Position: 2},
		{ID: cfg.OrganizerRoleID, Name: "Organizer", Position: 5},
		{ID: cfg.InactiveRoleID, Name: "Past Player", Position: 1},
	}
	f.addMember(f.botID, "role-bot")
	f.addMember(canaryUserID)
	for _, id := range []string{cfg.AdminChannelID, cfg.BountyChannelID, cfg.MatchesChannelID, cfg.SeasonChannelID} {
		f.channels[id] = &discordgo.Channel{ID: id, Name: "chan-" + id, GuildID: cfg.GuildID}
	}
	f.registered = commands
	return f, cfg
}
