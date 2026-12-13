// Command scorekeeper is the Discord bot for the Olympia Canadian Highlander
// League. It runs signups, round pairings and match reporting, and keeps its
// state in JSON files that the league website reads.
//
// To test it without the production server, see docs/testing.md: go test,
// DRY_RUN=true, and `go run . canary`.
package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/bwmarrin/discordgo"
	"github.com/joho/godotenv"
)

//-------------------------------------------------------------------

type MatchResult struct { // this structure with capital letters apparently helps JSON parse. IDK...
	Winner string `json:"winner"`
	Loser  string `json:"loser"`
	Result string `json:"result"`
	Bounty bool   `json:"bounty"`
}

type RoundPlayer struct {
	ID          string
	Wins        int
	Losses      int
	Pairings    []string
	ReceivedBye bool
}

type RoundPairing struct {
	Table    int    `json:"table"`
	Player1  string `json:"player1"`
	Player2  string `json:"player2"`
	Bye      bool   `json:"bye"`
	Reported bool   `json:"reported"`
	MatchID  string `json:"match_id"`
	Result   string `json:"result"`
	Winner   string `json:"winner"`
}

//Chat handler -> const prefix string = "!skbot"

func main() {
	// `go run . canary` checks the test server instead of starting the bot
	if len(os.Args) > 1 && os.Args[1] == "canary" {
		os.Exit(runCanaryCommand())
	}

	// start by loading things like API tokens from the .env file
	// ENV_FILE picks a different file, such as .env.test for a test server
	envFile := os.Getenv("ENV_FILE")
	if envFile == "" {
		envFile = ".env"
	}
	err := godotenv.Load(envFile)
	if err != nil {
		log.Fatalln("Error loading enironment variables:", err)
	} else {
		log.Println("Tokens loaded.")
	}

	// read and check every setting up front, so a missing one stops the bot
	// here with a clear message instead of misbehaving later
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalln("Error in configuration:", err)
	}
	bot := &Bot{cfg: cfg}
	dataDir = cfg.DataDir
	if cfg.DryRun {
		log.Println("DRY RUN: Discord changes are logged, not made. Replies to commands still go out.")
	}
	log.Println("Using data directory:", dataDir)

	// then set up the connection to Discord as the bot
	discord, err := discordgo.New("Bot " + cfg.DiscordToken)
	if err != nil {
		log.Fatalln("Error connecting to Discord:", err)
	} else {
		log.Println("Discord sucessfully connected.")
	}

	// finish or discard any save that was interrupted by a crash, before
	// the data files are read
	err = recoverPendingSave(dataDir)
	if err != nil {
		log.Fatalln("Error recovering from interrupted save:", err)
	}

	err = loadAllData()
	if err != nil {
		log.Fatalln("Error loading bot data:", err)
	} else {
		log.Println("Bot data loaded")
	}

	//---------------------------------------------------------------------//
	//SLASH COMMAND DEVELOPMENT

	//Slash command handler.
	discord.AddHandler(func(session *discordgo.Session, i *discordgo.InteractionCreate) {
		s := bot.discord(session) // handlers take the Discord interface; a dry run wraps it
		//Ensures its a slash command
		if i.Type != discordgo.InteractionApplicationCommand {
			return
		}

		switch i.ApplicationCommandData().Name {
		case "result":
			bot.handleResult(s, i)

		case "signup":
			bot.handleSignup(s, i)

		case "drop":
			bot.handleDrop(s, i)

		case "league":
			bot.handleLeague(s, i)

		case "round":
			bot.handleRound(s, i)

		case "admin": // Admin commands. Edit player data and match data
			bot.handleAdmin(s, i)
		}
	})

	//Button press handler.
	// CURRENTLY USED FOR: decklist review and round reminders.
	discord.AddHandler(func(session *discordgo.Session, i *discordgo.InteractionCreate) {
		s := bot.discord(session) // handlers take the Discord interface; a dry run wraps it
		if i.Type != discordgo.InteractionMessageComponent {
			return
		}

		switch i.MessageComponentData().CustomID {
		// Decklist approval/rejection
		case "approved", "rejected":
			bot.handleDecklistReview(s, i)

		case "post_reminder":
			bot.handlePostReminder(s, i)
		}
	})

	//---------------------------------------------------------------------//
	// This aligns the intents of the bot with the privileged intents.
	// Not 100% confident what this is needed for
	discord.Identify.Intents = discordgo.IntentsAllWithoutPrivileged | discordgo.IntentGuildMembers

	err = discord.Open()
	if err != nil {
		log.Fatalln(err)
	}
	defer func() {
		if err := discord.Close(); err != nil {
			log.Println("Error closing Discord session:", err)
		}
	}()

	bot.registerCommands(discord)

	//Terminal print indicating the bot is running
	fmt.Println("Bot is running")

	// "Listens" for CNTRL-C in the terminal to interrupt/close the bot once running.
	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-sc
	fmt.Println("Bot is shutting down...")

	//Save all data at shutdown
	err = saveAllData()
	if err != nil {
		log.Println("Error saving bot data:", err)
	}

	log.Println("Bot data saved.")
}
