package main

import (
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"unicode/utf8"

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
// A message Discord would refuse (too long, too many embed fields and so on) is
// refused here too, with the same kind of error, and recorded in problems. A
// dry run therefore also answers "would this post have worked?".
//
// The JSON data files are not part of Discord, so dry-run still saves them.
// Use DATA_DIR to point at a scratch copy.
type dryRunDiscord struct {
	Discord // the real thing: lookups, interaction replies and BotUserID come from here

	logf func(format string, args ...interface{})

	// problems lists every message dry-run refused because Discord would have.
	problems []string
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

// Discord's limits on a message and its embeds.
const (
	maxContent          = 2000
	maxEmbedsPerMessage = 10
	maxEmbedTitle       = 256
	maxEmbedDescription = 4096
	maxEmbedFields      = 25
	maxFieldName        = 256
	maxFieldValue       = 1024
	maxFooterText       = 2048
	maxEmbedTotal       = 6000 // title, description, fields, footer and author, across all embeds in one message
)

// payloadProblems lists every way a message with this content and these
// embeds breaks Discord's limits. An empty list means Discord would accept it.
func payloadProblems(content string, embeds []*discordgo.MessageEmbed) []string {
	var out []string
	chars := utf8.RuneCountInString
	if n := chars(content); n > maxContent {
		out = append(out, fmt.Sprintf("content is %d characters (max %d)", n, maxContent))
	}
	if len(embeds) > maxEmbedsPerMessage {
		out = append(out, fmt.Sprintf("%d embeds (max %d)", len(embeds), maxEmbedsPerMessage))
	}
	total := 0
	for n, e := range embeds {
		if e == nil {
			continue
		}
		where := fmt.Sprintf("embed %d", n+1)
		total += chars(e.Title) + chars(e.Description)
		if c := chars(e.Title); c > maxEmbedTitle {
			out = append(out, fmt.Sprintf("%s title is %d characters (max %d)", where, c, maxEmbedTitle))
		}
		if c := chars(e.Description); c > maxEmbedDescription {
			out = append(out, fmt.Sprintf("%s description is %d characters (max %d)", where, c, maxEmbedDescription))
		}
		if len(e.Fields) > maxEmbedFields {
			out = append(out, fmt.Sprintf("%s has %d fields (max %d)", where, len(e.Fields), maxEmbedFields))
		}
		for f, field := range e.Fields {
			total += chars(field.Name) + chars(field.Value)
			// Only maximums are checked. Discord is known to accept the
			// season announcement's field with no name, so "must not be
			// empty" is not a rule this check can safely enforce.
			if c := chars(field.Name); c > maxFieldName {
				out = append(out, fmt.Sprintf("%s field %d name is %d characters (max %d)", where, f+1, c, maxFieldName))
			}
			if c := chars(field.Value); c > maxFieldValue {
				out = append(out, fmt.Sprintf("%s field %d (%q) value is %d characters (max %d)", where, f+1, field.Name, c, maxFieldValue))
			}
		}
		if e.Footer != nil {
			total += chars(e.Footer.Text)
			if c := chars(e.Footer.Text); c > maxFooterText {
				out = append(out, fmt.Sprintf("%s footer is %d characters (max %d)", where, c, maxFooterText))
			}
		}
		if e.Author != nil {
			total += chars(e.Author.Name)
		}
	}
	if total > maxEmbedTotal {
		out = append(out, fmt.Sprintf("embeds total %d characters (max %d)", total, maxEmbedTotal))
	}
	return out
}

// refuse returns the error Discord would give for a message that breaks its
// limits, and remembers the problem. It returns nil when the message is fine.
func (d *dryRunDiscord) refuse(channelID, content string, embeds []*discordgo.MessageEmbed) error {
	probs := payloadProblems(content, embeds)
	if len(probs) == 0 {
		return nil
	}
	msg := fmt.Sprintf("message for channel %s: %s", channelID, strings.Join(probs, "; "))
	d.problems = append(d.problems, msg)
	d.logf("[dry-run] Discord would REJECT this %s", msg)
	return fmt.Errorf("discord would reject the %s", msg)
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
	if err := d.refuse(channelID, content, nil); err != nil {
		return nil, err
	}
	d.say("send to channel %s: %s", channelID, describe(content))
	return fakeMessage(channelID), nil
}

func (d *dryRunDiscord) ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	embeds := data.Embeds
	if data.Embed != nil {
		embeds = append(embeds, data.Embed)
	}
	if err := d.refuse(channelID, data.Content, embeds); err != nil {
		return nil, err
	}
	d.say("send to channel %s: %s", channelID, describe(data.Content, embeds...))
	return fakeMessage(channelID), nil
}

func (d *dryRunDiscord) ChannelMessageSendEmbed(channelID string, embed *discordgo.MessageEmbed, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	if err := d.refuse(channelID, "", []*discordgo.MessageEmbed{embed}); err != nil {
		return nil, err
	}
	d.say("send to channel %s: %s", channelID, describe("", embed))
	return fakeMessage(channelID), nil
}

func (d *dryRunDiscord) ChannelMessageEditComplex(m *discordgo.MessageEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	var embeds []*discordgo.MessageEmbed
	if m.Embeds != nil {
		embeds = *m.Embeds
	}
	content := ""
	if m.Content != nil {
		content = *m.Content
	}
	if err := d.refuse(m.Channel, content, embeds); err != nil {
		return nil, err
	}
	d.say("edit message %s in channel %s: %s", m.ID, m.Channel, describe(content, embeds...))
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
