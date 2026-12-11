package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Builds the season-open announcement embed, including a live snapshot of
// who's currently signed up. Used both for the initial post and for every
// later edit when someone signs up or drops.
func buildSignupEmbed(seasonNum float64, startDate time.Time) *discordgo.MessageEmbed {
	botData.Mutex.Lock()
	seasonPlayers := botData.Season["season_players"].(map[string]interface{})

	var battlers, jammers []string
	for id, player := range seasonPlayers {
		p := player.(map[string]interface{})
		if dropped, _ := p["dropped"].(bool); dropped {
			continue
		}
		if active, _ := p["active"].(bool); !active {
			continue
		}
		switch p["role"].(string) {
		case "battler":
			battlers = append(battlers, fmt.Sprintf("<@%s>", id))
		case "jammer":
			jammers = append(jammers, fmt.Sprintf("<@%s>", id))
		}
	}
	botData.Mutex.Unlock()

	battlerList := "*No one yet*"
	if len(battlers) > 0 {
		battlerList = strings.Join(battlers, "\n")
	}
	jammerList := "*No one yet*"
	if len(jammers) > 0 {
		jammerList = strings.Join(jammers, "\n")
	}

	return &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🍁⚔️ Season %v League Signups Are Now OPEN! 👊🍁", seasonNum),
		Description: fmt.Sprintf("BEGINS %v", startDate.Format("January 2, 2006")),
		Color:       0xD80621, // Canadian Flag Red 🍁
		Fields: []*discordgo.MessageEmbedField{
			{
				Value: fmt.Sprintf(
					"Welcome to Olympia Canlander Season %v.\n\n"+
						"📝 | Signup using `/signup battler` or `/signup jammer`. Battlers must submit their decklist before the season begins.\n\n"+
						"📖 | [RULES](https://bot.olycanlan.org/) | You can find the full rules for this season here on the website.\n",
					seasonNum,
				),
				Inline: false,
			},
			{Name: "Battlers ⚔️", Value: battlerList, Inline: true},
			{Name: "Jammers 👊", Value: jammerList, Inline: true},
		},
	}
}

// Re-renders the signup embed and edits the live announcement message in
// place. No-ops quietly if no season-open message has been recorded yet
// (e.g. signups aren't open, or it's an old season from before this existed).
func (b *Bot) updateSignupEmbed(s *discordgo.Session) {
	botData.Mutex.Lock()
	metaData := botData.Metadata["current_season"].(map[string]interface{})
	msgID, ok := metaData["signup_message_id"].(string)
	seasonNum := metaData["season"].(float64)
	startDateRaw, _ := metaData["start_date"].(string)
	botData.Mutex.Unlock()

	if !ok || msgID == "" {
		return
	}

	startDate, err := time.Parse(time.RFC3339, startDateRaw)
	if err != nil {
		return
	}

	embeds := []*discordgo.MessageEmbed{buildSignupEmbed(seasonNum, startDate)}
	_, err = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
		Channel: b.cfg.SeasonChannelID,
		ID:      msgID,
		Embeds:  &embeds,
	})
	if err != nil {
		log.Printf("Error updating signup embed: %v", err)
	}
}

// handleLeague handles the /league slash command and its subcommands.
func (b *Bot) handleLeague(s *discordgo.Session, i *discordgo.InteractionCreate) {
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
	case "open-signups":
		b.handleLeagueOpenSignups(s, i)

	case "close-signups":
		b.handleLeagueCloseSignups(s, i)

	case "new-season":
		b.handleLeagueNewSeason(s, i)

	}
}

// handleDecklistReview handles the approve/reject buttons on a decklist review message.
func (b *Bot) handleDecklistReview(s *discordgo.Session, i *discordgo.InteractionCreate) {
	// Retrieve message data
	msg, err := s.ChannelMessage(i.ChannelID, i.Message.ID)
	if err != nil {
		return
	}

	// Sanity checks
	if len(msg.Embeds) == 0 {
		return
	}
	if msg.Author.ID != s.State.User.ID {
		return
	}
	if msg.Embeds[0].Title != "Decklist Review Needed" {
		return
	}
	if msg.Embeds[0].Footer == nil {
		return
	}

	embed := msg.Embeds[0]
	playerID := embed.Footer.Text

	switch i.MessageComponentData().CustomID {
	case "approved":
		// Update botData
		botData.Mutex.Lock()
		playerDecklistData := botData.Season["season_players"].(map[string]interface{})[playerID].(map[string]interface{})["decklist"].(map[string]interface{})
		playerDecklistData["approved"] = true
		err = saveSeason()
		botData.Mutex.Unlock()
		if err != nil {
			return
		}

		// DM player
		channel, err := s.UserChannelCreate(playerID)
		if err == nil {
			if _, err := s.ChannelMessageSend(
				channel.ID,
				"Your decklist for the current season of the Olympia Canadian Highlander League has been approved. Be on the lookout for the first round pairings in the `#weekly-matches` channel!",
			); err != nil {
				log.Printf("Error sending decklist approval DM: %v", err)
			}
		}

		embed.Title = "Decklist Approved ✅"
		embed.Color = 0x00FF00

	case "rejected":
		// DM player
		channel, err := s.UserChannelCreate(playerID)
		if err == nil {
			if _, err := s.ChannelMessageSend(
				channel.ID,
				"Your decklist for the current season of the Olympia Canadian Highlander League has been denied. Please use `/signup decklist` to resubmit, or contact an organizer.",
			); err != nil {
				log.Printf("Error sending decklist denial DM: %v", err)
			}
		}

		embed.Title = "Decklist Denied ❌"
		embed.Color = 0xFF0000
	}

	// Update the embed and remove buttons regardless of outcome
	embeds := []*discordgo.MessageEmbed{embed}
	components := []discordgo.MessageComponent{}
	if _, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit{
		Channel:    i.ChannelID,
		ID:         i.Message.ID,
		Embeds:     &embeds,
		Components: &components, // clears buttons
	}); err != nil {
		log.Printf("Error clearing buttons on decklist review message: %v", err)
	}

	// Acknowledge the button click
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredMessageUpdate,
	}); err != nil {
		log.Printf("Error acknowledging decklist review button: %v", err)
	}
}

// handlePostReminder handles the button that posts an unreported-bounty reminder.
func (b *Bot) handlePostReminder(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.Message == nil || len(i.Message.Embeds) == 0 {
		return
	}

	embed := i.Message.Embeds[0]
	embed.Title = "Unreported Bounty Reminder"

	if _, err := s.ChannelMessageSendComplex(
		b.cfg.MatchesChannelID,
		&discordgo.MessageSend{
			Content: "**BOUNTY MATCH REMINDER**\n\nThe following bounties have not been reported for the current league round. If the match has already been completed, please use the `/result` command to report the match.",
			Embeds:  []*discordgo.MessageEmbed{embed},
		},
	); err != nil {
		log.Printf("Error posting bounty reminder: %v", err)
	}
	if err := s.InteractionRespond(
		i.Interaction,
		&discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("Reminder posted in <#%v>", b.cfg.MatchesChannelID),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		},
	); err != nil {
		log.Printf("Error replying to reminder button: %v", err)
	}
}

// handleLeagueOpenSignups handles /league open-signups.
func (b *Bot) handleLeagueOpenSignups(s *discordgo.Session, i *discordgo.InteractionCreate) {

	//Read metadata for if league signups are open
	metaData := botData.Metadata["current_season"].(map[string]interface{})
	signupStatus := metaData["signups"].(bool)

	if signupStatus {
		//Reply and say that they are already open
		replyEphemeral(s, i, "The league is already open! Carry on 🍁")
		return
	}

	//If false open them
	//Lock the botData
	botData.Mutex.Lock()

	//Update the signup status
	metaData["signups"] = true

	//Write back to the JSON data
	err := saveMetadata()
	botData.Mutex.Unlock()
	if err != nil {
		return
	}

	//Reply with a hidden message that the league is now open
	replyEphemeral(s, i, "Signups for the current league have been opened!")
}

// handleLeagueCloseSignups handles /league close-signups.
func (b *Bot) handleLeagueCloseSignups(s *discordgo.Session, i *discordgo.InteractionCreate) {
	//Read metadata for if league signups are open
	metaData := botData.Metadata["current_season"].(map[string]interface{})
	signupStatus := metaData["signups"].(bool)

	if !signupStatus {
		//Reply and say that they are already closed
		replyEphemeral(s, i, "The league is already closed! Carry on 🍁")
		return
	}

	//If true close them
	//Lock the botData
	botData.Mutex.Lock()

	//Update the signup status
	metaData["signups"] = false

	//Update the current_players metadata by counting the "active" players in season data
	seasonPlayers := botData.Season["season_players"].(map[string]interface{})
	activePlayers := 0
	activeBattlers := 0

	for _, player := range seasonPlayers {
		active, _ := player.(map[string]interface{})["active"].(bool)
		if active {
			activePlayers++
			role, _ := player.(map[string]interface{})["role"].(string)
			if role == "battler" {
				activeBattlers++
			}
		}
	}

	metaData["active_players"] = float64(activePlayers)
	metaData["battlers"] = float64(activeBattlers)

	//Determine total rounds needed using log2
	if activeBattlers > 1 {
		roundsNeeded := math.Ceil(math.Log2(float64(activeBattlers))) // Total Rounds Needed: Log2(#battlers) ROUNDED UP
		metaData["total_rounds"] = float64(roundsNeeded)
	} else {
		metaData["total_rounds"] = float64(0)
	}

	//Write back to the JSON data
	err := saveMetadata()
	botData.Mutex.Unlock()
	if err != nil {
		return
	}

	//Reply with a hidden message that the league is now closed
	replyEphemeral(s, i, fmt.Sprintf("Signups for the current league have been closed!\n\n**Battlers ⚔️:** %d | **Jammers 👊:** %d | **Total Rounds:** %v", activeBattlers, activePlayers-activeBattlers, metaData["total_rounds"].(float64)))
}

// handleLeagueNewSeason handles /league new-season.
func (b *Bot) handleLeagueNewSeason(s *discordgo.Session, i *discordgo.InteractionCreate) {
	// Acknowledge immediately. This command fetches/updates every guild
	// member's roles and can take well over Discord's 3-second response
	// window, so we defer first and edit the response once done.

	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Flags: discordgo.MessageFlagsEphemeral,
		},
	}); err != nil {
		log.Printf("Error deferring reply: %v", err)
	}

	//Read metadata for if league signups are open
	botData.Mutex.Lock()
	metaData := botData.Metadata["current_season"].(map[string]interface{})
	signupStatus := metaData["signups"].(bool)
	oldSeasonNum := metaData["season"].(float64)

	if signupStatus {
		//Reply and say that they are already open
		replyEphemeralDeferred(s, i, "The current league is already open.\nThe current league season must be closed (`/league close-signups`) before a new season can begin.\nCarry on 🍁")
		botData.Mutex.Unlock()
		return
	}

	//If false, then new season can be opened

	//Update start date
	//Get input date
	subOptions := i.ApplicationCommandData().Options[0].Options
	inputDate := subOptions[0].StringValue()

	//Check date formatting
	startDate, err := time.Parse("01-02-2006", inputDate)
	if err != nil {
		//Send hidden command to resend with correct date formatting
		replyEphemeralDeferred(s, i, fmt.Sprintf("Your submitted date `%v` was not in the correct MM-DD-YYYY format", inputDate))

		//unlock data before evacuating
		botData.Mutex.Unlock()
		return
	}

	//Reformat date for consistency
	storedDate := startDate.Format(time.RFC3339)

	//Write new start date to league
	metaData["start_date"] = storedDate

	//Update the signup status
	metaData["signups"] = true

	//Update the current season
	newSeasonNum := oldSeasonNum + 1
	metaData["season"] = newSeasonNum

	//Reset the round counter
	metaData["current_round"] = 0

	//Reset player counters and rounds
	metaData["active_players"] = 0
	metaData["battlers"] = 0
	metaData["total_rounds"] = 0

	//Clean matches.json data, moving matches to archive and resetting metadata
	seasonMatchesData := botData.Matches["current_season"].(map[string]interface{})
	currentMatches := seasonMatchesData["matches"].(map[string]interface{})

	archiveRoot := botData.Matches["archive"].(map[string]interface{})
	archiveMatches := archiveRoot["matches"].(map[string]interface{})

	//change status to archived and move to archive
	for id, match := range currentMatches {
		matchData := match.(map[string]interface{})
		matchData["status"] = "archived"
		archiveMatches[id] = matchData
	}

	//Clean season.json data. Saving current to archive and making fresh season data
	//clear current_season
	seasonMatchesData["matches"] = map[string]interface{}{}
	//reset matchID counter
	seasonMetaData := seasonMatchesData["metadata"].(map[string]interface{})
	seasonMetaData["next_match_id"] = 1

	//Add player data from season.json to historical players.json
	leagueDataHist := botData.Players["players"].(map[string]interface{})
	leagueDataSeason := botData.Season["season_players"].(map[string]interface{})

	for id := range leagueDataSeason {
		//Gather player specific data
		playerDataSeason := leagueDataSeason[id].(map[string]interface{})
		playerDataHist := leagueDataHist[id].(map[string]interface{})

		//Establish subsets
		playerSeasonStandings := playerDataSeason["standings"].(map[string]interface{})
		playerSeasonDeck := playerDataSeason["decklist"].(map[string]interface{})
		playerHistRecord := playerDataHist["historical_record"].(map[string]interface{})
		playerLastDeck := playerDataHist["last_decklist"].(map[string]interface{})

		//Update historical_record (merging bounty + nonbounty data)
		playerHistRecord["wins"] =
			playerHistRecord["wins"].(float64) +
				playerSeasonStandings["wins"].(float64) +
				playerSeasonStandings["wins_nonbounty"].(float64)
		playerHistRecord["losses"] =
			playerHistRecord["losses"].(float64) +
				playerSeasonStandings["losses"].(float64) +
				playerSeasonStandings["losses_nonbounty"].(float64)
		playerHistRecord["game_wins"] =
			playerHistRecord["game_wins"].(float64) +
				playerSeasonStandings["game_wins"].(float64) +
				playerSeasonStandings["game_wins_nonbounty"].(float64)
		playerHistRecord["game_losses"] =
			playerHistRecord["game_losses"].(float64) +
				playerSeasonStandings["game_losses"].(float64) +
				playerSeasonStandings["game_losses_nonbounty"].(float64)

		//Update last_decklist only if they submitted one (as a battler)
		if playerDataSeason["role"].(string) == "battler" {
			playerLastDeck["name"] = playerSeasonDeck["name"]
			playerLastDeck["url"] = playerSeasonDeck["url"]
		}

		//Update seasons_played
		seasonsPlayed := playerDataHist["seasons_played"].([]interface{})
		seasonsPlayed = append(seasonsPlayed, oldSeasonNum)
		playerDataHist["seasons_played"] = seasonsPlayed

	}

	//save current season data to archive
	data, err := json.MarshalIndent(
		botData.Season,
		"",
		"    ",
	)
	if err != nil {
		log.Printf("Error marshalling season.json for archive: %v", err)
		botData.Mutex.Unlock()
		return
	}
	archiveDir := filepath.Join(dataDir, "archive")
	// a fresh data directory has no archive folder yet
	err = os.MkdirAll(archiveDir, 0755)
	if err != nil {
		log.Printf("Error creating archive folder: %v", err)
		botData.Mutex.Unlock()
		return
	}
	err = writeFileAtomic(
		filepath.Join(archiveDir, fmt.Sprintf("season-%v.json", oldSeasonNum)),
		data,
		0644,
	)
	if err != nil {
		log.Printf("Error saving season.json to archive: %v", err)
		botData.Mutex.Unlock()
		return
	}
	log.Println("season.json archived")

	//reset season data
	botData.Season = map[string]interface{}{
		"rounds":         map[string]interface{}{},
		"season_players": map[string]interface{}{},
	}

	//Write back to the JSON data
	//all four files change together, so save them as one unit
	err_save := saveFiles(metadataFile, matchesFile, seasonFile, playersFile)
	botData.Mutex.Unlock()
	if err_save != nil {
		return
	}

	//Clear the battler and jammer roles of all players and add past league player if they were a battler/jammer
	members, err_roles := s.GuildMembers(i.GuildID, "", 1000)
	if err_roles != nil {
		log.Println("Error reseting guild roles")
	}

	for _, member := range members {
		hadRole := false

		//Clear battler
		if memberHasRole(member, []string{
			b.cfg.BattlerRoleID,
		}) {
			if err := s.GuildMemberRoleRemove(
				i.GuildID,
				member.User.ID,
				b.cfg.BattlerRoleID,
			); err != nil {
				log.Printf("Error removing Battler role from %v: %v", member.User.ID, err)
			}
			hadRole = true
		}

		//Clear jammer
		if memberHasRole(member, []string{
			b.cfg.JammerRoleID,
		}) {
			if err := s.GuildMemberRoleRemove(
				i.GuildID,
				member.User.ID,
				b.cfg.JammerRoleID,
			); err != nil {
				log.Printf("Error removing Jammer role from %v: %v", member.User.ID, err)
			}
			hadRole = true
		}

		//If they had either role, and they dont have the previous league player role, add that role.
		if hadRole {
			if !memberHasRole(member, []string{
				b.cfg.InactiveRoleID,
			}) {
				if err := s.GuildMemberRoleAdd(
					i.GuildID,
					member.User.ID,
					b.cfg.InactiveRoleID,
				); err != nil {
					log.Printf("Error adding inactive role to %v: %v", member.User.ID, err)
				}
			}
		}
	}

	//Reply with a hidden message that the league is now open
	replyEphemeralDeferred(s, i, fmt.Sprintf("Olympia Canlander Season %v is now open!\nAn announcement will be posted in <#%v>", newSeasonNum, b.cfg.SeasonChannelID))

	//Make league opening announcement embed msg
	embed := buildSignupEmbed(newSeasonNum, startDate)

	//Post announcement
	msg, err_announce := s.ChannelMessageSendComplex(
		b.cfg.SeasonChannelID,
		&discordgo.MessageSend{
			Content: "@everyone",
			Embeds: []*discordgo.MessageEmbed{
				embed,
			},
			AllowedMentions: &discordgo.MessageAllowedMentions{
				Parse: []discordgo.AllowedMentionType{
					discordgo.AllowedMentionTypeEveryone,
				},
			},
		},
	)

	if err_announce != nil {
		log.Printf("Error making League Opening Announcement: %v\n", err_announce)
		return
	}

	// Remember the message so later signups/drops can live-update it
	botData.Mutex.Lock()
	metaData["signup_message_id"] = msg.ID
	_ = saveMetadata()
	botData.Mutex.Unlock()
}
