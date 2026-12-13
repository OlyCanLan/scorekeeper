package main

import (
	"log"

	"github.com/bwmarrin/discordgo"
)

// Ephemeral reply function.
// Cleans up the code quite a bit. Does not handle embeds. ALWAYS ephemeral
func replyEphemeral(s Discord, i *discordgo.InteractionCreate, message string) {
	if err := s.InteractionRespond(
		i.Interaction,
		&discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: message,
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		},
	); err != nil {
		log.Printf("Error sending ephemeral reply: %v", err)
	}
}

// Like replyEphemeral, but for use after the interaction has already been
// deferred with InteractionResponseDeferredChannelMessageWithSource.
// Edits the deferred response instead of sending an initial one.
func replyEphemeralDeferred(s Discord, i *discordgo.InteractionCreate, message string) {
	if _, err := s.InteractionResponseEdit(
		i.Interaction,
		&discordgo.WebhookEdit{
			Content: &message,
		},
	); err != nil {
		log.Printf("Error editing deferred reply: %v", err)
	}
}

// function for role check for slash commands.
// returns true if role is met, false if not.
func memberHasRole(member *discordgo.Member, allowedRoles []string) bool {
	for _, memberRole := range member.Roles {

		for _, allowedRole := range allowedRoles {

			if memberRole == allowedRole {
				return true
			}
		}
	}
	return false
}

// function to filter matches in the current season for "active" matches (NOT logged and NOT voided)
// returns a new filtered map
func filterActiveMatches(matches map[string]interface{}) map[string]interface{} {
	filtered := make(map[string]interface{})

	for matchID, match := range matches {
		matchData := match.(map[string]interface{})
		status := matchData["status"].(string)
		if status != "logged" && status != "voided" {
			filtered[matchID] = match
		}
	}

	return filtered
}

// optionUser returns the user chosen in a slash-command user option. It does
// what discordgo's own UserValue does (look the user up, and fall back to just
// the ID if that fails), but through s, so tests can fake the lookup.
func optionUser(s Discord, o *discordgo.ApplicationCommandInteractionDataOption) *discordgo.User {
	// With a nil session UserValue makes no network call. It still checks the
	// option's type and extracts the ID.
	userID := o.UserValue(nil).ID
	u, err := s.User(userID)
	if err != nil {
		return &discordgo.User{ID: userID}
	}
	return u
}
