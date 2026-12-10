package main

import (
	"log"
	"os"

	"github.com/bwmarrin/discordgo"
	"github.com/joho/godotenv"
)

// slash command global variable
var commands = []*discordgo.ApplicationCommand{

	//Result command for reporting matches
	{Name: "result",
		Description: "Record a match result",

		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionUser,
				Name:        "winner",
				Description: "Winning Player",
				Required:    true,
			},
			{
				Type:        discordgo.ApplicationCommandOptionUser,
				Name:        "loser",
				Description: "Losing Player",
				Required:    true,
			},
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "result",
				Description: "Match Result",
				Required:    true,
				Choices: []*discordgo.ApplicationCommandOptionChoice{
					{
						Name:  "2-0",
						Value: "2-0",
					},
					{
						Name:  "2-1",
						Value: "2-1",
					},
					{
						Name:  "Concession",
						Value: "0-0",
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionBoolean,
				Name:        "bounty",
				Description: "Was this a bounty match?",
				Required:    true,
			},
		},
	},

	//Signup (battler, jammer, decklist)
	{Name: "signup",
		Description: "League signup commands",

		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "battler",
				Description: "Sign up as a Battler ⚔️",
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "jammer",
				Description: "Sign up as a Jammer 👊",
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "decklist",
				Description: "Submit or update your decklist as a Battler ⚔️",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "url",
						Description: "Decklist URL (Moxfield or similar)",
						Required:    true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "name",
						Description: "Deck Name or Archetype",
						Required:    true,
					},
				},
			},
		},
	},

	//Drop command for player self-elected drops
	{Name: "drop",
		Description: "Drop yourself from the current league season",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "reason",
				Description: "Reason for leaving (Optional)",
				Required:    false,
			},
		},
	},

	//League commands (open-signups, close-signups, new-season)
	{Name: "league",
		Description: "Admin League Commands. Open/Close Signups. Start new season.",

		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "open-signups",
				Description: "Opens league registration for battlers.",
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "close-signups",
				Description: "Closes league registration for battlers.",
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "new-season",
				Description: "Initializes a new season.",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "start-date",
						Description: "Starting Date in MM-DD-YYYY Format",
						Required:    true,
					},
				},
			},
		},
	},

	//Round commands (new, post, close, reminder)
	{Name: "round",
		Description: "Admin Round Commands. Make new round. Post Reminders.",

		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "new",
				Description: "Generates pairings for new league round.",
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "post",
				Description: "Posts current pairings to weekly-matches channel.",
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "close",
				Description: "Closes/Ends the current round.",
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "check",
				Description: "Checks if all bounty matches have been reported.",
			},
		},
	},

	//Admin Player Commands (signup, drop, decklist-review, points-modify, info)
	{Name: "admin",
		Description: "Admin Player Commands",

		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "player-signup",
				Description: "Admin signup for a specified player.",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionUser,
						Name:        "player",
						Description: "Player",
						Required:    true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "role",
						Description: "Role Assigned",
						Required:    true,
						Choices: []*discordgo.ApplicationCommandOptionChoice{
							{
								Name:  "Battler ⚔️",
								Value: "battler",
							},
							{
								Name:  "Jammer 👊",
								Value: "jammer",
							},
						},
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "player-decklist",
				Description: "Admin decklist submission for a specified player.",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionUser,
						Name:        "player",
						Description: "Player",
						Required:    true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "decklist",
						Description: "Decklist Link",
						Required:    true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "name",
						Description: "Decklist Name or Archetype",
						Required:    true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "player-drop",
				Description: "Drops specified player from the league.",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionUser,
						Name:        "player",
						Description: "Player",
						Required:    true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "player-points",
				Description: "Changes the league points of a specified player",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionUser,
						Name:        "player",
						Description: "Player",
						Required:    true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionInteger,
						Name:        "points",
						Description: "Points",
						Required:    true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "type",
						Description: "Add, Subtract, or Set?",
						Required:    true,
						Choices: []*discordgo.ApplicationCommandOptionChoice{
							{
								Name:  "Add",
								Value: "add",
							},
							{
								Name:  "Subtract",
								Value: "subtract",
							},
							{
								Name:  "Set",
								Value: "set",
							},
						},
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "player-info",
				Description: "Posts current league info for specified player.",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionUser,
						Name:        "player",
						Description: "Player",
						Required:    true,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "match-edit",
				Description: "Revise the result of a match using its matchID.",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "matchid",
						Description: "MatchID",
						Required:    true,
					},
					{
						Type:        discordgo.ApplicationCommandOptionUser,
						Name:        "winner",
						Description: "Winning Player",
						Required:    false,
					},
					{
						Type:        discordgo.ApplicationCommandOptionUser,
						Name:        "loser",
						Description: "Losing Player",
						Required:    false,
					},
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "result",
						Description: "Match Result",
						Required:    false,
						Choices: []*discordgo.ApplicationCommandOptionChoice{
							{
								Name:  "2-0",
								Value: "2-0",
							},
							{
								Name:  "2-1",
								Value: "2-1",
							},
							{
								Name:  "Concession",
								Value: "0-0",
							},
						},
					},
					{
						Type:        discordgo.ApplicationCommandOptionBoolean,
						Name:        "bounty",
						Description: "Was this a bounty match?",
						Required:    false,
					},
				},
			},
			{
				Type:        discordgo.ApplicationCommandOptionSubCommand,
				Name:        "match-delete",
				Description: "Deletes a match from dataset using its matchID.",
				Options: []*discordgo.ApplicationCommandOption{
					{
						Type:        discordgo.ApplicationCommandOptionString,
						Name:        "matchid",
						Description: "MatchID",
						Required:    true,
					},
				},
			},
		},
	},
}

// function to register slash commands, done as essentially last step.
func (b *Bot) registerCommands(s *discordgo.Session) {

	err := godotenv.Load()
	if err != nil {
		log.Fatalln("Error loading environment variables:", err)
	}

	for _, cmd := range commands {
		_, err := s.ApplicationCommandCreate(
			s.State.User.ID,
			os.Getenv("GUILD_ID"), // <- empty to create a global command (GPT)
			cmd,
		)

		if err != nil {
			log.Printf("Cannot create comand %s: %v", cmd.Name, err)
		}
	}
}
