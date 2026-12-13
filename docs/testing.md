# Testing without touching production

There are three ways to check the bot, from fastest to most realistic. None of
them needs the production server.

| | Needs a token? | Talks to Discord? | Takes |
|---|---|---|---|
| `go test ./...` | No | No (a fake) | seconds |
| `DRY_RUN=true` | Yes | Reads only | as long as you like |
| `go run . canary` | Yes (test server) | Reads only | about a minute |

## 1. `go test ./...`

Runs every handler against a fake Discord. No network, no token, no setup.
This is the one to run before every commit.

```
go test ./...                  # everything
go test -run TestName ./...    # one test
go test -race -shuffle=on ./...  # what CI runs, plus random order
```

Each handler test checks three things: what the user was told, which Discord
calls were made, and what was saved to disk. The tests copy a fixture stage from
`testing/` into a temporary folder, so your real data is never touched.

The suite also covers dry-run mode, the canary itself (against the fake), the
config loader, the slash-command schema, and the save/recovery code.

If a test fails, the message says what was expected and what happened. Run just
that test with `-run` and `-v` to see the log lines.

## 2. Dry-run mode

Runs the real bot, connected to a real Discord server, but never changes
anything there.

```
DRY_RUN=true DATA_DIR=.data go run .
```

- **Passes through:** lookups (members, users, channels) and replies to the
  person who ran the command.
- **Logged and skipped:** role changes, channel posts, message edits and DMs.
  Each shows up as `[dry-run] would ...` in the terminal, with made-up message
  IDs so flows like `/result` still finish.
- **Not skipped:** saving the JSON files. Always set `DATA_DIR` as well, or the
  bot rewrites the tracked files in `site/data`.
- **Size limits:** a post that Discord would refuse (message over 2000
  characters, more than 25 embed fields, and so on) is logged as
  `Discord would REJECT this` and returns an error, as Discord would.

`DRY_RUN` must be `true` or `false`. Anything else stops the bot at startup.

## 3. The canary

`go run . canary` is an automatic end-to-end check against a real test server.
Discord does not let a bot press its own slash commands, so the canary does not
"type" anything. It runs the real handlers with made-up commands, using real
lookups and dry-run writes.

```
ENV_FILE=.env.test go run . canary
```

Run it from the repo root. It exits with 0 if every check passed and 1 if any
failed (2 if it could not start), so it also works in a script.

**Part 1: server setup (read-only).** Each line is PASS or FAIL, and a FAIL
says how to fix it.

- the bot token is accepted
- `GUILD_ID` is set
- the four role IDs exist in the server
- the bot's role is above Battler, Jammer and the past-player role
  (Discord only lets a bot assign roles below its own)
- the four channel IDs exist, are in this server, and the bot can view, send
  and embed there (and ping @everyone in the season channel)
- the bot has Manage Roles
- the member list can be read (needs Server Members Intent)
- the registered slash commands match the code (start the bot once to
  register them)

**Part 2: a whole season, in dry run.** It copies the `testing/` fixtures into
a scratch folder (your real data is untouched), then runs: `/signup battler`,
`/league close-signups`, `/round new`, `/round post`, `/round check`,
`/result` for every table, `/round close` and `/league new-season`. After each
step it checks that the reply said the right thing and that nothing it posted
breaks Discord's size limits. It stops at the first failure, because each step
builds on the last. A handler that crashes is reported as a FAIL, not a crash.

Lines starting `[dry-run] would` show what the bot would have done in Discord.

**What it cannot check.** It cannot press real buttons or see how embeds look,
and it cannot prove Discord accepts a post beyond the documented size limits.
Try one or two real commands by hand after a big change.

### Setting up the test server

You need one secret, a bot token. Everything else is an ID.

1. **Make a separate bot.** In the Discord Developer Portal create a new
   application. Do not reuse the production bot.
2. On its **Bot** tab, click Reset Token and copy it (shown once). Turn on
   **Server Members Intent**.
3. On **OAuth2 > URL Generator** tick the scopes `bot` and
   `applications.commands`, and the permissions View Channels, Send Messages,
   Embed Links, Mention Everyone and Manage Roles. Open the URL to invite the
   bot to the test server.
4. In the test server, create the Battler, Jammer, Organizer and past-player
   roles and the admin, bounty, matches and season channels. In Server
   Settings > Roles, drag the bot's role **above** Battler, Jammer and the
   past-player role.
5. Turn on Developer Mode (User Settings > Advanced), then right-click each
   server, role and channel and choose Copy ID.
6. Copy `.env.example` to `.env.test` and fill it in. `.env.test` is gitignored.
   Never commit a token. If one leaks, use Reset Token in the portal.
7. Register the slash commands once: start the bot, wait for it to connect,
   then stop it.
   ```
   mkdir -p .data
   cp testing/metadata_A_preseason.json .data/metadata.json
   cp testing/players_B_full.json .data/players.json
   cp testing/matches_A_empty.json .data/matches.json
   cp testing/season_B_signups.json .data/season.json
   ENV_FILE=.env.test DATA_DIR=.data go run .
   ```
8. Run the canary.

`DATA_DIR` needs all four files, and an empty file fails with
`unexpected end of JSON input`. Delete `.data` and copy the fixtures in again
whenever it gets strange. The bot rewrites those files each time it runs.

### Settings

| Variable | Meaning |
|---|---|
| `ENV_FILE` | which env file to load (default `.env`) |
| `DATA_DIR` | where the JSON files live (default `site/data`) |
| `DRY_RUN` | `true` to log Discord changes instead of making them |
| `CANARY_USER_ID` | a real server member for the canary to sign up (default: the bot) |

### Common failures

| Message | Fix |
|---|---|
| `bot's role is above the roles it assigns` fails | move the bot's role up in Server Settings > Roles |
| `server members can be listed` fails with 403 | turn on Server Members Intent in the Developer Portal |
| `slash commands are registered` fails | start the bot once (step 7) |
| `canary user is a member of the server` fails | set `CANARY_USER_ID` to someone in the test server |
| `cannot read fixture` | run from the repo root |
| `unexpected end of JSON input` | `DATA_DIR` has an empty or missing file |

## For people changing the code

- Handlers take the `Discord` interface (`discord.go`), not a
  `*discordgo.Session`. That is what lets the fake stand in for it.
- If you add a `Discord` method that changes the server, override it in
  `dryRunDiscord` (`dryrun.go`), or dry run will leak it to the real server.
  `dryrun_test.go` checks for this.
- Read user options with `optionUser(s, opt)`, not `opt.UserValue(s)`, which
  makes a hidden API call.
- Make new player records with `newSeasonPlayer` and `newHistoryPlayer`, so
  numbers are `float64` (handlers read them with `.(float64)`).
- Tests that use `newTestBot` share global state. Do not call `t.Parallel()`.
- Pairings are random, so tests check the rules, not exact tables.
