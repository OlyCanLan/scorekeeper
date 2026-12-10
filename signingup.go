package main

import (
	"fmt"
	"log"
	neturl "net/url"
	"os"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// handleSignup handles the /signup slash command and its subcommands.
func (b *Bot) handleSignup(s *discordgo.Session, i *discordgo.InteractionCreate) {
	sub := i.ApplicationCommandData().Options[0].Name
	switch sub {
	// /signup battler
	case "battler":
		b.handleSignupBattler(s, i)

	// /signup jammer
	case "jammer":
		b.handleSignupJammer(s, i)

	// /signup decklist
	case "decklist":
		b.handleSignupDecklist(s, i)
	}
}

// handleDrop handles the /drop slash command.
func (b *Bot) handleDrop(s *discordgo.Session, i *discordgo.InteractionCreate) {
	//check if user is currently signed up
	allowedRoles := []string{
		os.Getenv("BATTLER_ID"),
		os.Getenv("JAMMER_ID"),
	}
	// if they dont have the role, reply and return
	if !memberHasRole(i.Member, allowedRoles) {
		replyEphemeral(s, i, "You are already not an active participant in the current season. Carry on 🍁")
		return
	}

	//upkeep initializations
	guildMember, _ := s.GuildMember(i.GuildID, i.Member.User.ID)

	//create drop reason from optional field
	dropReason := "No Reason Provided"
	if len(i.ApplicationCommandData().Options) > 0 {
		dropReason = i.ApplicationCommandData().Options[0].StringValue()
	}

	for _, r := range guildMember.Roles {
		roleName := ""

		if r == os.Getenv("BATTLER_ID") {
			roleName = "Battler ⚔️"
		}

		if r == os.Getenv("JAMMER_ID") {
			roleName = "Jammer 👊"
		}

		//If roleName has not been updated (Not battler or jammer), skip
		if roleName == "" {
			continue
		}

		//Remove the current role and add the Past League Player role
		if err := s.GuildMemberRoleRemove(i.GuildID, i.Member.User.ID, r); err != nil {
			log.Printf("Error removing role %v from %v: %v", r, i.Member.User.ID, err)
		}
		if err := s.GuildMemberRoleAdd(i.GuildID, i.Member.User.ID, os.Getenv("INACTIVE_ID")); err != nil {
			log.Printf("Error adding inactive role to %v: %v", i.Member.User.ID, err)
		}

		//Revise the player's data in season.json
		//lock the data and unlock once returned/finished
		botData.Mutex.Lock()

		//change dropped to true and active to false
		playerData := botData.Season["season_players"].(map[string]interface{})[i.Member.User.ID].(map[string]interface{})
		playerData["dropped"] = true
		playerData["active"] = false

		//save the season
		err := saveSeason()
		botData.Mutex.Unlock()
		if err != nil {
			return
		}

		//Tell the player they have been dropped
		replyEphemeral(s, i, fmt.Sprintf("You have been dropped as a %v for the current season. Hope to see you again in the future!", roleName))
		//Make drop announcement in organizer channel
		if _, err := s.ChannelMessageSend(
			os.Getenv("ADMIN_CHNL_ID"),
			fmt.Sprintf("<@&%v>\n<@%v> has self-dropped as a %v for the current season.\n**Reason:** *%v*", os.Getenv("ORGANIZER_ID"), i.Member.User.ID, roleName, dropReason),
		); err != nil {
			log.Printf("Error sending self-drop announcement to admin channel: %v", err)
		}
		b.updateSignupEmbed(s)

		return
	}
}

// handleSignupBattler handles /signup battler.
func (b *Bot) handleSignupBattler(s *discordgo.Session, i *discordgo.InteractionCreate) {
	//Read metadata for if league signups are open
	signupStatus := botData.Metadata["current_season"].(map[string]interface{})["signups"].(bool)

	//if signupStatus is false, let the user know and return
	if !signupStatus {
		replyEphemeral(s, i, "Signups are currently closed for this season. Please use `/signup jammer` if you are interested in joining as a Jammer 👊.")
		return
	}

	//upkeep initialization
	guildMember, _ := s.GuildMember(i.GuildID, i.Member.User.ID)

	//check current roles. If already a battler, let them know they are signed up. If they are a jammer, remove the jammer role
	for _, r := range guildMember.Roles {
		if r == os.Getenv("BATTLER_ID") {
			//Already signed up!
			replyEphemeral(s, i, "You are already signed up as a Battler ⚔️ for this season.\n*If you would like to change roles to a Jammer 👊 you can use the `/signup jammer` command.*")
			return
		}
		if r == os.Getenv("JAMMER_ID") {
			if err := s.GuildMemberRoleRemove(i.GuildID, i.Member.User.ID, os.Getenv("JAMMER_ID")); err != nil {
				log.Printf("Error removing Jammer role from %v: %v", i.Member.User.ID, err)
			}
		}
	}

	//Revise the player's data in season.json
	//lock the data and unlock once returned/finished
	botData.Mutex.Lock()

	seasonPlayers := botData.Season["season_players"].(map[string]interface{})

	//Logic check if player already in season data
	existingSeasonPlayer, exists := seasonPlayers[i.Member.User.ID]

	if exists {

		//Player already exists -> update their role
		playerData := existingSeasonPlayer.(map[string]interface{})
		playerData["role"] = "battler"
		playerData["active"] = true
		playerData["dropped"] = false
		playerData["decklist"].(map[string]interface{})["url"] = "Not Submitted"

	} else {

		//New player to season -> create fresh entry
		seasonPlayers[i.Member.User.ID] = map[string]interface{}{
			"active": true,
			"decklist": map[string]interface{}{
				"url":      "Not Submitted",
				"name":     "",
				"approved": false,
			},
			"dropped":      false,
			"pairings":     []interface{}{},
			"opponents":    []interface{}{},
			"received_bye": false,
			"role":         "battler",
			"standings": map[string]interface{}{
				"points":                0,
				"wins":                  0,
				"losses":                0,
				"game_wins":             0,
				"game_losses":           0,
				"wins_nonbounty":        0,
				"losses_nonbounty":      0,
				"game_wins_nonbounty":   0,
				"game_losses_nonbounty": 0,
			},
		}

	}

	//Revise the player's data in players.json
	playersHistory := botData.Players["players"].(map[string]interface{})

	//Set player server name (nick). If no server name, use display name (global name). If no display name use username
	nickname := guildMember.Nick
	if nickname == "" {
		nickname = guildMember.User.GlobalName
	}
	if nickname == "" {
		nickname = guildMember.User.Username
	}

	//Logic check if player exists in players.json
	existingHistoricalPlayer, exists := playersHistory[i.Member.User.ID]

	if exists {

		//Player already exists -> update their discord nickname or username
		playerData := existingHistoricalPlayer.(map[string]interface{})
		playerData["discord_nickname"] = nickname

	} else {

		//New player to league overall -> create fresh entry
		playersHistory[i.Member.User.ID] = map[string]interface{}{
			"discord_nickname": nickname,
			"historical_record": map[string]interface{}{
				"game_losses":           0,
				"game_wins":             0,
				"losses":                0,
				"wins":                  0,
				"wins_nonbounty":        0,
				"losses_nonbounty":      0,
				"game_wins_nonbounty":   0,
				"game_losses_nonbounty": 0,
			},
			"last_decklist": map[string]interface{}{
				"name": "",
				"url":  "",
			},
			"seasons_played": []interface{}{},
		}

	}

	//save the season and players jsons together, so a crash cannot leave one without the other
	err_save := saveFiles(seasonFile, playersFile)
	//unlock botdata
	botData.Mutex.Unlock()

	//Print errors if any (AFTER UNLOCKING)
	if err_save != nil {
		return
	}

	//Add battler role
	if err := s.GuildMemberRoleAdd(i.GuildID, i.Member.User.ID, os.Getenv("BATTLER_ID")); err != nil {
		log.Printf("Error adding Battler role to %v: %v", i.Member.User.ID, err)
	}
	b.updateSignupEmbed(s)
	//Respond with an ephemeral message
	replyEphemeral(s, i, "Thanks for signing up as a Battler ⚔️ for this season!\n**Please use the `/signup decklist` command to provide your decklist before the season starts.**")
}

// handleSignupJammer handles /signup jammer.
func (b *Bot) handleSignupJammer(s *discordgo.Session, i *discordgo.InteractionCreate) {

	//upkeep initialization
	guildMember, _ := s.GuildMember(i.GuildID, i.Member.User.ID)

	//check current roles. If already a jammer, let them know they are signed up. If they are a battler, remove the battler role
	for _, r := range guildMember.Roles {
		if r == os.Getenv("JAMMER_ID") {
			//Already signed up!
			replyEphemeral(s, i, "You are already signed up as a Jammer 👊 for this season.\n*If you would like to change roles to a Battler ⚔️ and signups are currently open you can use the `/signup battler` command.*")
			return
		}
		if r == os.Getenv("BATTLER_ID") {
			if err := s.GuildMemberRoleRemove(i.GuildID, i.Member.User.ID, os.Getenv("BATTLER_ID")); err != nil {
				log.Printf("Error removing Battler role from %v: %v", i.Member.User.ID, err)
			}
		}
	}

	//Revise the player's data in season.json
	//lock the data and unlock once returned/finished
	botData.Mutex.Lock()

	seasonPlayers := botData.Season["season_players"].(map[string]interface{})

	//Logic check if player already in season data
	existingPlayer, exists := seasonPlayers[i.Member.User.ID]

	if exists {

		//Player already exists -> update their role
		playerData := existingPlayer.(map[string]interface{})
		playerData["role"] = "jammer"
		playerData["active"] = true
		playerData["dropped"] = false

	} else {

		//New player to season -> create fresh entry
		seasonPlayers[i.Member.User.ID] = map[string]interface{}{
			"active": true,
			"decklist": map[string]interface{}{
				"url":      "Not Submitted",
				"name":     "",
				"approved": false,
			},
			"dropped":      false,
			"pairings":     []interface{}{},
			"opponents":    []interface{}{},
			"received_bye": false,
			"role":         "jammer",
			"standings": map[string]interface{}{
				"points":                0,
				"wins":                  0,
				"losses":                0,
				"game_wins":             0,
				"game_losses":           0,
				"wins_nonbounty":        0,
				"losses_nonbounty":      0,
				"game_wins_nonbounty":   0,
				"game_losses_nonbounty": 0,
			},
		}

	}

	//Revise the player's data in players.json
	playersHistory := botData.Players["players"].(map[string]interface{})

	//Set player server name (nick). If no server name, use display name (global name). If no display name use username
	nickname := guildMember.Nick
	if nickname == "" {
		nickname = guildMember.User.GlobalName
	}
	if nickname == "" {
		nickname = guildMember.User.Username
	}

	//Logic check if player exists in players.json
	existingHistoricalPlayer, exists := playersHistory[i.Member.User.ID]

	if exists {

		//Player already exists -> update their discord nickname or username
		playerData := existingHistoricalPlayer.(map[string]interface{})
		playerData["discord_nickname"] = nickname

	} else {

		//New player to league overall -> create fresh entry
		playersHistory[i.Member.User.ID] = map[string]interface{}{
			"discord_nickname": nickname,
			"historical_record": map[string]interface{}{
				"game_losses":           0,
				"game_wins":             0,
				"losses":                0,
				"wins":                  0,
				"wins_nonbounty":        0,
				"losses_nonbounty":      0,
				"game_wins_nonbounty":   0,
				"game_losses_nonbounty": 0,
			},
			"last_decklist": map[string]interface{}{
				"name": "",
				"url":  "",
			},
			"seasons_played": []interface{}{},
		}

	}

	//save the season and players jsons together, so a crash cannot leave one without the other
	err_save := saveFiles(seasonFile, playersFile)
	//unlock botdata
	botData.Mutex.Unlock()

	//Print errors if any (AFTER UNLOCKING)
	if err_save != nil {
		return
	}

	//Add jammer role
	if err := s.GuildMemberRoleAdd(i.GuildID, i.Member.User.ID, os.Getenv("JAMMER_ID")); err != nil {
		log.Printf("Error adding Jammer role to %v: %v", i.Member.User.ID, err)
	}
	b.updateSignupEmbed(s)
	//Respond with an ephemeral message
	replyEphemeral(s, i, "Thanks for signing up as a Jammer 👊 for this season!")
}

// handleSignupDecklist handles /signup decklist.
func (b *Bot) handleSignupDecklist(s *discordgo.Session, i *discordgo.InteractionCreate) {
	//Update season.json -> "season_players" -> userID -> "decklist" -> "name" and "url"

	//check if user is allowed to complete command
	allowedRoles := []string{
		os.Getenv("BATTLER_ID"),
	}

	if !memberHasRole(i.Member, allowedRoles) {
		replyEphemeral(s, i, "Only Battlers ⚔️ need to submit a decklist. Please contact a league organizer if you are missing the correct role.")
		return
	}

	//Lock bot data
	botData.Mutex.Lock()

	//Logic check if player already in season data
	existingSeasonPlayer, exists := botData.Season["season_players"].(map[string]interface{})[i.Member.User.ID]

	//If exists = false, then there is something here. They dont have player data in season.json but are holding the battler role.
	if !exists {
		replyEphemeral(s, i, fmt.Sprintf("No seasonal player data found for <@%v>. An organizer will correct the issue shortly", i.Member.User.ID))

		//Make error announcement in organizer channel
		if _, err := s.ChannelMessageSend(
			os.Getenv("ADMIN_CHNL_ID"),
			fmt.Sprintf("<@&%v> - Bot failed to retrieve <@%v>'s player data for decklist submission.\nThey either incorrectly have the Battler ⚔️ role, or their data has been corrupted.", os.Getenv("ORGANIZER_ID"), i.Member.User.ID),
		); err != nil {
			log.Printf("Error sending decklist data failure notice to admin channel: %v", err)
		}
		botData.Mutex.Unlock()
		return
	}

	//Get player decklist data
	playerDecklistData := existingSeasonPlayer.(map[string]interface{})["decklist"]
	currentDecklist := playerDecklistData.(map[string]interface{})["url"]

	//Read metadata for if league signups are open
	signupStatus := botData.Metadata["current_season"].(map[string]interface{})["signups"].(bool)

	//if signupStatus is false and their currentDecklist was not submitted, let the user know.
	if !signupStatus && currentDecklist == "Not Submitted" {
		replyEphemeral(s, i, "Signups are currently closed for this season. It appears you do not have a submitted decklist. Please contact an organizer.")
		botData.Mutex.Unlock()
		return
	}
	//if signupStatus is false, let the user know and return including their submitted decklist.
	if !signupStatus {
		replyEphemeral(s, i, fmt.Sprintf("Signups are currently closed for this season. Please use the original decklist submitted:\n%v", currentDecklist))
		botData.Mutex.Unlock()
		return
	}

	//gathers the options
	options := i.ApplicationCommandData().Options

	//establish the variables from the command
	var url string
	var name string

	//Goes one layer deeper here because this is a subcommand
	for _, opt := range options {
		if opt.Name == "decklist" {
			for _, subOpt := range opt.Options {
				switch subOpt.Name {
				case "url":
					url = string(subOpt.StringValue())
				case "name":
					name = string(subOpt.StringValue())
				}
			}
		}

	}

	//If no name submitted just use a generic DECKLIST
	if name == "" {
		name = "DECKLIST"
	}

	//Normalize the URL formatting
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		url = "https://" + url
	}
	_, err := neturl.ParseRequestURI(url)
	if err != nil {
		replyEphemeral(s, i, fmt.Sprintf("The URL provided is invalid. Please resubmit `/signup decklist` with a valid URL.\n%v", url))
		botData.Mutex.Unlock()
		return
	}

	//Assign the playerDecklistData
	playerDecklistData.(map[string]interface{})["url"] = url
	playerDecklistData.(map[string]interface{})["name"] = name
	playerDecklistData.(map[string]interface{})["approved"] = false

	//Save season.json
	err_season := saveSeason()
	//Unlock botdata
	botData.Mutex.Unlock()
	//Print errors AFTER unlock
	if err_season != nil {
		return
	}

	//Reply with ephemeral reply confirming submission
	replyEphemeral(s, i, fmt.Sprintf("Your decklist has been submitted.\n[%v](%v)", name, url))

	//Send message that the decklist is ready for review in admin channel
	embed := &discordgo.MessageEmbed{
		Title:       "Decklist Review Needed",
		Description: fmt.Sprintf("<@%v> submitted a decklist for review", i.Member.User.ID),
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "Deck",
				Value:  fmt.Sprintf("[%s](%s)", name, url),
				Inline: true,
			},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: i.Member.User.ID,
		},
		Color: 0xD80621, // Canadian Flag Red 🍁
	}

	//Send message in Bounty Board channel
	_, err_post := s.ChannelMessageSendComplex(
		os.Getenv("ADMIN_CHNL_ID"),
		&discordgo.MessageSend{
			Content: fmt.Sprintf("<@&%v>", os.Getenv("ORGANIZER_ID")),
			Embed:   embed,
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{
							Label:    "Approve",
							Style:    discordgo.SuccessButton,
							CustomID: "approved",
						},
						discordgo.Button{
							Label:    "Reject",
							Style:    discordgo.DangerButton,
							CustomID: "rejected",
						},
					},
				},
			},
		},
	)
	if err_post != nil {
		log.Printf("Error sending message in admin channel: %v", err_post)
		return
	}
}
