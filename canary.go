package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// The canary is `go run . canary`. Discord does not let a bot press its own
// slash commands, so it cannot test itself by typing /signup. What it can do,
// against the real test server and with no human involved, is:
//
//  1. Check the server setup, read-only: does the token work, do the role and
//     channel IDs in the env file exist, can the bot post in those channels and
//     assign those roles, are the slash commands registered?
//  2. Run a whole season through the real handlers: sign up, close signups,
//     pair, post, report every match, close the round, start the next season.
//     Lookups are real, so they prove the handlers cope with real members and
//     real profiles. Changes to Discord are not made (it is a dry run), and
//     the "replies" a person would have seen are captured and checked.
//
// It uses a scratch copy of the testing/ fixtures, never the live data files,
// so it must be run from the repo root.

// canaryAPI is Discord plus the extra read-only calls the server checks use.
// *discordgo.Session provides all of them.
type canaryAPI interface {
	Discord
	GuildRoles(guildID string, options ...discordgo.RequestOption) ([]*discordgo.Role, error)
	Channel(channelID string, options ...discordgo.RequestOption) (*discordgo.Channel, error)
	UserChannelPermissions(userID, channelID string, fetchOptions ...discordgo.RequestOption) (int64, error)
	ApplicationCommands(appID, guildID string, options ...discordgo.RequestOption) ([]*discordgo.ApplicationCommand, error)
}

var _ canaryAPI = liveDiscord{}

// canaryFixtureDir and canaryFixtures name the fixture stage the season run
// starts from: signups open, 20 returning players. Each is copied under the
// plain name the bot expects.
const canaryFixtureDir = "testing"

var canaryFixtures = map[string]string{
	"metadata.json": "metadata_A_preseason.json",
	"players.json":  "players_B_full.json",
	"matches.json":  "matches_A_empty.json",
	"season.json":   "season_B_signups.json",
}

// canary runs the checks and keeps the score.
type canary struct {
	api      canaryAPI
	cfg      Config
	out      io.Writer
	checks   int
	failures int

	me    *discordgo.User
	roles map[string]*discordgo.Role // the server's roles by ID, once the role check has run
}

// runCanary runs every check, writes a PASS or FAIL line for each to out, and
// returns how many failed. userID is the real server member the season run
// signs up; leave it empty to use the bot itself, which is always a member.
func runCanary(api canaryAPI, cfg Config, userID string, out io.Writer) int {
	// Handlers and loaders log a lot. Keep the report readable.
	oldLog := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(oldLog)

	c := &canary{api: api, cfg: cfg, out: out}

	fprintln(out, "Server setup (read-only)")
	if !c.checkServer() {
		fprintln(out, "\nStopping: the season run needs a working token and GUILD_ID.")
		return c.summary()
	}
	if userID == "" {
		userID = c.me.ID
	}

	fprintf(out, "\nSeason run (dry run, scratch data, canary user %s)\n", userID)
	c.runSeason(userID)

	return c.summary()
}

func (c *canary) summary() int {
	fprintf(c.out, "\n%d of %d checks passed\n", c.checks-c.failures, c.checks)
	return c.failures
}

// step runs one check and reports it. It returns whether it passed. A check
// that panics counts as failed, and the canary carries on.
func (c *canary) step(name string, fn func() (string, error)) bool {
	c.checks++
	detail, err := safely(fn)
	if err != nil {
		c.failures++
		fprintf(c.out, "FAIL  %s\n        %v\n", name, strings.ReplaceAll(err.Error(), "\n", "\n        "))
		return false
	}
	if detail != "" {
		fprintf(c.out, "PASS  %s: %s\n", name, detail)
	} else {
		fprintf(c.out, "PASS  %s\n", name)
	}
	return true
}

// safely calls fn and turns a panic into an error.
func safely(fn func() (string, error)) (detail string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the bot crashed: %v", r)
			// A handler that crashes while holding the data lock leaves it
			// locked. Release it, or every later step would hang.
			_ = botData.Mutex.TryLock()
			botData.Mutex.Unlock()
		}
	}()
	return fn()
}

// ---------------------------------------------------------------------------
// server setup checks

type namedID struct{ setting, id string }

// checkServer runs the read-only checks. It returns false if the later
// season run cannot go ahead (no token, or no GUILD_ID).
func (c *canary) checkServer() bool {
	if !c.step("bot token is accepted", func() (string, error) {
		me, err := c.api.User("@me")
		if err != nil {
			return "", fmt.Errorf("Discord refused the token: %w", err)
		}
		c.me = me
		return "logged in as " + me.Username, nil
	}) {
		return false
	}
	if !c.step("GUILD_ID is set", func() (string, error) {
		if c.cfg.GuildID == "" {
			return "", fmt.Errorf("the canary needs the test server's GUILD_ID in the env file")
		}
		return c.cfg.GuildID, nil
	}) {
		return false
	}

	c.step("role IDs exist in the server", c.checkRolesExist)
	c.step("bot's role is above the roles it assigns", c.checkRoleOrder)
	c.step("channels exist and the bot can post in them", c.checkChannels)
	c.step("bot can manage roles", c.checkManageRoles)
	c.step("server members can be listed", func() (string, error) {
		if _, err := c.api.GuildMembers(c.cfg.GuildID, "", 1); err != nil {
			return "", fmt.Errorf("%w\nIf this is a 403, enable Server Members Intent for the bot in the Discord Developer Portal", err)
		}
		return "", nil
	})
	c.step("slash commands are registered", c.checkCommands)
	return true
}

func (c *canary) roleIDs() []namedID {
	return []namedID{
		{"BATTLER_ID", c.cfg.BattlerRoleID},
		{"JAMMER_ID", c.cfg.JammerRoleID},
		{"ORGANIZER_ID", c.cfg.OrganizerRoleID},
		{"INACTIVE_ID", c.cfg.InactiveRoleID},
	}
}

func (c *canary) channelIDs() []namedID {
	return []namedID{
		{"ADMIN_CHNL_ID", c.cfg.AdminChannelID},
		{"BOUNTY_CHNL_ID", c.cfg.BountyChannelID},
		{"MATCHES_CHNL_ID", c.cfg.MatchesChannelID},
		{"SEASON_CHNL_ID", c.cfg.SeasonChannelID},
	}
}

func (c *canary) checkRolesExist() (string, error) {
	roles, err := c.api.GuildRoles(c.cfg.GuildID)
	if err != nil {
		return "", fmt.Errorf("cannot list the server's roles: %w", err)
	}
	c.roles = map[string]*discordgo.Role{}
	for _, r := range roles {
		c.roles[r.ID] = r
	}
	var missing []string
	for _, r := range c.roleIDs() {
		if c.roles[r.id] == nil {
			missing = append(missing, fmt.Sprintf("%s=%s is not a role in this server", r.setting, r.id))
		}
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("%s", strings.Join(missing, "\n"))
	}
	return fmt.Sprintf("%d roles found", len(c.roleIDs())), nil
}

func (c *canary) checkRoleOrder() (string, error) {
	if c.roles == nil {
		return "", fmt.Errorf("skipped: needs the role check above to pass first")
	}
	member, err := c.api.GuildMember(c.cfg.GuildID, c.me.ID)
	if err != nil {
		return "", fmt.Errorf("cannot read the bot's own membership: %w", err)
	}
	top, topName := -1, ""
	for _, id := range member.Roles {
		if r := c.roles[id]; r != nil && r.Position > top {
			top, topName = r.Position, r.Name
		}
	}
	var problems []string
	for _, r := range []namedID{
		{"BATTLER_ID", c.cfg.BattlerRoleID}, {"JAMMER_ID", c.cfg.JammerRoleID}, {"INACTIVE_ID", c.cfg.InactiveRoleID},
	} {
		if role := c.roles[r.id]; role != nil && role.Position >= top {
			problems = append(problems, fmt.Sprintf("%s (%q, position %d) is not below the bot's top role", r.setting, role.Name, role.Position))
		}
	}
	if len(problems) > 0 {
		return "", fmt.Errorf("%s\nThe bot's top role is %q (position %d). Drag the bot's role above the roles it assigns in Server Settings > Roles",
			strings.Join(problems, "\n"), topName, top)
	}
	return fmt.Sprintf("top role %q is at position %d", topName, top), nil
}

// permissionNames maps the permission bits the bot needs to readable names.
var permissionNames = []struct {
	bit  int64
	name string
}{
	{discordgo.PermissionViewChannel, "View Channel"},
	{discordgo.PermissionSendMessages, "Send Messages"},
	{discordgo.PermissionEmbedLinks, "Embed Links"},
	{discordgo.PermissionMentionEveryone, "Mention Everyone"},
	{discordgo.PermissionManageRoles, "Manage Roles"},
}

func missingPermissions(have int64, bits ...int64) []string {
	var out []string
	for _, bit := range bits {
		if have&bit == 0 {
			for _, p := range permissionNames {
				if p.bit == bit {
					out = append(out, p.name)
				}
			}
		}
	}
	return out
}

func (c *canary) checkChannels() (string, error) {
	var problems []string
	for _, ch := range c.channelIDs() {
		channel, err := c.api.Channel(ch.id)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s=%s: cannot be read (%v)", ch.setting, ch.id, err))
			continue
		}
		if channel.GuildID != c.cfg.GuildID {
			problems = append(problems, fmt.Sprintf("%s=%s is in a different server (%s)", ch.setting, ch.id, channel.GuildID))
			continue
		}
		perms, err := c.api.UserChannelPermissions(c.me.ID, ch.id)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s=%s: cannot read the bot's permissions (%v)", ch.setting, ch.id, err))
			continue
		}
		need := []int64{discordgo.PermissionViewChannel, discordgo.PermissionSendMessages, discordgo.PermissionEmbedLinks}
		if ch.id == c.cfg.SeasonChannelID {
			need = append(need, discordgo.PermissionMentionEveryone) // the season announcement pings @everyone
		}
		if missing := missingPermissions(perms, need...); len(missing) > 0 {
			problems = append(problems, fmt.Sprintf("%s=%s (#%s): the bot lacks %s", ch.setting, ch.id, channel.Name, strings.Join(missing, ", ")))
		}
	}
	if len(problems) > 0 {
		return "", fmt.Errorf("%s", strings.Join(problems, "\n"))
	}
	return fmt.Sprintf("%d channels ok", len(c.channelIDs())), nil
}

func (c *canary) checkManageRoles() (string, error) {
	perms, err := c.api.UserChannelPermissions(c.me.ID, c.cfg.AdminChannelID)
	if err != nil {
		return "", fmt.Errorf("cannot read the bot's permissions: %w", err)
	}
	if missing := missingPermissions(perms, discordgo.PermissionManageRoles); len(missing) > 0 {
		return "", fmt.Errorf("the bot lacks the Manage Roles permission, so it cannot assign Battler, Jammer or past-player roles")
	}
	return "", nil
}

// commandShape lists, for each command, its subcommands and options as "name"
// or "sub/option", sorted.
func commandShape(cmds []*discordgo.ApplicationCommand) map[string][]string {
	out := map[string][]string{}
	for _, cmd := range cmds {
		var parts []string
		for _, o := range cmd.Options {
			parts = append(parts, o.Name)
			if o.Type == discordgo.ApplicationCommandOptionSubCommand {
				for _, so := range o.Options {
					parts = append(parts, o.Name+"/"+so.Name)
				}
			}
		}
		sort.Strings(parts)
		out[cmd.Name] = parts
	}
	return out
}

func (c *canary) checkCommands() (string, error) {
	registered, err := c.api.ApplicationCommands(c.me.ID, c.cfg.GuildID)
	if err != nil {
		return "", fmt.Errorf("cannot list the registered commands: %w", err)
	}
	have, want := commandShape(registered), commandShape(commands)
	var problems []string
	for name, parts := range want {
		got, ok := have[name]
		if !ok {
			problems = append(problems, fmt.Sprintf("/%s is not registered", name))
			continue
		}
		if strings.Join(got, " ") != strings.Join(parts, " ") {
			problems = append(problems, fmt.Sprintf("/%s is registered differently from the code:\n          registered %v\n          in code    %v", name, got, parts))
		}
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		return "", fmt.Errorf("%s\nStart the bot once (go run .) to register the current commands", strings.Join(problems, "\n"))
	}
	return fmt.Sprintf("%d commands match the code", len(want)), nil
}

// ---------------------------------------------------------------------------
// season run

// canaryDiscord is what the season run's handlers talk to: real lookups, no
// changes (the dry-run layer), and replies to the "person" captured instead of
// sent, since a made-up interaction has no real token to reply to.
type canaryDiscord struct {
	*dryRunDiscord
	replies []string // text of everything the command said back to its user
	logs    []string // what the dry run would have changed
}

func newCanaryDiscord(api Discord) *canaryDiscord {
	d := &canaryDiscord{}
	d.dryRunDiscord = newDryRunDiscord(api, func(format string, args ...interface{}) {
		d.logs = append(d.logs, fmt.Sprintf(format, args...))
	})
	return d
}

func (d *canaryDiscord) reset() {
	d.replies, d.logs, d.problems = nil, nil, nil
}

// capture records one reply, and flags it if Discord would have refused it.
func (d *canaryDiscord) capture(content string, embeds []*discordgo.MessageEmbed) {
	text := content
	for _, e := range embeds {
		if e != nil {
			text += " [" + e.Title + "]"
		}
	}
	d.replies = append(d.replies, text)
	if probs := payloadProblems(content, embeds); len(probs) > 0 {
		d.problems = append(d.problems, "reply to the command: "+strings.Join(probs, "; "))
	}
}

func (d *canaryDiscord) InteractionRespond(_ *discordgo.Interaction, r *discordgo.InteractionResponse, _ ...discordgo.RequestOption) error {
	if r.Data != nil {
		d.capture(r.Data.Content, r.Data.Embeds)
	}
	return nil
}

func (d *canaryDiscord) InteractionResponseEdit(_ *discordgo.Interaction, e *discordgo.WebhookEdit, _ ...discordgo.RequestOption) (*discordgo.Message, error) {
	content := ""
	if e.Content != nil {
		content = *e.Content
	}
	var embeds []*discordgo.MessageEmbed
	if e.Embeds != nil {
		embeds = *e.Embeds
	}
	d.capture(content, embeds)
	return &discordgo.Message{}, nil
}

// loadCanaryData copies the fixture stage into a scratch folder and loads it.
// The returned function puts everything back and deletes the scratch folder.
func loadCanaryData() (func(), error) {
	tmp, err := os.MkdirTemp("", "canary-data-")
	if err != nil {
		return nil, err
	}
	oldDir := dataDir
	cleanup := func() {
		dataDir = oldDir
		botData.Metadata, botData.Players, botData.Matches, botData.Season = nil, nil, nil, nil
		_ = os.RemoveAll(tmp)
	}
	for dst, src := range canaryFixtures {
		data, err := os.ReadFile(filepath.Join(canaryFixtureDir, src))
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("cannot read fixture %s: %w\nRun the canary from the repo root", src, err)
		}
		if err := os.WriteFile(filepath.Join(tmp, dst), data, 0o644); err != nil {
			cleanup()
			return nil, err
		}
	}
	dataDir = tmp
	botData.Metadata, botData.Players, botData.Matches, botData.Season = nil, nil, nil, nil
	if err := loadAllData(); err != nil {
		cleanup()
		return nil, err
	}
	addMissingStatFields()
	return cleanup, nil
}

// addMissingStatFields fills in the bounty/non-bounty stat fields that the
// older testing/ fixtures lack. Handlers such as /league new-season read
// them directly, so without this they would panic on the fixture data.
func addMissingStatFields() {
	zeroMissing := func(m map[string]interface{}, keys ...string) {
		for _, k := range keys {
			if _, ok := m[k]; !ok {
				m[k] = float64(0)
			}
		}
	}
	for _, p := range botData.Season["season_players"].(map[string]interface{}) {
		zeroMissing(p.(map[string]interface{})["standings"].(map[string]interface{}),
			"wins_nonbounty", "losses_nonbounty", "game_wins_nonbounty", "game_losses_nonbounty")
	}
	for _, p := range botData.Players["players"].(map[string]interface{}) {
		zeroMissing(p.(map[string]interface{})["historical_record"].(map[string]interface{}),
			"wins_nonbounty", "losses_nonbounty", "game_wins_nonbounty", "game_losses_nonbounty")
	}
}

// Builders for the made-up interactions the season run feeds the handlers.

func canaryCommand(userID string, roles []string, name string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		Type:    discordgo.InteractionApplicationCommand,
		GuildID: "",
		Member: &discordgo.Member{
			User:  &discordgo.User{ID: userID},
			Roles: roles,
		},
		Data: discordgo.ApplicationCommandInteractionData{Name: name, Options: opts},
	}}
}

func canarySub(name string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{Name: name, Type: discordgo.ApplicationCommandOptionSubCommand, Options: opts}
}

func canaryStr(name, v string) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{Name: name, Type: discordgo.ApplicationCommandOptionString, Value: v}
}

func canaryUser(name, id string) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{Name: name, Type: discordgo.ApplicationCommandOptionUser, Value: id}
}

func canaryBool(name string, v bool) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{Name: name, Type: discordgo.ApplicationCommandOptionBoolean, Value: v}
}

// scenario runs one command through the handlers and checks that some reply
// contained want, that nothing Discord would refuse was sent, and (if given)
// that check is happy. It prints what the dry run would have changed.
func (c *canary) scenario(d *canaryDiscord, name, want string, run func() error) bool {
	return c.step(name, func() (string, error) {
		d.reset()
		if err := run(); err != nil {
			return "", err
		}
		if want != "" {
			found := false
			for _, r := range d.replies {
				if strings.Contains(r, want) {
					found = true
				}
			}
			if !found {
				return "", fmt.Errorf("expected a reply containing %q\n        replies were: %q", want, d.replies)
			}
		}
		if len(d.problems) > 0 {
			return "", fmt.Errorf("Discord would refuse:\n%s", strings.Join(d.problems, "\n"))
		}
		shown := ""
		if len(d.replies) > 0 {
			shown = fmt.Sprintf("replied %q", truncate(d.replies[0], 70))
		}
		for i, l := range d.logs {
			if i == 4 {
				shown += fmt.Sprintf("\n          ... and %d more", len(d.logs)-4)
				break
			}
			shown += "\n          " + truncate(l, 120)
		}
		return shown, nil
	})
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "..."
}

// runSeason plays a season through the handlers. Each step builds on the one
// before, so it stops at the first failure.
func (c *canary) runSeason(userID string) {
	cleanup, err := loadCanaryData()
	if err != nil {
		c.step("scratch data loads", func() (string, error) { return "", err })
		return
	}
	defer cleanup()

	bot := &Bot{cfg: c.cfg}
	d := newCanaryDiscord(c.api)
	organizer := []string{c.cfg.OrganizerRoleID}
	battler := []string{c.cfg.BattlerRoleID}

	// Look the canary user up for real, so the signup runs against their true roles.
	var member *discordgo.Member
	if !c.step("canary user is a member of the server", func() (string, error) {
		m, err := c.api.GuildMember(c.cfg.GuildID, userID)
		if err != nil {
			return "", fmt.Errorf("cannot read user %s in the server: %w\nSet CANARY_USER_ID to someone who is in the test server", userID, err)
		}
		member = m
		return "", nil
	}) {
		return
	}

	signupWant := "Thanks for signing up as a Battler"
	for _, r := range member.Roles {
		if r == c.cfg.BattlerRoleID {
			signupWant = "already signed up as a Battler"
		}
	}
	slash := func(roles []string, uid, name string, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
		i := canaryCommand(uid, roles, name, opts...)
		i.GuildID = c.cfg.GuildID
		return i
	}

	steps := []struct {
		name, want string
		run        func() error
	}{
		{"/signup battler", signupWant, func() error {
			bot.handleSignup(d, slash(member.Roles, userID, "signup", canarySub("battler")))
			return nil
		}},
		{"/league close-signups", "Signups for the current league have been closed", func() error {
			bot.handleLeague(d, slash(organizer, userID, "league", canarySub("close-signups")))
			return nil
		}},
		{"/round new", "review these round pairings", func() error {
			bot.handleRound(d, slash(organizer, userID, "round", canarySub("new")))
			return nil
		}},
		{"/round post", "Round 1 activated", func() error {
			bot.handleRound(d, slash(organizer, userID, "round", canarySub("post")))
			return nil
		}},
		{"/round check", "unreported bounty matches", func() error {
			bot.handleRound(d, slash(organizer, userID, "round", canarySub("check")))
			return nil
		}},
		{"/result for every table", "", func() error { return c.reportEveryTable(bot, d, slash, battler) }},
		{"/round close", "Round 1 closed", func() error {
			bot.handleRound(d, slash(organizer, userID, "round", canarySub("close")))
			return nil
		}},
		{"/league new-season", "is now open", func() error {
			bot.handleLeague(d, slash(organizer, userID, "league", canarySub("new-season", canaryStr("start-date", "01-15-2099"))))
			return nil
		}},
	}
	for _, s := range steps {
		if !c.scenario(d, s.name, s.want, s.run) {
			fprintln(c.out, "        Later steps build on this one, so the season run stops here.")
			return
		}
	}
}

// reportEveryTable reports a bounty result for each non-bye table in round 1.
func (c *canary) reportEveryTable(bot *Bot, d *canaryDiscord,
	slash func([]string, string, string, ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate,
	battler []string) error {

	rounds, _ := botData.Season["rounds"].(map[string]interface{})
	round1, _ := rounds["1"].(map[string]interface{})
	pairings, _ := round1["pairings"].([]interface{})
	if len(pairings) == 0 {
		return fmt.Errorf("round 1 has no pairings to report")
	}
	reported := 0
	for _, raw := range pairings {
		p := raw.(map[string]interface{})
		if p["bye"].(bool) {
			continue
		}
		p1, p2 := p["player1"].(string), p["player2"].(string)
		before := len(d.replies)
		bot.handleResult(d, slash(battler, p1, "result",
			canaryUser("winner", p1), canaryUser("loser", p2), canaryStr("result", "2-1"), canaryBool("bounty", true)))
		if len(d.replies) != before+1 || !strings.Contains(d.replies[before], "Match Recorded Successfully") {
			return fmt.Errorf("table %v (%s v %s): replies were %q", p["table"], p1, p2, d.replies[before:])
		}
		reported++
	}
	if reported == 0 {
		return fmt.Errorf("round 1 had only a bye, so nothing was reported")
	}
	return nil
}

// ---------------------------------------------------------------------------
// the `canary` command

// runCanaryCommand is `go run . canary`. It returns the process exit code:
// 0 if every check passed, 1 if any failed, 2 if it could not start.
func runCanaryCommand() int {
	envFile := os.Getenv("ENV_FILE")
	if envFile == "" {
		envFile = ".env"
	}
	if err := loadEnvFile(envFile); err != nil {
		fprintln(os.Stderr, "canary:", err)
		return 2
	}
	cfg, err := loadConfig()
	if err != nil {
		fprintln(os.Stderr, "canary:", err)
		return 2
	}
	session, err := discordgo.New("Bot " + cfg.DiscordToken)
	if err != nil {
		fprintln(os.Stderr, "canary:", err)
		return 2
	}
	// The bot is not connected to the gateway, so tell the session who it is.
	// A failure here is reported by the first check.
	if me, err := session.User("@me"); err == nil {
		session.State.User = me
	}

	fmt.Printf("Canary for server %s using %s\n\n", cfg.GuildID, envFile)
	if failures := runCanary(liveDiscord{session}, cfg, os.Getenv("CANARY_USER_ID"), os.Stdout); failures > 0 {
		return 1
	}
	return 0
}

// fprintf and fprintln write to a report or the terminal. A failed write has
// nowhere useful to be reported, so the error is dropped.
func fprintf(w io.Writer, format string, args ...interface{}) { _, _ = fmt.Fprintf(w, format, args...) }
func fprintln(w io.Writer, args ...interface{})               { _, _ = fmt.Fprintln(w, args...) }
