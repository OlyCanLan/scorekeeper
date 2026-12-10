package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/bwmarrin/discordgo"
)

// handleResult handles the /result slash command.
func (b *Bot) handleResult(s *discordgo.Session, i *discordgo.InteractionCreate) {

	//check if user is allowed to complete command
	allowedRoles := []string{
		os.Getenv("BATTLER_ID"),
		os.Getenv("JAMMER_ID"),
	}

	if !memberHasRole(i.Member, allowedRoles) {
		replyEphemeral(s, i, "Only active league members can execute this command. Please contact a league organizer if you are missing the correct role.")
		return
	}

	//gathers the options
	options := i.ApplicationCommandData().Options

	//establish the variables from the command
	var winner *discordgo.User
	var loser *discordgo.User
	var result string
	var bounty bool

	for _, opt := range options {
		switch opt.Name {
		case "winner":
			winner = opt.UserValue(s)
		case "loser":
			loser = opt.UserValue(s)
		case "result":
			result = string(opt.StringValue())
		case "bounty":
			bounty = opt.BoolValue()
		}
	}

	matchResultReport := MatchResult{
		Winner: winner.ID,
		Loser:  loser.ID,
		Result: result,
		Bounty: bounty,
	}

	//Mutex lock the botData to protect from multiple commands mess
	botData.Mutex.Lock()

	//Get season number & make prefix
	metaSeason := botData.Metadata["current_season"].(map[string]interface{})
	currentSeason := int(metaSeason["season"].(float64))
	seasonPrefix := fmt.Sprintf("S%02d", currentSeason)

	//Read current season matches & metadata
	currentSeasonMatches := botData.Matches["current_season"].(map[string]interface{})["matches"].(map[string]interface{})
	currentSeasonMetadata := botData.Matches["current_season"].(map[string]interface{})["metadata"].(map[string]interface{})

	//Read current round data
	currentRoundStr := fmt.Sprintf("%v", metaSeason["current_round"].(float64))
	roundData := botData.Season["rounds"].(map[string]interface{})[currentRoundStr].(map[string]interface{})

	//Logic Check - If round is not "active" then result cannot be submitted
	if roundData["status"].(string) != "active" {
		replyEphemeral(s, i, "There is no currently active round. Please contact a league organizer, or report your match once the next round begins.")
		botData.Mutex.Unlock()
		return
	}

	//Logic check - IF BOUNTY, check if bounty exists for this pairing, and if it was previously reported
	if matchResultReport.Bounty {

		//Get pairings data
		currentPairings := roundData["pairings"].([]interface{})
		bountyFound := false

		//Look through pairings (bounties) for duo that matches our winner/loser
		for _, pairing := range currentPairings {
			p := pairing.(map[string]interface{})

			// if bye, skip (also should be the last)
			if p["bye"].(bool) {
				continue
			}

			p1 := p["player1"].(string)
			p2 := p["player2"].(string)

			if (matchResultReport.Winner == p1 && matchResultReport.Loser == p2) ||
				(matchResultReport.Winner == p2 && matchResultReport.Loser == p1) {
				bountyFound = true
				break
			}
		}
		//If bountyFound = false still,
		if !bountyFound {
			replyEphemeral(s, i, fmt.Sprintf("No bounty match-up found for <@%v> and <@%v>. Match not logged\n\nIf non-bounty, please resubmit `/result` as with bounty as False.",
				matchResultReport.Winner, matchResultReport.Loser))
			botData.Mutex.Unlock()
			return
		}

		//Check active matches (non completed or voided) for already reported bounty with this pairing
		activeMatches := filterActiveMatches(currentSeasonMatches)

		bountyReported := false
		bountyMatchID := ""
		bountyMsgID := ""

		//Loop through active matches (small number)
		for matchID, match := range activeMatches {
			matchData := match.(map[string]interface{})

			//If not bounty -> skip
			if !matchData["bounty"].(bool) {
				continue
			}

			pWin := matchData["winner"].(string)
			pLose := matchData["loser"].(string)

			//If reported match players match submitted players, set true and gather info
			if (matchResultReport.Winner == pWin && matchResultReport.Loser == pLose) ||
				(matchResultReport.Winner == pLose && matchResultReport.Loser == pWin) {
				bountyReported = true
				bountyMatchID = matchID
				bountyMsgID = matchData["msg_id"].(string)
				break
			}
		}

		//If bounty reported is found, reply ephemerally and link to previous report
		if bountyReported {
			msgURL := fmt.Sprintf(
				"https://discord.com/channels/%s/%s/%s",
				i.GuildID,
				os.Getenv("BOUNTY_CHNL_ID"),
				bountyMsgID,
			)
			replyEphemeral(s, i, fmt.Sprintf("A bounty match was already submitted for this pairing: `%v`\n ➡️%s", bountyMatchID, msgURL))
			botData.Mutex.Unlock()
			return
		}
	}

	//construct the next match id of form S06-001
	nextMatchId := currentSeasonMetadata["next_match_id"].(float64)
	newMatchId := fmt.Sprintf("%s-%03d",
		seasonPrefix,
		int(nextMatchId),
	)

	//add the new match result to the json data
	currentSeasonMatches[newMatchId] = map[string]interface{}{
		"winner": matchResultReport.Winner,
		"loser":  matchResultReport.Loser,
		"result": matchResultReport.Result,
		"bounty": matchResultReport.Bounty,
		"msg_id": "",
		"status": "active",
	}

	//increment next_match_id
	currentSeasonMetadata["next_match_id"] = nextMatchId + 1

	//Update the last update time
	botData.Matches["metadata"].(map[string]interface{})["last_updated"] =
		time.Now().UTC().Format(time.RFC3339)

	//Save matches.json
	err := saveMatches()
	if err != nil {
		//Unlocks before kicking out due to error
		botData.Mutex.Unlock()
		log.Printf("Error saving matches.json: %v", err)

		//ephemeral reply stating there was an error
		replyEphemeral(s, i, "Failed to record match result.")
		return
	}

	//Unlock the botData
	botData.Mutex.Unlock()

	//construct the embedded message from the match result.
	embed := &discordgo.MessageEmbed{
		Title: "Match Result Recorded",
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   matchResultReport.Result,
				Value:  fmt.Sprintf("<@%v> WON vs <@%v>", matchResultReport.Winner, matchResultReport.Loser),
				Inline: true,
			},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("Bounty: %v | MatchID: %v", matchResultReport.Bounty, newMatchId),
		},
		Color: 0xD80621, // Canadian Flag Red 🍁
	}

	//Send message in Bounty Board channel
	msg, errAnnounce := s.ChannelMessageSendEmbed(
		os.Getenv("BOUNTY_CHNL_ID"),
		embed,
	)
	if errAnnounce != nil {
		log.Printf("Error making match announcement: %v\n", errAnnounce)
		replyEphemeral(s, i, "Match recorded successfully, but announcement failed.")
		return
	}

	//Edit bot data again to add msgID
	botData.Mutex.Lock()

	currentSeasonMatches[newMatchId].(map[string]interface{})["msg_id"] = msg.ID

	err = saveMatches()
	botData.Mutex.Unlock()
	if err != nil {
		log.Printf("Error saving message ID to json: %v", err)
		return
	}

	//Construct link to message for reply
	msgURL := fmt.Sprintf(
		"https://discord.com/channels/%s/%s/%s",
		i.GuildID,
		msg.ChannelID,
		msg.ID,
	)
	replyEphemeral(s, i, fmt.Sprintf("Match Recorded Successfully.\n%s", msgURL))
}
