package main

import (
	"fmt"
	"log"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// handleRound handles the /round slash command and its subcommands.
func (b *Bot) handleRound(s Discord, i *discordgo.InteractionCreate) {
	sub := i.ApplicationCommandData().Options[0].Name

	//role check here for ADMINS only
	allowedRoles := []string{
		b.cfg.OrganizerRoleID,
	}

	if !memberHasRole(i.Member, allowedRoles) {
		replyEphemeral(s, i, "Only admins/organizers may complete this command. Carry on 🍁!")
		return
	}

	switch sub {
	case "new":
		b.handleRoundNew(s, i)

	case "post":
		b.handleRoundPost(s, i)

	case "close":
		b.handleRoundClose(s, i)

	case "check":
		b.handleRoundCheck(s, i)

	}
}

// handleRoundNew handles /round new.
func (b *Bot) handleRoundNew(s Discord, i *discordgo.InteractionCreate) {

	//Generate pairings using current standings. Assign matchups. Assign byes. Constructs round structure to seasons.json

	//Initialize a roundplayers list of RoundPlayer structs
	var roundPlayers []RoundPlayer
	playerMap := make(map[string]RoundPlayer)

	//Lock bot data
	botData.Mutex.Lock()

	//Read in the season metadata to confirm we need another round
	seasonMeta := botData.Metadata["current_season"].(map[string]interface{})
	currentRound := seasonMeta["current_round"].(float64)

	if currentRound == seasonMeta["total_rounds"] { //No need to make a new round if we are already on final round
		replyEphemeral(s, i, "The bot's records show that an additional round is not needed. Carry on 🍁!")
		botData.Mutex.Unlock()
		return
	}

	//Read in the round data to confirm previous round was completed (only if not first round)
	if currentRound > 0 {
		roundData := botData.Season["rounds"].(map[string]interface{})[fmt.Sprintf("%v", currentRound)].(map[string]interface{})
		roundStatus := roundData["status"].(string)

		if roundStatus != "completed" { // Cannot generate a new round without completing the previous round
			replyEphemeral(s, i, fmt.Sprintf("Round %v has not been completed in the bot's data.\nPlease use `/round close` to finalize the previous round.", currentRound))
			botData.Mutex.Unlock()
			return
		}
	}
	//Read in the active season players and their current tournament wins
	seasonPlayers := botData.Season["season_players"].(map[string]interface{})

	for playerID, player := range seasonPlayers { // for loop across season players
		playerData := player.(map[string]interface{})

		active := playerData["active"].(bool)
		if !active { //if active == FALSE skip player
			continue
		}

		role := playerData["role"].(string)
		if role == "jammer" { //if JAMMER skip player
			continue
		}

		//Parse previous pairings into a string list
		pairingsRaw := playerData["pairings"].([]interface{})
		pairings := make([]string, 0, len(pairingsRaw))
		for _, opp := range pairingsRaw {
			pairings = append(pairings, opp.(string))
		}

		//Add player to roundPlayers list
		roundPlayers = append(roundPlayers, RoundPlayer{
			ID:          playerID,
			Wins:        int(playerData["standings"].(map[string]interface{})["wins"].(float64)),
			Losses:      int(playerData["standings"].(map[string]interface{})["losses"].(float64)),
			Pairings:    pairings,
			ReceivedBye: playerData["received_bye"].(bool),
		})
	}

	//Log print check
	log.Printf("Active Players Found: %d", len(roundPlayers))

	//Sort roundPlayers by wins
	sort.Slice(roundPlayers, func(i, j int) bool {
		return roundPlayers[i].Wins > roundPlayers[j].Wins
	})

	//Lone undefeated player check
	//ASSUMES: more than 1 active player, and SOMEONE is undefeated. These both must be true for our league.
	if roundPlayers[1].Losses > 0 {
		replyEphemeral(s, i, fmt.Sprintf("The tournament is over! <@%s> is the sole undefeated player. No need to generate a new round", roundPlayers[0].ID))
		botData.Mutex.Unlock()
		return
	}

	//Populate the playerMap of roundPlayers for quick lookup
	for _, p := range roundPlayers {
		playerMap[p.ID] = p
	}

	//Create the set of pairings
	var roundPairings []RoundPairing
	valid := false
	tries := 0

CreatePairings:
	for !valid {
		//Reset pairings
		roundPairings = nil
		valid = true
		tries++
		log.Printf("Pairing attempt %d started", tries)
		//If at 10 tries, just kick out and notify admin (see below)
		if tries > 50 {
			valid = false
			break CreatePairings
		}

		//Randomize each bracket of wins before assigning pairings
		for start := 0; start < len(roundPlayers); {
			end := start + 1

			//Increment end if still in matching win bracket
			for end < len(roundPlayers) && roundPlayers[end].Wins == roundPlayers[start].Wins {
				end++
			}

			//Once we have a slice with matching wins, shuffle them
			rand.Shuffle(end-start, func(i, j int) {
				roundPlayers[start+i], roundPlayers[start+j] =
					roundPlayers[start+j], roundPlayers[start+i]
			})

			start = end //start the next win bracket where the last left off
		}

		//Assign pairings by table
		table := 1
		for i := 0; i < len(roundPlayers); i += 2 {

			//Iterated table number and player
			pairing := RoundPairing{
				Table:   table,
				Player1: roundPlayers[i].ID,
			}

			if i+1 < len(roundPlayers) {
				pairing.Player2 = roundPlayers[i+1].ID
				pairing.Bye = false
			} else {
				pairing.Player2 = ""
				pairing.Bye = true
			}

			//Create standard everything else
			pairing.Reported = false
			pairing.MatchID = ""
			pairing.Result = ""
			pairing.Winner = ""

			roundPairings = append(roundPairings, pairing)

			table++
		}

		//Check if its valid
	CheckPairings:
		for _, table := range roundPairings {

			p1Id := table.Player1
			p2Id := table.Player2

			//Get player 1's round data
			p1 := playerMap[p1Id]

			if table.Bye { //table bye -> check if player1 previously had the bye
				if p1.ReceivedBye {
					valid = false
					log.Printf("Pairing attempt %d failed: Bad BYE", tries)
					break CheckPairings
				}
			} else {
				//get player 1's previous pairings
				for _, pairID := range p1.Pairings {
					if pairID == p2Id {
						valid = false
						log.Printf("Pairing attempt %d failed: Already matched, p1: %v, p2: %v", tries, p1Id, p2Id)
						break CheckPairings
					}
				}
			}
		}
	}

	log.Printf("Validity: %v", valid)
	if !valid {
		//Unable to generate pairings after 10 tries.... notify admin
		replyEphemeral(s, i, "Round pairing generation failed after 50 attempts.\n\nPlease contact the bot manager and review the seasonal player data.")
		botData.Mutex.Unlock()
		return
	}

	//Valid pairing found. Proceed with posting/notifying admin

	//Save as "pending" round for review

	roundsData := botData.Season["rounds"].(map[string]interface{}) // Pull rounds data

	// apply pairings to "pending"
	roundsData["pending"] = map[string]interface{}{
		"pairings": roundPairings,
		"status":   "pending",
	}

	err_save := saveSeason()
	botData.Mutex.Unlock()
	if err_save != nil {
		log.Printf("Error saving pairing to json: %v", err_save)
		return
	}

	//Reply to admin with pairings & data

	//Construct embed
	//Create "fields" for each pairing
	var fields []*discordgo.MessageEmbedField
	for _, pairing := range roundPairings {
		var value string

		if pairing.Bye {
			value = fmt.Sprintf("BYE: <@%s> (%v-%v)", pairing.Player1, playerMap[pairing.Player1].Wins, playerMap[pairing.Player1].Losses)
		} else {
			value = fmt.Sprintf("<@%s> (%v-%v) vs <@%s> (%v-%v)",
				pairing.Player1, playerMap[pairing.Player1].Wins, playerMap[pairing.Player1].Losses,
				pairing.Player2, playerMap[pairing.Player2].Wins, playerMap[pairing.Player2].Losses)
		}

		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   fmt.Sprintf("Match %d", pairing.Table),
			Value:  value,
			Inline: false,
		})
	}

	//build embed
	embed := &discordgo.MessageEmbed{
		Title:  "Round Pairings",
		Fields: fields,
	}

	//send ephemeral reply
	if err := s.InteractionRespond(
		i.Interaction,
		&discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Please review these round pairings and use `/round post` to post the round announcement",
				Embeds: []*discordgo.MessageEmbed{
					embed,
				},
				Flags: discordgo.MessageFlagsEphemeral,
			},
		},
	); err != nil {
		log.Printf("Error sending round pairings review reply: %v", err)
	}
}

// handleRoundPost handles /round post.
func (b *Bot) handleRoundPost(s Discord, i *discordgo.InteractionCreate) {

	//Post in weekly-matches the current round structure

	//retrieve the "pending" round
	botData.Mutex.Lock()

	//Re-load the data to ensure typing works (from /round new)
	err_load := loadSeason()
	if err_load != nil {
		log.Println("Error loading season data during round post")
		botData.Mutex.Unlock()
		return
	}

	roundsData := botData.Season["rounds"].(map[string]interface{}) // Pull rounds data
	pendingRound, ok := roundsData["pending"].(map[string]interface{})

	playerData := botData.Season["season_players"].(map[string]interface{}) // Pull player data

	if !ok || len(pendingRound) == 0 { // no pending round (missing, null or empty): kick back at command user
		replyEphemeral(s, i, "No pending round found to post. Use `/round new` to generate a new league round first.")
		botData.Mutex.Unlock()
		return
	}

	//Get next round value and iterate current_round metadata
	seasonMeta := botData.Metadata["current_season"].(map[string]interface{})
	currentRound := int(seasonMeta["current_round"].(float64))
	currentRound++
	seasonMeta["current_round"] = float64(currentRound)

	//Move pending round over to the next numbered round
	currentRoundStr := fmt.Sprintf("%d", currentRound)
	roundsData[currentRoundStr] = pendingRound
	roundsData[currentRoundStr].(map[string]interface{})["status"] = "active"

	//Construct embed for posting & finalize pairings
	newPairings := pendingRound["pairings"].([]interface{})

	var fields []*discordgo.MessageEmbedField
	for _, pairing := range newPairings {
		var value string
		p := pairing.(map[string]interface{})
		p1 := p["player1"].(string)
		p1Data := playerData[p1].(map[string]interface{})
		p1Pairings := p1Data["pairings"].([]interface{})
		p1W := p1Data["standings"].(map[string]interface{})["wins"].(float64)
		p1L := p1Data["standings"].(map[string]interface{})["losses"].(float64)
		bye := p["bye"].(bool)
		table := p["table"].(float64)

		if bye {
			//Assign received bye as true
			p1Data["received_bye"] = true
			value = fmt.Sprintf("BYE: <@%s> (%d-%d)", p1, int(p1W), int(p1L))
		} else {
			p2 := p["player2"].(string)
			p2Data := playerData[p2].(map[string]interface{})
			p2Pairings := p2Data["pairings"].([]interface{})
			p2W := p2Data["standings"].(map[string]interface{})["wins"].(float64)
			p2L := p2Data["standings"].(map[string]interface{})["losses"].(float64)

			//Finalize eachother's pairings
			p1Data["pairings"] = append(p1Pairings, p2)
			p2Data["pairings"] = append(p2Pairings, p1)

			value = fmt.Sprintf("<@%s> (%d-%d) vs <@%s> (%d-%d)",
				p1, int(p1W), int(p1L),
				p2, int(p2W), int(p2L))
		}

		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   fmt.Sprintf("⚔️ Match %d", int(table)),
			Value:  value,
			Inline: false,
		})
	}

	//Add a list of available jammers to the bottom of the embed
	var jammers []string
	for id, player := range playerData {
		p := player.(map[string]interface{})
		if p["role"].(string) != "jammer" {
			continue
		}
		if active, _ := p["active"].(bool); !active {
			continue
		}
		jammers = append(jammers, fmt.Sprintf("<@%s>", id))
	}
	if len(jammers) > 0 {
		sort.Strings(jammers) //map iteration is random, so sort for a stable order
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "👊 Available Jammers",
			Value:  strings.Join(jammers, ", "),
			Inline: false,
		})
	}

	//Clear pending round
	roundsData["pending"] = nil

	//current_round (metadata.json) and the round itself (season.json) change
	//together, so save them as one unit
	err_save := saveFiles(seasonFile, metadataFile)
	botData.Mutex.Unlock()
	if err_save != nil {
		log.Printf("Error saving round to json: %v", err_save)
		return
	}

	twoWeeks := time.Now().In(time.FixedZone("PST", -8*60*60)).AddDate(0, 0, 14).Format("01/02/06")

	//build embed
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🍁 Round %d Pairings | Closing: %v 🍁", currentRound, twoWeeks),
		Description: "Report your matches using `/result` in any chat channel. Good luck!",
		Fields:      fields,
	}

	//Make announcement
	_, err_announce := s.ChannelMessageSendComplex(
		b.cfg.MatchesChannelID,

		&discordgo.MessageSend{
			Content: fmt.Sprintf("<@&%v> <@&%v>", b.cfg.BattlerRoleID, b.cfg.JammerRoleID),

			Embeds: []*discordgo.MessageEmbed{
				embed,
			},

			AllowedMentions: &discordgo.MessageAllowedMentions{
				Parse: []discordgo.AllowedMentionType{
					discordgo.AllowedMentionTypeRoles,
				},
			},
		},
	)

	if err_announce != nil {
		log.Printf("Error making Round Announcement: %v\n", err_announce)
		return
	}

	//send ephemeral reply
	replyEphemeral(s, i, fmt.Sprintf("Round %d activated. An announcement has been made in <#%v>.\n\nOnce the round is complete you can use `/round close` to close out the round.",
		currentRound, b.cfg.MatchesChannelID))
}

// handleRoundClose handles /round close.
func (b *Bot) handleRoundClose(s Discord, i *discordgo.InteractionCreate) {
	//ENDs the round.
	//Requirements: ALL bounty matches be reported. Kicks out early if its false.

	//Loop through matches data, grabbing all who are not "logged" or "voided"

	//Gather data
	botData.Mutex.Lock()

	//Get active matches
	matchesData := botData.Matches["current_season"].(map[string]interface{})["matches"].(map[string]interface{})
	activeMatches := filterActiveMatches(matchesData)

	//Get round data
	currentRoundStr := fmt.Sprintf("%v", botData.Metadata["current_season"].(map[string]interface{})["current_round"].(float64))
	roundData := botData.Season["rounds"].(map[string]interface{})[currentRoundStr].(map[string]interface{})
	pairingsData := roundData["pairings"].([]interface{})
	roundStatus := roundData["status"].(string)

	//Logic Checks
	//If round is not active, kick out
	if roundStatus != "active" {
		replyEphemeral(s, i, fmt.Sprintf("Current round (%s) is not currently active. Status:%s\n\nIf the round is completed, you can use `/round new` to generate a new round.", currentRoundStr, roundStatus))
		botData.Mutex.Unlock()
		return
	}

	//If all bounty matches have not been reported...
	var unreportedBounty []map[string]string

	for _, pairing := range pairingsData {
		p := pairing.(map[string]interface{})

		if p["bye"].(bool) {
			continue
		}

		p1 := p["player1"].(string)
		p2 := p["player2"].(string)

		reported := false
		for matchID, match := range activeMatches {
			matchData := match.(map[string]interface{})

			pWin := matchData["winner"].(string)
			pLose := matchData["loser"].(string)

			if (pWin == p1 && pLose == p2) || (pWin == p2 && pLose == p1) {
				reported = true
				p["match_id"] = matchID
				p["winner"] = pWin
				p["result"] = matchData["result"].(string)
				p["reported"] = true
				break
			}
		}

		//If unreported, append to unreported bounty list
		if !reported {
			unreportedBounty = append(unreportedBounty, map[string]string{
				"table": fmt.Sprintf("%d", int(p["table"].(float64))),
				"p1":    p1,
				"p2":    p2,
			})
		}
	}

	//If any bounties are unreported, reply with those bounties
	if len(unreportedBounty) != 0 {
		var fields []*discordgo.MessageEmbedField

		for _, pairing := range unreportedBounty {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:  fmt.Sprintf("Match %s", pairing["table"]),
				Value: fmt.Sprintf("<@%s> vs <@%s>", pairing["p1"], pairing["p2"]),
			})
		}

		embed := &discordgo.MessageEmbed{
			Title:  "Unreported Bounties",
			Fields: fields,
		}

		if err := s.InteractionRespond(
			i.Interaction,
			&discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content: fmt.Sprintf("Round close failed due to the below %d unreported bounty matches.\nIf you would like to post a reminder in <#%s>, press the `Post Reminder` button on this message", len(unreportedBounty), b.cfg.MatchesChannelID),
					Embeds: []*discordgo.MessageEmbed{
						embed,
					},
					Components: []discordgo.MessageComponent{
						discordgo.ActionsRow{
							Components: []discordgo.MessageComponent{
								discordgo.Button{
									Label:    "Post Reminder",
									Style:    discordgo.PrimaryButton,
									CustomID: "post_reminder",
								},
							},
						},
					},
					Flags: discordgo.MessageFlagsEphemeral,
				},
			},
		); err != nil {
			log.Printf("Error sending round close failure reply: %v", err)
		}
		botData.Mutex.Unlock()
		return
	}

	//Accumulate points via the following
	// BOUNTY match -> Winner +3, Loser +2 (INCLUDES BYE)
	// NON-BOUNTY match -> Winner +1, Loser +0
	// First match against unique OPP -> +3

	//Get seasonal player data
	playersData := botData.Season["season_players"].(map[string]interface{})

	//Iterate through active matches (matches submitted this round that werent voided)
	for _, match := range activeMatches {
		matchData := match.(map[string]interface{})

		wPoints := 0
		lPoints := 0

		//If the match was a bounty, winner gets 3 points, loser gets 1. If not, winner gets 1, loser gets 0
		if matchData["bounty"].(bool) {
			wPoints += 3
			lPoints += 2
		} else {
			wPoints += 1
		}

		//Get player IDs
		wID := matchData["winner"].(string)
		lID := matchData["loser"].(string)

		//Check if players had been opponents previously
		wPlayerData := playersData[wID].(map[string]interface{})
		lPlayerData := playersData[lID].(map[string]interface{})

		//Fetch opponents for both players
		wOpps := wPlayerData["opponents"].([]interface{})
		lOpps := lPlayerData["opponents"].([]interface{})

		//Logic check if they played previously (just checks winner since its symmetrical)
		prevPlayed := false
		for _, opp := range wOpps {
			if opp == lID {
				prevPlayed = true
				break
			}
		}

		//If not played previously, +3 points to each. And add to opp list
		if !prevPlayed {
			wPoints += 3
			lPoints += 3
			wPlayerData["opponents"] = append(wOpps, lID)
			lPlayerData["opponents"] = append(lOpps, wID)
		}

		//Deconstruct "result"
		result := matchData["result"].(string)
		resultSplit := strings.Split(result, "-")
		resultW, _ := strconv.Atoi(resultSplit[0])
		resultL, _ := strconv.Atoi(resultSplit[1])

		//Get seasonal standings data for winner and loser
		wStandings := wPlayerData["standings"].(map[string]interface{})
		lStandings := lPlayerData["standings"].(map[string]interface{})

		//Apply points to winner/loser standings data
		wStandings["points"] = wStandings["points"].(float64) + float64(wPoints)
		lStandings["points"] = lStandings["points"].(float64) + float64(lPoints)

		//Apply win/losses if bounty (for round generation)
		if matchData["bounty"].(bool) {
			wStandings["wins"] = wStandings["wins"].(float64) + float64(1)
			wStandings["game_wins"] = wStandings["game_wins"].(float64) + float64(resultW)
			wStandings["game_losses"] = wStandings["game_losses"].(float64) + float64(resultL)

			lStandings["losses"] = lStandings["losses"].(float64) + float64(1)
			lStandings["game_wins"] = lStandings["game_wins"].(float64) + float64(resultL)
			lStandings["game_losses"] = lStandings["game_losses"].(float64) + float64(resultW)
		} else {
			wStandings["wins_nonbounty"] = wStandings["wins_nonbounty"].(float64) + float64(1)
			wStandings["game_wins_nonbounty"] = wStandings["game_wins_nonbounty"].(float64) + float64(resultW)
			wStandings["game_losses_nonbounty"] = wStandings["game_losses_nonbounty"].(float64) + float64(resultL)

			lStandings["losses_nonbounty"] = lStandings["losses_nonbounty"].(float64) + float64(1)
			lStandings["game_wins_nonbounty"] = lStandings["game_wins_nonbounty"].(float64) + float64(resultL)
			lStandings["game_losses_nonbounty"] = lStandings["game_losses_nonbounty"].(float64) + float64(resultW)
		}

		//Set match as logged
		matchData["status"] = "logged"
	}

	//Give points and round win to bye
	for _, pairing := range pairingsData {
		p := pairing.(map[string]interface{})

		if !p["bye"].(bool) {
			continue
		}

		pID := p["player1"].(string)

		pData := playersData[pID].(map[string]interface{})
		pStandings := pData["standings"].(map[string]interface{})
		pStandings["wins"] = pStandings["wins"].(float64) + float64(1)
		pStandings["points"] = pStandings["points"].(float64) + float64(3)

	}

	//After points are distributed:
	//Set round to completed
	roundData["status"] = "completed"

	//Share new standings
	//Construct Standings Table Embed
	type StandingsEntry struct {
		ID               string
		Role             string
		Wins             int
		Losses           int
		Points           int
		Wins_nonbounty   int
		Losses_nonbounty int
	}

	//Standings -> list of entries
	var standings []StandingsEntry
	var jammers []StandingsEntry

	for playerID, player := range playersData {
		p := player.(map[string]interface{})

		role := p["role"].(string)

		pStandings := p["standings"].(map[string]interface{})

		if role != "battler" { // track jammers separately
			jammers = append(jammers, StandingsEntry{
				ID:               playerID,
				Role:             role,
				Wins:             int(pStandings["wins"].(float64)),
				Losses:           int(pStandings["losses"].(float64)),
				Points:           int(pStandings["points"].(float64)),
				Wins_nonbounty:   int(pStandings["wins_nonbounty"].(float64)),
				Losses_nonbounty: int(pStandings["losses_nonbounty"].(float64)),
			})
			continue
		}

		standings = append(standings, StandingsEntry{
			ID:               playerID,
			Role:             role,
			Wins:             int(pStandings["wins"].(float64)),
			Losses:           int(pStandings["losses"].(float64)),
			Points:           int(pStandings["points"].(float64)),
			Wins_nonbounty:   int(pStandings["wins_nonbounty"].(float64)),
			Losses_nonbounty: int(pStandings["losses_nonbounty"].(float64)),
		})
	}

	//Save bot data
	err_save := saveAllData()
	botData.Mutex.Unlock()
	if err_save != nil {
		log.Println("Error saving bot data during round close:", err_save)
		return
	}

	//Sort standings
	sort.Slice(standings, func(i, j int) bool {
		//First sort by wins
		if standings[i].Wins != standings[j].Wins {
			return standings[i].Wins > standings[j].Wins
		}
		//Then by points
		return standings[i].Points > standings[j].Points
	})

	//Sort Jammers
	sort.Slice(jammers, func(i, j int) bool {
		//Sort by points
		return jammers[i].Wins > jammers[j].Wins
	})

	// Group entries by record
	recordGroups := make(map[string][]StandingsEntry)
	for _, e := range standings {
		record := fmt.Sprintf("%d-%d", e.Wins, e.Losses)
		recordGroups[record] = append(recordGroups[record], e)
	}

	// Build fields in sorted order (entries slice is already sorted)
	seen := make(map[string]bool)
	var standingsFields []*discordgo.MessageEmbedField

	for _, e := range standings {
		record := fmt.Sprintf("%d-%d", e.Wins, e.Losses)
		if seen[record] {
			continue
		}
		seen[record] = true

		// Build the value string for this record group
		var sb strings.Builder
		for _, p := range recordGroups[record] {
			totalWins := p.Wins + p.Wins_nonbounty
			totalLosses := p.Losses + p.Losses_nonbounty
			fmt.Fprintf(&sb, "<@%s> | %d pts | (%v-%v)\n", p.ID, p.Points, totalWins, totalLosses)
		}

		standingsFields = append(standingsFields, &discordgo.MessageEmbedField{
			Name:   record,
			Value:  sb.String(),
			Inline: false,
		})
	}

	//Append jammers to bottom
	if len(jammers) > 0 {
		var jb strings.Builder
		for _, p := range jammers {
			fmt.Fprintf(&jb, "<@%s> | %d pts | (%v-%v)\n", p.ID, p.Points, p.Wins_nonbounty, p.Losses_nonbounty)
		}
		standingsFields = append(standingsFields, &discordgo.MessageEmbedField{
			Name:   "👊 Jammers",
			Value:  jb.String(),
			Inline: false,
		})
	}

	//Construct embed
	standingsEmbed := &discordgo.MessageEmbed{
		Title:  fmt.Sprintf("🍁End of Round %s Standings🍁", currentRoundStr),
		Color:  0xD80621, // Canadian flag red 🍁
		Fields: standingsFields,
	}

	//Post announcement
	_, err_announce := s.ChannelMessageSendComplex(
		b.cfg.SeasonChannelID,

		&discordgo.MessageSend{
			Embeds: []*discordgo.MessageEmbed{
				standingsEmbed,
			},
		},
	)

	if err_announce != nil {
		log.Printf("Error making Standings Announcement: %v\n", err_announce)
	}

	//Make ephemeral reply
	replyEphemeral(s, i, fmt.Sprintf("Round %s closed. A round standings announcement was made in <#%s>.\nTo begin a new round use `/round new`", currentRoundStr, b.cfg.SeasonChannelID))
}

// handleRoundCheck handles /round check.
func (b *Bot) handleRoundCheck(s Discord, i *discordgo.InteractionCreate) {
	//Checks if all bounty matches have been reported. Option to posts a reminder for unreported matches to weekly-matches channel.

	//Gather data
	botData.Mutex.Lock()

	//Get active matches
	matchesData := botData.Matches["current_season"].(map[string]interface{})["matches"].(map[string]interface{})
	activeMatches := filterActiveMatches(matchesData)

	//Get round data
	currentRoundStr := fmt.Sprintf("%v", botData.Metadata["current_season"].(map[string]interface{})["current_round"].(float64))
	roundData := botData.Season["rounds"].(map[string]interface{})[currentRoundStr].(map[string]interface{})
	pairingsData := roundData["pairings"].([]interface{})
	roundStatus := roundData["status"].(string)

	//Unlock data here since we are not writing any data
	botData.Mutex.Unlock()

	//Logic Checks
	//If round is not active, kick out
	if roundStatus != "active" {
		replyEphemeral(s, i, fmt.Sprintf("Current round (%s) is not currently active. Carry on!🍁", currentRoundStr))
		return
	}

	//Check if all bounty matches have been reported.
	var unreportedBounty []map[string]string

	for _, pairing := range pairingsData {
		p := pairing.(map[string]interface{})

		if p["bye"].(bool) {
			continue
		}

		p1 := p["player1"].(string)
		p2 := p["player2"].(string)

		reported := false
		for _, match := range activeMatches {
			matchData := match.(map[string]interface{})

			pWin := matchData["winner"].(string)
			pLose := matchData["loser"].(string)

			if (pWin == p1 && pLose == p2) || (pWin == p2 && pLose == p1) {
				reported = true
				break
			}
		}

		//If unreported, append to unreported bounty list
		if !reported {
			unreportedBounty = append(unreportedBounty, map[string]string{
				"table": fmt.Sprintf("%d", int(p["table"].(float64))),
				"p1":    p1,
				"p2":    p2,
			})
		}
	}

	//If any bounties are unreported, reply with those bounties
	if len(unreportedBounty) != 0 {
		var fields []*discordgo.MessageEmbedField

		for _, pairing := range unreportedBounty {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:  fmt.Sprintf("Match %s", pairing["table"]),
				Value: fmt.Sprintf("<@%s> vs <@%s>", pairing["p1"], pairing["p2"]),
			})
		}

		embed := &discordgo.MessageEmbed{
			Title:  "Unreported Bounties",
			Fields: fields,
		}

		if err := s.InteractionRespond(
			i.Interaction,
			&discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content: fmt.Sprintf("There are %d unreported bounty matches.\nIf you would like to post a reminder in <#%s>, press the `Post Reminder` button on this message", len(unreportedBounty), b.cfg.MatchesChannelID),
					Embeds: []*discordgo.MessageEmbed{
						embed,
					},
					Components: []discordgo.MessageComponent{
						discordgo.ActionsRow{
							Components: []discordgo.MessageComponent{
								discordgo.Button{
									Label:    "Post Reminder",
									Style:    discordgo.PrimaryButton,
									CustomID: "post_reminder",
								},
							},
						},
					},
					Flags: discordgo.MessageFlagsEphemeral,
				},
			},
		); err != nil {
			log.Printf("Error sending round check reply: %v", err)
		}
		return
	}

	//Ephemeral reply if all bounty matches have been reported
	replyEphemeral(s, i, fmt.Sprintf("All bounty matches have been reported for Round %s. You can use `/round close` at any time to complete this round and apply points.", currentRoundStr))
}
