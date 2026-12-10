package main

import (
	"fmt"
	"log"
	neturl "net/url"
	"os"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// handleAdmin handles the /admin slash command and its subcommands.
// Admin commands. Edit player data and match data
func (b *Bot) handleAdmin(s *discordgo.Session, i *discordgo.InteractionCreate) {
	sub := i.ApplicationCommandData().Options[0].Name

	//role check here for ADMINS only
	allowedRoles := []string{
		os.Getenv("ORGANIZER_ID"),
	}

	if !memberHasRole(i.Member, allowedRoles) {
		replyEphemeral(s, i, "Only admins/organizers may complete this command. Carry on 🍁!")
		return
	}

	switch sub {
	case "player-signup": //Admin version of signup for selected player
		b.handleAdminPlayerSignup(s, i)

	case "player-decklist": //Admin verion of decklist submission.
		b.handleAdminPlayerDecklist(s, i)

	case "player-drop": //Admin version of drop for selected player
		b.handleAdminPlayerDrop(s, i)

	case "player-points": //Manually modifies points of a specified player
		b.handleAdminPlayerPoints(s, i)

	case "player-info": //Generates player info for a specified player
		b.handleAdminPlayerInfo(s, i)

	case "match-edit": //Allows revision of a match's data using its matchID.
		b.handleAdminMatchEdit(s, i)

	case "match-delete": //Removes a match from the matches data using its matchID.
		b.handleAdminMatchDelete(s, i)
	}
}

// handleAdminPlayerSignup handles /admin player-signup.
// Admin version of signup for selected player
func (b *Bot) handleAdminPlayerSignup(s *discordgo.Session, i *discordgo.InteractionCreate) {

	//Gather info submitted in command
	subOptions := i.ApplicationCommandData().Options[0].Options

	//Player
	player := subOptions[0].UserValue(s)

	//Role
	role := subOptions[1].StringValue()

	switch role {
	case "battler":

		//Read metadata for if league signups are open
		signupStatus := botData.Metadata["current_season"].(map[string]interface{})["signups"].(bool)

		//if signupStatus is false, let the user know and return
		if !signupStatus {
			replyEphemeral(s, i, "Signups are currently closed for this season. Please use `/league open-signups` to open signups and then resubmit.")
			return
		}

		//upkeep initialization
		guildMember, _ := s.GuildMember(i.GuildID, player.ID)

		//check current roles. If already a battler, let them know they are signed up. If they are a jammer, remove the jammer role
		for _, r := range guildMember.Roles {
			if r == os.Getenv("BATTLER_ID") {
				//Already signed up!
				replyEphemeral(s, i, fmt.Sprintf("<@%v> is already signed up as a Battler ⚔️ for this season.", player.ID))
				return
			}
			if r == os.Getenv("JAMMER_ID") {
				if err := s.GuildMemberRoleRemove(i.GuildID, player.ID, os.Getenv("JAMMER_ID")); err != nil {
					log.Printf("Error removing Jammer role from %v: %v", player.ID, err)
				}
			}
		}

		//Revise the player's data in season.json
		//lock the data and unlock once returned/finished
		botData.Mutex.Lock()

		seasonPlayers := botData.Season["season_players"].(map[string]interface{})

		//Logic check if player already in season data
		existingSeasonPlayer, exists := seasonPlayers[player.ID]

		if exists {

			//Player already exists -> update their role
			playerData := existingSeasonPlayer.(map[string]interface{})
			playerData["role"] = "battler"
			playerData["active"] = true
			playerData["dropped"] = false
			playerData["decklist"].(map[string]interface{})["url"] = "Not Submitted"

		} else {

			//New player to season -> create fresh entry
			seasonPlayers[player.ID] = map[string]interface{}{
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
					"points":      0,
					"wins":        0,
					"losses":      0,
					"game_wins":   0,
					"game_losses": 0,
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
		existingHistoricalPlayer, exists := playersHistory[player.ID]

		if exists {

			//Player already exists -> update their discord nickname or username
			playerData := existingHistoricalPlayer.(map[string]interface{})
			playerData["discord_nickname"] = nickname

		} else {

			//New player to league overall -> create fresh entry
			playersHistory[player.ID] = map[string]interface{}{
				"discord_nickname": nickname,
				"historical_record": map[string]interface{}{
					"game_losses": 0,
					"game_wins":   0,
					"losses":      0,
					"wins":        0,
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
		if err := s.GuildMemberRoleAdd(i.GuildID, player.ID, os.Getenv("BATTLER_ID")); err != nil {
			log.Printf("Error adding Battler role to %v: %v", player.ID, err)
		}

		//Respond with an ephemeral message
		replyEphemeral(s, i, fmt.Sprintf("<@%v> has been signed up as a Battler ⚔️ for this season!\n**Please direct them to use the `/signup decklist` command to provide their decklist before the season starts.**", player.ID))

	case "jammer":

		//upkeep initialization
		guildMember, _ := s.GuildMember(i.GuildID, player.ID)

		//check current roles. If already a jammer, let them know they are signed up. If they are a battler, remove the battler role

		for _, r := range guildMember.Roles {
			if r == os.Getenv("JAMMER_ID") {
				//Already signed up!
				replyEphemeral(s, i, fmt.Sprintf("<@%v> is already signed up as a Jammer 👊 for this season.", player.ID))
				return
			}
			if r == os.Getenv("BATTLER_ID") {
				if err := s.GuildMemberRoleRemove(i.GuildID, player.ID, os.Getenv("BATTLER_ID")); err != nil {
					log.Printf("Error removing Battler role from %v: %v", player.ID, err)
				}
			}
		}

		//Revise the player's data in season.json
		//lock the data and unlock once returned/finished
		botData.Mutex.Lock()

		seasonPlayers := botData.Season["season_players"].(map[string]interface{})

		//Logic check if player already in season data
		existingPlayer, exists := seasonPlayers[player.ID]

		if exists {

			//Player already exists -> update their role
			playerData := existingPlayer.(map[string]interface{})
			playerData["role"] = "jammer"
			playerData["active"] = true
			playerData["dropped"] = false

		} else {

			//New player to season -> create fresh entry
			seasonPlayers[player.ID] = map[string]interface{}{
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
					"points":      0,
					"wins":        0,
					"losses":      0,
					"game_wins":   0,
					"game_losses": 0,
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
		existingHistoricalPlayer, exists := playersHistory[player.ID]

		if exists {

			//Player already exists -> update their discord nickname or username
			playerData := existingHistoricalPlayer.(map[string]interface{})
			playerData["discord_nickname"] = nickname

		} else {

			//New player to league overall -> create fresh entry
			playersHistory[player.ID] = map[string]interface{}{
				"discord_nickname": nickname,
				"historical_record": map[string]interface{}{
					"game_losses": 0,
					"game_wins":   0,
					"losses":      0,
					"wins":        0,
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
		if err := s.GuildMemberRoleAdd(i.GuildID, player.ID, os.Getenv("JAMMER_ID")); err != nil {
			log.Printf("Error adding Jammer role to %v: %v", player.ID, err)
		}

		//Respond with an ephemeral message
		replyEphemeral(s, i, fmt.Sprintf("<@%v> has been signed up as a Jammer 👊 for this season!", player.ID))
	}
}

// handleAdminPlayerDecklist handles /admin player-decklist.
// Admin verion of decklist submission.
func (b *Bot) handleAdminPlayerDecklist(s *discordgo.Session, i *discordgo.InteractionCreate) {

	//Gather info submitted in command
	subOptions := i.ApplicationCommandData().Options[0].Options

	//Player
	player := subOptions[0].UserValue(s)

	//decklist & name
	url := subOptions[1].StringValue()
	name := subOptions[2].StringValue()

	//Lock bot data
	botData.Mutex.Lock()

	//Logic check if player already in season data
	existingSeasonPlayer, exists := botData.Season["season_players"].(map[string]interface{})[player.ID]

	//If exists = false, then there is something here. They dont have player data in season.json but are holding the battler role.
	if !exists {
		replyEphemeral(s, i, fmt.Sprintf("No seasonal player data found for <@%v>. Contact the bot administrator.", player.ID))
		botData.Mutex.Unlock()
		return
	}

	//Get player decklist data
	playerDecklistData := existingSeasonPlayer.(map[string]interface{})["decklist"]

	//Normalize the URL formatting
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		url = "https://" + url
	}
	_, err := neturl.ParseRequestURI(url)
	if err != nil {
		replyEphemeral(s, i, fmt.Sprintf("The URL provided is invalid. Please resubmit `/admin player-decklist` with a valid URL.\n%v", url))
		botData.Mutex.Unlock()
		return
	}

	//Assign the playerDecklistData
	playerDecklistData.(map[string]interface{})["url"] = url
	playerDecklistData.(map[string]interface{})["name"] = name
	playerDecklistData.(map[string]interface{})["approved"] = true

	//Save season.json
	err_season := saveSeason()
	//Unlock botdata
	botData.Mutex.Unlock()
	//Print errors AFTER unlock
	if err_season != nil {
		replyEphemeral(s, i, "Failed to save the decklist. Check the bot logs.")
		return
	}

	//Reply with ephemeral reply confirming submission
	replyEphemeral(s, i, fmt.Sprintf("<@%v>'s decklist has been submitted.\n[%v](%v)", player.ID, name, url))
}

// handleAdminPlayerDrop handles /admin player-drop.
// Admin version of drop for selected player
func (b *Bot) handleAdminPlayerDrop(s *discordgo.Session, i *discordgo.InteractionCreate) {

	//Gather info submitted in command
	subOptions := i.ApplicationCommandData().Options[0].Options

	//Player
	player := subOptions[0].UserValue(s)

	//upkeep initializations
	guildMember, _ := s.GuildMember(i.GuildID, player.ID)

	//check if user is currently signed up
	allowedRoles := []string{
		os.Getenv("BATTLER_ID"),
		os.Getenv("JAMMER_ID"),
	}

	// if they dont have the role, reply and return
	if !memberHasRole(guildMember, allowedRoles) {
		replyEphemeral(s, i, fmt.Sprintf("<@%v> is already not an active participant in the current season. Carry on 🍁", player.ID))
		return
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
		if err := s.GuildMemberRoleRemove(i.GuildID, player.ID, r); err != nil {
			log.Printf("Error removing role %v from %v: %v", r, player.ID, err)
		}
		if err := s.GuildMemberRoleAdd(i.GuildID, player.ID, os.Getenv("INACTIVE_ID")); err != nil {
			log.Printf("Error adding inactive role to %v: %v", player.ID, err)
		}

		//Revise the player's data in season.json
		//lock the data and unlock once returned/finished
		botData.Mutex.Lock()
		//change dropped to true and active to false
		playerData := botData.Season["season_players"].(map[string]interface{})[player.ID].(map[string]interface{})
		playerData["dropped"] = true
		playerData["active"] = false
		//save the season
		err := saveSeason()
		botData.Mutex.Unlock()
		if err != nil {
			return
		}

		//Tell the player they have been dropped
		replyEphemeral(s, i, fmt.Sprintf("<@%v> has been dropped as a %v for the current season.", player.ID, roleName))
		//Make drop announcement in organizer channel
		if _, err := s.ChannelMessageSend(
			os.Getenv("ADMIN_CHNL_ID"),
			fmt.Sprintf("<@&%v>\n<@%v> has been admin-dropped as a %v for the current season.", os.Getenv("ORGANIZER_ID"), player.ID, roleName),
		); err != nil {
			log.Printf("Error sending admin-drop announcement to admin channel: %v", err)
		}
		b.updateSignupEmbed(s)
		return
	}
}

// handleAdminPlayerPoints handles /admin player-points.
// Manually modifies points of a specified player
func (b *Bot) handleAdminPlayerPoints(s *discordgo.Session, i *discordgo.InteractionCreate) {

	//Gather info submitted in command
	subOptions := i.ApplicationCommandData().Options[0].Options

	//Player
	player := subOptions[0].UserValue(s)

	//Points
	newPoints := float64(subOptions[1].IntValue())

	//Action
	action := subOptions[2].StringValue()

	//Get Player data
	botData.Mutex.Lock()

	seasonPlayers := botData.Season["season_players"].(map[string]interface{})

	//Logic check if player already in season data
	existingSeasonPlayer, exists := seasonPlayers[player.ID]
	if !exists {
		//player does not exist in seasonal data.
		replyEphemeral(s, i, fmt.Sprintf("No seasonal player data found for <@%v>", player.ID))
		botData.Mutex.Unlock()
		return
	}

	playerSeasonData := existingSeasonPlayer.(map[string]interface{})
	playerSeasonStandings := playerSeasonData["standings"].(map[string]interface{})

	//Adjust points
	originalPoints := playerSeasonStandings["points"].(float64)
	adjustedPoints := float64(0)
	switch action {
	case "add": // add submitted points
		adjustedPoints = originalPoints + newPoints
		playerSeasonStandings["points"] = adjustedPoints
	case "subtract": // subtract submitted points
		adjustedPoints = originalPoints - newPoints
		//correct for negative points
		if adjustedPoints < 0 {
			adjustedPoints = 0
		}
		playerSeasonStandings["points"] = adjustedPoints
	case "set": // set points to submitted value
		adjustedPoints = newPoints
		//correct for negative points
		if adjustedPoints < 0 {
			adjustedPoints = 0
		}
		playerSeasonStandings["points"] = adjustedPoints
	}

	//save the season
	err := saveSeason()
	botData.Mutex.Unlock()
	if err != nil {
		return
	}

	//Reply to admin
	replyEphemeral(s, i, fmt.Sprintf("<@%v> has had their league points adjusted to `%v` from `%v`.\nA message will be posted in <#%s>", player.ID, adjustedPoints, originalPoints, os.Getenv("ADMIN_CHNL_ID")))

	//Make post in admin channel
	if _, err := s.ChannelMessageSend(
		os.Getenv("ADMIN_CHNL_ID"),
		fmt.Sprintf("<@&%v>\n<@%v> points adjusted by <@%v>:\n   *`%v` -> `%v` (%v %v)*",
			os.Getenv("ORGANIZER_ID"),
			player.ID,
			i.Member.User.ID,
			originalPoints,
			adjustedPoints,
			action,
			newPoints),
	); err != nil {
		log.Printf("Error sending points adjustment notice to admin channel: %v", err)
	}
}

// handleAdminPlayerInfo handles /admin player-info.
// Generates player info for a specified player
func (b *Bot) handleAdminPlayerInfo(s *discordgo.Session, i *discordgo.InteractionCreate) {

	//Gather info submitted in command
	subOptions := i.ApplicationCommandData().Options[0].Options

	//Player
	player := subOptions[0].UserValue(s)

	//Get Player data
	botData.Mutex.Lock()

	seasonPlayers := botData.Season["season_players"].(map[string]interface{})
	histPlayers := botData.Players["players"].(map[string]interface{})

	//Logic check if player already in season data
	existingSeasonPlayer, exists_season := seasonPlayers[player.ID]

	//Construct season part of msg
	seasonMsg := fmt.Sprintf("No seasonal data found for <@%v>", player.ID)
	//If player exists revise seasonMsg to include data
	if exists_season {
		playerSeasonData := existingSeasonPlayer.(map[string]interface{})
		playerStandings := playerSeasonData["standings"].(map[string]interface{})

		//Seasonal Data
		role := playerSeasonData["role"]
		//decklist logic. Only get decklist for battlers
		decklistMsg := "N/A"
		if role == "battler" {
			decklist_url := playerSeasonData["decklist"].(map[string]interface{})["url"].(string)
			decklist_name := playerSeasonData["decklist"].(map[string]interface{})["name"].(string)
			decklistMsg = fmt.Sprintf("[%s](%s)", decklist_name, decklist_url)
		}

		points := playerStandings["points"]
		mWins := playerStandings["wins"]
		mLosses := playerStandings["losses"]
		gWins := playerStandings["game_wins"]
		gLosses := playerStandings["game_losses"]

		active := playerSeasonData["active"].(bool)
		dropped := playerSeasonData["dropped"].(bool)
		received_bye := playerSeasonData["received_bye"].(bool)

		//Construct a list of opponents for message that links
		opponents := playerSeasonData["opponents"].([]interface{})
		var oppMentions []string
		for _, opp := range opponents {
			oppMentions = append(oppMentions, fmt.Sprintf("<@%s>", opp.(string)))
		}
		opponentsMsg := strings.Join(oppMentions, ", ")

		//Construct season data formatted string
		seasonMsg = fmt.Sprintf("Role: %v | Decklist: %v\nPoints: %v | Record: %v-%v (Games: %v-%v)\nActive: %v | Dropped: %v | Bye?: %v\nOpponents: %v",
			role, decklistMsg,
			points, mWins, mLosses, gWins, gLosses,
			active, dropped, received_bye,
			opponentsMsg)
	}

	//Logic check if player already in season data
	existingHistoricalPlayer, exists_hist := histPlayers[player.ID]

	//Construct season part of msg
	histMsg := fmt.Sprintf("No historical data found for <@%v>", player.ID)
	//If player exists revise histMsg to include data
	if exists_hist {
		playerHistData := existingHistoricalPlayer.(map[string]interface{})
		playerHistRecord := playerHistData["historical_record"].(map[string]interface{})

		//Hist Data
		mWinsHist := playerHistRecord["wins"]
		mLossesHist := playerHistRecord["losses"]
		gWinsHist := playerHistRecord["game_wins"]
		gLossesHist := playerHistRecord["game_losses"]

		//Construct a list of seasons played
		playedSeasons := playerHistData["seasons_played"].([]interface{})
		var seasonsStrings []string
		for _, seas := range playedSeasons {
			seasonsStrings = append(seasonsStrings, fmt.Sprintf("S%.0f", seas.(float64)))
		}
		playedSeasonsMsg := strings.Join(seasonsStrings, ", ")

		//Construct season data formatted string
		histMsg = fmt.Sprintf("Record: %v-%v (Games: %v-%v)\nSeasons Played: %v\n",
			mWinsHist, mLossesHist, gWinsHist, gLossesHist,
			playedSeasonsMsg)
	}

	//Relock data
	botData.Mutex.Unlock()

	//Construct embed with player data
	embed := &discordgo.MessageEmbed{
		Title:       "PLAYER INFO",
		Description: fmt.Sprintf("Below is a summary of <@%v>'s player data", player.ID),
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "SEASON DATA",
				Value:  seasonMsg,
				Inline: false,
			},
			{
				Name:   "HISTORICAL DATA",
				Value:  histMsg,
				Inline: false,
			},
		},
	}

	//Send ephemeral reply
	if err := s.InteractionRespond(
		i.Interaction,
		&discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{
					embed,
				},
				Flags: discordgo.MessageFlagsEphemeral,
			},
		},
	); err != nil {
		log.Printf("Error sending player info reply: %v", err)
	}
}

// handleAdminMatchEdit handles /admin match-edit.
// Allows revision of a match's data using its matchID.
func (b *Bot) handleAdminMatchEdit(s *discordgo.Session, i *discordgo.InteractionCreate) {
	//collect options data submitted by command
	subOptions := i.ApplicationCommandData().Options[0].Options

	matchID := subOptions[0].StringValue()

	//Fetch match data
	matchesData := botData.Matches["current_season"].(map[string]interface{})["matches"].(map[string]interface{})
	matchData, exists := matchesData[matchID].(map[string]interface{})

	if !exists {
		//Match does not exist in database
		replyEphemeral(s, i, fmt.Sprintf("The matchID you submitted was not found: `%v`", matchID))
		return
	}

	if matchData["status"] == "logged" {
		//Match already logged and cant be edited anymore
		replyEphemeral(s, i, fmt.Sprintf("The round for the matchID you submitted has already been completed and the match was logged: `%v`\n\nTo revise the match data, please contact the bot organizer.", matchID))
		return
	}

	if matchData["status"] == "voided" {
		//Match already voided
		replyEphemeral(s, i, fmt.Sprintf("The matchID you submitted has already been voided: `%v`", matchID))
		return
	}

	//Current match data
	currentWinner := matchData["winner"].(string)
	currentLoser := matchData["loser"].(string)
	currentResult := matchData["result"].(string)
	currentBounty := matchData["bounty"].(bool)
	msgID := matchData["msg_id"].(string)

	//Gather input data, using current value if not provided
	winnerRev := currentWinner
	loserRev := currentLoser
	resultRev := currentResult
	bountyRev := currentBounty
	//Booleans are weird so have to do this way. Pointers?
	var bounty *bool

	for _, opt := range subOptions {
		switch opt.Name {
		case "winner":
			winnerRev = opt.UserValue(s).ID
		case "loser":
			loserRev = opt.UserValue(s).ID
		case "result":
			resultRev = opt.StringValue()
		case "bounty":
			b := opt.BoolValue()
			bounty = &b
		}
	}

	if bounty != nil {
		bountyRev = *bounty
	}

	//check if match details changed at all
	if winnerRev == currentWinner && loserRev == currentLoser &&
		resultRev == currentResult && bountyRev == currentBounty {
		replyEphemeral(s, i, fmt.Sprintf("The match details submitted matches the log for `%v`.\nEither the correction was already made, or review your submission and resubmit.", matchID))
		return
	}

	//check if winner == loser
	if winnerRev == loserRev {
		replyEphemeral(s, i, fmt.Sprintf("The winner and loser cannot match. Please resubmit.\nMatch ID: `%v`.", matchID))
		return
	}

	//if winnerRev == loserRev, either...
	//new winner = old loser, meaning that new loser = old winner
	if winnerRev == loserRev && winnerRev == currentLoser {
		loserRev = currentWinner
	}
	//new loser = old winner, meaning that new winner = old loser
	if winnerRev == loserRev && loserRev == currentWinner {
		winnerRev = currentLoser
	}

	//lock bot data
	botData.Mutex.Lock()

	//reassign values in matchesData
	matchData["winner"] = winnerRev
	matchData["loser"] = loserRev
	matchData["result"] = resultRev
	matchData["bounty"] = bountyRev
	matchData["status"] = "edited"

	//Save matches
	err := saveMatches()
	botData.Mutex.Unlock()
	if err != nil {
		return
	}

	//edit original message
	messageLink := fmt.Sprintf(
		"https://discord.com/channels/%s/%s/%s",
		i.GuildID,
		os.Getenv("BOUNTY_CHNL_ID"),
		msgID,
	)

	//reconstruct embed
	embed := &discordgo.MessageEmbed{
		Title: "Match Result Recorded (⚠️Edited)",
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   resultRev,
				Value:  fmt.Sprintf("<@%v> WON vs <@%v>", winnerRev, loserRev),
				Inline: true,
			},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("Bounty: %v | MatchID: %v", bountyRev, matchID),
		},
		Color: 0xD80621, // Canadian Flag Red 🍁
	}

	//Edit message
	_, err_edit := s.ChannelMessageEditComplex(
		&discordgo.MessageEdit{
			ID:      msgID,
			Channel: os.Getenv("BOUNTY_CHNL_ID"),
			Embeds:  &[]*discordgo.MessageEmbed{embed},
		},
	)

	if err_edit != nil {
		log.Printf("Error editing match message: %v", err_edit)
		return
	}

	//reply to the user
	replyEphemeral(s, i, fmt.Sprintf("Match (ID:`%v`) Edited.\nWinner: <@%v> | Loser: <@%v> | Result: %v | Bounty: %v\nOriginal message edited: %s", matchID, winnerRev, loserRev, resultRev, bountyRev, messageLink))
}

// handleAdminMatchDelete handles /admin match-delete.
// Removes a match from the matches data using its matchID.
func (b *Bot) handleAdminMatchDelete(s *discordgo.Session, i *discordgo.InteractionCreate) {
	//collect options data submitted by command
	subOptions := i.ApplicationCommandData().Options[0].Options

	matchID := subOptions[0].StringValue()

	//Fetch match data
	matchesData := botData.Matches["current_season"].(map[string]interface{})["matches"].(map[string]interface{})
	matchData, exists := matchesData[matchID].(map[string]interface{})

	if !exists {
		//Match does not exist in database
		replyEphemeral(s, i, fmt.Sprintf("The matchID you submitted was not found: `%v`", matchID))
		return
	}

	if matchData["status"] == "logged" {
		//Match already logged and cant be edited anymore
		replyEphemeral(s, i, fmt.Sprintf("The round for the matchID you submitted has already been completed and the match was logged: `%v`\n\nTo delete the match data, please contact the bot organizer.", matchID))
		return
	}

	//lock bot data
	botData.Mutex.Lock()

	//change match status to voided
	matchData["status"] = "voided"

	//Save matches
	err := saveMatches()
	botData.Mutex.Unlock()
	if err != nil {
		return
	}

	//Edit original posting
	msgID := matchData["msg_id"].(string)
	messageLink := fmt.Sprintf(
		"https://discord.com/channels/%s/%s/%s",
		i.GuildID,
		os.Getenv("BOUNTY_CHNL_ID"),
		msgID,
	)

	//Construct new embed
	embed := &discordgo.MessageEmbed{
		Title:       "⛔ Match Voided ⛔",
		Description: "This match has been removed",
		Color:       0xD80621, // Canadian Flag Red 🍁,
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("MatchID: %v", matchID),
		},
	}

	//Edit message
	_, err_edit := s.ChannelMessageEditComplex(
		&discordgo.MessageEdit{
			ID:      msgID,
			Channel: os.Getenv("BOUNTY_CHNL_ID"),
			Embeds:  &[]*discordgo.MessageEmbed{embed},
		},
	)

	if err_edit != nil {
		log.Printf("Error editing match message: %v", err_edit)
		return
	}

	//Reply with ephemeral msg
	replyEphemeral(s, i, fmt.Sprintf("Match `%v` has been voided\nOriginal Post Edited:%s", matchID, messageLink))
}
