package main

import (
	"fmt"
	"log"
	"strings"
	"sync/atomic"

	"github.com/bwmarrin/discordgo"
)

// dryRunDiscord is a Discord that looks things up for real but does not change
// anything. It is used when DRY_RUN=true, so a command can be run end to end
// against a real server and the log shows what the bot would have done.
//
//   - Lookups (members, users, messages) and the bot's own ID go to the real
//     Discord, because handlers need true answers.
//   - Replies to the person who ran the command (InteractionRespond and
//     InteractionResponseEdit) also go through, so they can see the outcome.
//   - Everything that changes the server is logged and skipped: role changes,
//     channel posts, message edits and DMs. Methods that return a message
//     return one with a made-up ID, so flows that save the ID (such as
//     /result) still run to the end.
//
// The JSON data files are not part of Discord, so dry-run still saves them.
// Use DATA_DIR to point at a scratch copy.
type dryRunDiscord struct {
	Discord // the real thing: lookups, interaction replies and BotUserID come from here

	logf func(format string, args ...interface{})
}

// fakeIDs numbers the message IDs dry-run invents. It is shared, so IDs stay
// unique across commands even though each command gets its own wrapper.
var fakeIDs atomic.Int64

func newDryRunDiscord(inner Discord, logf func(format string, args ...interface{})) *dryRunDiscord {
	return &dryRunDiscord{Discord: inner, logf: logf}
}

func (d *dryRunDiscord) say(format string, args ...interface{}) {
	d.logf("[dry-run] would "+format, args...)
}

func fakeMessage(channelID string) *discordgo.Message {
	return &discordgo.Message{
		ID:        fmt.Sprintf("dry-run-%d", fakeIDs.Add(1)),
		ChannelID: channelID,
	}
}

// describe summarises a message for the log: its text and the titles of any embeds.
func describe(content string, embeds ...*discordgo.MessageEmbed) string {
	var titles []string
	for _, e := range embeds {
		if e != nil {
			titles = append(titles, e.Title)
		}
	}
	out := fmt.Sprintf("%q", content)
	if len(titles) > 0 {
		out += fmt.Sprintf(" with embed(s) %q", strings.Join(titles, ", "))
	}
	return out
}

func (d *dryRunDiscord) GuildMemberRoleAdd(guildID, userID, roleID string, _ ...discordgo.RequestOption) error {
	d.say("add role %s to user %s in guild %s", roleID, userID, guildID)
	return nil
}

func (d *dryRunDiscord) GuildMemberRoleRemove(guildID, userID, roleID string, _ ...discordgo.RequestOption) error {
	d.say("remove role %s from user %s in guild %s", roleID, userID, guildID)
	return nil
}

func (d *dryRunDiscord) ChannelMessageSend(channelID, content string, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	d.say("send to channel %s: %s", channelID, describe(content))
	return fakeMessage(channelID), nil
}

func (d *dryRunDiscord) ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	embeds := data.Embeds
	if data.Embed != nil {
		embeds = append(embeds, data.Embed)
	}
	d.say("send to channel %s: %s", channelID, describe(data.Content, embeds...))
	return fakeMessage(channelID), nil
}

func (d *dryRunDiscord) ChannelMessageSendEmbed(channelID string, embed *discordgo.MessageEmbed, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	d.say("send to channel %s: %s", channelID, describe("", embed))
	return fakeMessage(channelID), nil
}

func (d *dryRunDiscord) ChannelMessageEditComplex(m *discordgo.MessageEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	var embeds []*discordgo.MessageEmbed
	if m.Embeds != nil {
		embeds = *m.Embeds
	}
	d.say("edit message %s in channel %s: %s", m.ID, m.Channel, describe("", embeds...))
	return &discordgo.Message{ID: m.ID, ChannelID: m.Channel}, nil
}

func (d *dryRunDiscord) UserChannelCreate(recipientID string, _ ...discordgo.RequestOption) (*discordgo.Channel, error) {
	d.say("open a DM with user %s", recipientID)
	return &discordgo.Channel{ID: "dry-run-dm-" + recipientID}, nil
}

// Compile-time check that the wrapper still satisfies Discord.
var _ Discord = (*dryRunDiscord)(nil)

// discord returns what a handler should talk to for this session: the real
// Discord, or the dry-run wrapper around it when DRY_RUN is on.
func (b *Bot) discord(session *discordgo.Session) Discord {
	live := liveDiscord{session}
	if b.cfg.DryRun {
		return newDryRunDiscord(live, log.Printf)
	}
	return live
}
