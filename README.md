# olycanlan
Discord bot to help manage the Olympia Canadian Highlander League

## Testing

You can test the bot without the production server. See [docs/testing.md](docs/testing.md) for `go test`, dry-run mode and the `canary` command.

## Running and Deploying

The bot is a single Go program (`package main`). It reads its settings from environment variables and keeps its state in four JSON files.

### Configuration
Copy `.env.example` to `.env` for local runs. Set `ENV_FILE` to load a different file instead, which is how the service below points at `~/.config/olycanlan/env`.

| Variable | Purpose |
|---|---|
| `DISCORD_TOKEN`, `GUILD_ID` | Bot token and server |
| `BATTLER_ID`, `JAMMER_ID`, `ORGANIZER_ID`, `INACTIVE_ID` | Role IDs |
| `ADMIN_CHNL_ID`, `BOUNTY_CHNL_ID`, `MATCHES_CHNL_ID`, `SEASON_CHNL_ID` | Channel IDs |
| `DATA_DIR` (optional) | Folder holding `metadata.json`, `players.json`, `matches.json` and `season.json`. Defaults to `site/data`, relative to where the bot is started. |

Running the bot rewrites the data files. For local testing, copy a stage from `testing/` into a git-ignored folder and set `DATA_DIR` to it.

### Releasing
Push a version tag and the `Release` workflow builds the binaries and attaches them to a GitHub Release:

```
git tag v1.0.0
git push origin v1.0.0
```

It publishes three binaries, plus `SHA256SUMS`. Pick the one that matches `uname -m` on the target machine:

| `uname -m` | Binary | Used for |
|---|---|---|
| `armv7l` | `olycanlan-linux-armv7` | Raspberry Pi 3 B+ running 32-bit Raspberry Pi OS |
| `aarch64` | `olycanlan-linux-arm64` | Raspberry Pi 3 B+ running 64-bit Raspberry Pi OS |
| `x86_64` | `olycanlan-linux-amd64` | Ordinary Linux PCs and servers |
| (Windows, 64-bit) | `olycanlan-windows-amd64.exe` | Windows PCs, for local testing or running the bot there |

The Pi 3 B+ can run either OS, so check `uname -m` before downloading. The armv7 binary only runs on a 32-bit OS.

On Windows there is no systemd unit. Put the `.exe` in a folder with a `.env` file (or set the variables yourself) and run it from that folder in a terminal. Closing the window with Ctrl+C makes it save its data before exiting.

### Installing on the Raspberry Pi (one time)
The bot runs as a systemd **user** service, so routine deploys need no `sudo`. Use a dedicated account (here `olycanlan`) rather than a personal login, so the bot doesn't run with anyone's shell access and files.

As an admin, once:
```
sudo useradd --create-home olycanlan
sudo loginctl enable-linger olycanlan     # start at boot, keep running after logout
```

Then log in as that user (for example `ssh olycanlan@<pi>`, or give it your SSH key). `su` or `sudo -iu` often leaves out the session setup that `systemctl --user` needs, so use a real login. From a checkout of this repo:
```
mkdir -p ~/.local/bin ~/.config/olycanlan ~/.config/systemd/user ~/.local/share/olycanlan/data
cp .env.example ~/.config/olycanlan/env       # then fill in the values
chmod 600 ~/.config/olycanlan/env
cp site/data/*.json ~/.local/share/olycanlan/data/    # starting state
cp deploy/olycanlan.service ~/.config/systemd/user/
install -m 755 deploy/botctl ~/.local/bin/botctl
systemctl --user daemon-reload
systemctl --user enable olycanlan
```

`botctl`'s data commands need `jq` (`sudo apt install jq`). The binary itself is installed with `botctl update <tag>` in the next section. If the unit file changes in a later release, copy it again and run `systemctl --user daemon-reload`.

### Updating
`botctl` does the update in one step and needs no `sudo`. Only one copy of the bot can use a token at a time, so it stops the service before swapping the binary.

```
botctl update v1.0.1          # shows installed and target versions, asks "Update now? [y/N]"
botctl update v1.0.1 --yes    # same, without the question (for scripts)
botctl logs -f                # watch the logs
```

It picks the right binary for the machine, verifies it against `SHA256SUMS`, backs up the data files, keeps the old binary, restarts the service and checks it is still running. To go back: `botctl rollback`. Stopping the service sends SIGTERM, and the bot saves its data before exiting. The first time, `botctl update` also starts the service, since `enable` alone doesn't. See `deploy/README.md` for the other commands. If the unit file changes in a later release, copy it again and run `systemctl --user daemon-reload`.

### Data and the website
The Hugo site reads the same JSON files, and they are committed to `trunk`. The unit file keeps live data in `~/.local/share/olycanlan/data`, apart from the code. If the site should keep updating, point `DATA_DIR` at the `site/data` folder of a git checkout that the existing commit-and-push job watches. The same user owns it, so no extra permissions are needed. Deploying a new binary doesn't touch that folder.

## Function List
- **Match Reporting.** Intake messages from a channel, parse the match participants, the match record, and match type (bounty, non-bounty first, non-bounty repeated). Assign points to match participants.
  - Ideal scenario is it would write these results to a publically viewable spreadsheet (e.g. google sheet) that can also maintain long term win/loss records of players, deck archetypes, etc.
- **Round Pairings.** Assign pairings every two weeks (every other Monday) based on current league record using typical tournament logic. Post in a channel the pairings (ideally with tags for players). Send reminder in channel a few days before round finish for unreported matches. Add ability to drop a player from the league and re-asdign pairings.
- **Manage League Signups.** Intake signups (no system currently, emotes?) for league. For participants gather/maintain decklists (possible to QA for points??). 
- **General League Announcements.** Including semi-regular point announcement, and standings at the end. Winner(s) announcement. Share decklists once league is finished.

## Slash Commands Heirarchy
Finished 🟩 | Developed 🟨 | Nonstarted 🟥

### **PLAYER COMMANDS**


#### `/result` 🟨

**Required Roles:** Battler & Jammer  
**Description:**  Records a completed match result. Collects winner, loser, record, type (bounty/non-bounty) and generates a matchID. Adds match to matches data. NEEDS to write some data to pairings (reported, matchID, winner, etc)

---

#### `/signup battler` 🟩

**Description:**  Registers the command giver as a Battler for the current season and assigns the correct role. Usable only while signups are OPEN.

---

#### `/signup jammer` 🟩

**Description:**  Registers the command giver as a Jammer for the current season and assigns the correct role.

---

#### `/signup decklist` 🟩

**Required Roles:** Battler  
**Description:**  Stores or updates the Battler's submitted decklist for the season. Pings organizer to review for point spread.

---

#### `/drop` 🟩

**Required Roles:** Battler & Jammer
**Description:**  Removes a player from the current season. Indicates in their player data that they are inactive for future rounds.

---

### **ADMIN COMMANDS**

#### `/league open-signups` 🟩
**Description:**  Opens league registration, enabling player signups and updating system state to allow role assignment and enrollment actions.

---

#### `/league close-signups` 🟩
**Description:**  Closes league registration, disabling player signups and updating system state to allow role assignment and enrollment actions.

---

#### `/league new-season` 🟩
**Description:**  Initializes a new season. Clears current season match history, resets player roles, makes new season announcement.

---

#### `/round new` 🟨
**Description:**  Generates pairings for the next round using current standings, assigns matchups and byes, and writes round structure to season data. 

---

#### `/round post` 🟨
**Description:**  Publishes round and matches info in matchups channel. Separated from `/round new` to allow for QA.

---

#### `/round close` 🟨
**Description:**  Closes the currently active round. How does it handle un-reported matches?

---

#### `/round reminder` 🟨
**Description:**  Publishes a reminder for all unreported/incomplete matches in the active round

---

#### `/admin match-edit` 🟩
**Description:**  Allows revision of a match's data using its matchID. Potential to edit original message (NEED TO ADD MSGID to /RESULT). Changes status to "edited"

---

#### `/admin match-delete` 🟩
**Description:**  Removes a match from the matches data using its matchID. Changes status to "voided"

---

#### `/admin player-signup` 🟩
**Description:**  Admin verion of the signup command. Allows selection of battler/jammer

---

#### `/admin player-drop` 🟩
**Description:**  Drops a player from the current league season

---

#### `/admin player-points` 🟩
**Description:**  Manually adjusts league points to a player

---

#### `/admin player-info` 🟩
**Description:**  Replies with a players role, current record, decklist, match history?
