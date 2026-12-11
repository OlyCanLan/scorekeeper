package main

import (
	"fmt"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// This file holds the helpers shared by handler tests: a fake Discord that
// records what a handler did, builders for slash-command interactions, and
// newTestBot, which loads a fixture stage into a temp data directory.

// ---------------------------------------------------------------------------
// fakeDiscord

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
