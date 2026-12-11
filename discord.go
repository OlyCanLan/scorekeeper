package main

import "github.com/bwmarrin/discordgo"

// Discord is the part of Discord the command handlers use. Handlers take this
// instead of a *discordgo.Session so tests can pass a fake that records calls
// and needs no network or token.
//
// Keep it to what handlers really call. Each method has the same signature as
// the *discordgo.Session method of the same name, so the real session
// satisfies it with no glue. Startup-only calls (registerCommands, opening the
// connection) still use the real session.
type Discord interface {
	// Replying to a slash command or button press.
	InteractionRespond(interaction *discordgo.Interaction, resp *discordgo.InteractionResponse, options ...discordgo.RequestOption) error
	InteractionResponseEdit(interaction *discordgo.Interaction, newresp *discordgo.WebhookEdit, options ...discordgo.RequestOption) (*discordgo.Message, error)

	// Looking up a user's profile.
	User(userID string, options ...discordgo.RequestOption) (*discordgo.User, error)

	// Server members and their roles.
	GuildMember(guildID, userID string, options ...discordgo.RequestOption) (*discordgo.Member, error)
	GuildMembers(guildID string, after string, limit int, options ...discordgo.RequestOption) ([]*discordgo.Member, error)
	GuildMemberRoleAdd(guildID, userID, roleID string, options ...discordgo.RequestOption) error
	GuildMemberRoleRemove(guildID, userID, roleID string, options ...discordgo.RequestOption) error

	// Posting, reading and editing messages, and opening DMs.
	ChannelMessageSend(channelID string, content string, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessageSendEmbed(channelID string, embed *discordgo.MessageEmbed, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessageEditComplex(m *discordgo.MessageEdit, options ...discordgo.RequestOption) (*discordgo.Message, error)
	ChannelMessage(channelID, messageID string, options ...discordgo.RequestOption) (*discordgo.Message, error)
	UserChannelCreate(recipientID string, options ...discordgo.RequestOption) (*discordgo.Channel, error)

	// BotUserID is the bot's own Discord user ID, used to recognise messages
	// the bot posted. It replaces reading s.State.User.ID, because an
	// interface cannot expose a field.
	BotUserID() string
}

// liveDiscord is the real thing: a *discordgo.Session plus BotUserID. Embedding
// the session promotes all its methods, so only BotUserID is written out.
type liveDiscord struct {
	*discordgo.Session
}

// BotUserID returns the logged-in bot's user ID.
func (d liveDiscord) BotUserID() string {
	return d.State.User.ID
}

// Compile-time check that liveDiscord has every method Discord lists.
var _ Discord = liveDiscord{}
