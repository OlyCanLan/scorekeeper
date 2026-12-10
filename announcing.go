package main

import (
	"fmt"
	"log"
	"os"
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
func updateSignupEmbed(s *discordgo.Session) {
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
		Channel: os.Getenv("SEASON_CHNL_ID"),
		ID:      msgID,
		Embeds:  &embeds,
	})
	if err != nil {
		log.Printf("Error updating signup embed: %v", err)
	}
}
