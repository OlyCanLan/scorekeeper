package main

import "github.com/bwmarrin/discordgo"

// Ephemeral reply function.
// Cleans up the code quite a bit. Does not handle embeds. ALWAYS ephemeral
func replyEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, message string) {
	s.InteractionRespond(
		i.Interaction,
		&discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: message,
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		},
	)
}

// Like replyEphemeral, but for use after the interaction has already been
// deferred with InteractionResponseDeferredChannelMessageWithSource.
// Edits the deferred response instead of sending an initial one.
func replyEphemeralDeferred(s *discordgo.Session, i *discordgo.InteractionCreate, message string) {
	s.InteractionResponseEdit(
		i.Interaction,
		&discordgo.WebhookEdit{
			Content: &message,
		},
	)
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
