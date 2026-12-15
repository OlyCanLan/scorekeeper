# botctl: admin tool for the running bot

Date: 2026-12-15
Branch: `add-botctl` (stacked on `better-deploy`)

## Goal

A single shell script, `deploy/botctl`, that lets the admin manage the bot on the machine where it runs (the Raspberry Pi). It wraps the systemd user service from `deploy/olycanlan.service`, automates the update steps from the README, and gives a safe way to repair the JSON data by hand.

It is a bash script, not Go: it only drives `systemctl`, `journalctl`, `gh` and `jq`, so Go would add code without adding capability. No `.go` files change.

## Commands

```
botctl start | stop | restart
botctl status
botctl logs [-f] [-n N]
botctl update <tag> [--yes]
botctl rollback
botctl backup
botctl data find <text>
botctl data edit <file>
botctl data set <file> <path> <value>
```

`<file>` is one of `metadata`, `players`, `matches`, `season`.

### Service control

`start`, `stop` and `restart` wrap `systemctl --user <verb> olycanlan`. `stop` and `restart` wait for the service to exit, so the bot's save-on-SIGTERM has finished before anything else touches the data.

`status` prints the active state, uptime, the installed version and the last 5 log lines.

The installed version comes from `<bin>.version`, which `update` writes (the bot has no `--version` flag). `rollback` moves `<bin>.prev.version` back. `status` prints `unknown` when the file is absent.

`logs` wraps `journalctl --user -u olycanlan`. The default is the last 50 lines, `-n N` changes that, and `-f` follows.

### update

`botctl update <tag>`, for example `botctl update v1.0.1`:

1. Choose the release asset from `uname -m`: `aarch64` is `olycanlan-linux-arm64`, `armv7l` is `olycanlan-linux-armv7`, `x86_64` is `olycanlan-linux-amd64`. Any other value is an error.
2. `gh release download <tag> --repo $BOTCTL_REPO` the asset and `SHA256SUMS` into a temp dir.
3. Verify with `sha256sum --ignore-missing -c SHA256SUMS`. A mismatch aborts before the service is touched.
4. Run `backup`.
5. Stop the service.
6. Move the current binary to `<bin>.prev`.
7. `install -m 755` the new binary.
8. Start the service.
9. After a few seconds, check the service is still `active`. If not, print that and suggest `botctl rollback`. The new binary stays in place.

Without `--yes`, `update` shows the current and target versions and asks for confirmation first.

### rollback

Stops the service, moves `<bin>.prev` back over the binary, and starts the service. It refuses, changing nothing, when there is no `.prev` file.

### backup

Copies the four JSON files from the data dir into `$BOTCTL_BACKUP_DIR/<timestamp>/` and keeps the newest 10 folders. It does not stop the bot: the bot writes each file atomically (temp file plus rename), so a copy never sees a half-written file.

## botctl data

The data files are keyed by Discord IDs (18-digit snowflakes), and one fact such as a match result lives in several places (`matches.json`, a pairing and the player stats in `season.json`). `data` makes manual repair easier than editing by hand in a text editor, and safer.

### find (read-only, does not stop the bot)

`botctl data find <text>` accepts a nickname (case-insensitive), a Discord ID or a match ID like `S08-012`.

- Nickname or ID: print the matching player ID, the record from `players.json`, and that player's pairings and matches from `season.json` and `matches.json`.
- Match ID: print the match from `matches.json` and the pairing from `season.json`, so every place a fix must touch is visible.

### edit and set

`botctl data edit <file>` opens the file in `$EDITOR` (default `vi`). `botctl data set <file> <path> <value>` changes one field. The path is dotted. A segment is an array index only when the value at that point is an array; otherwise it is an object key (`players.<id>` and `rounds.1` are keys, `pairings.0` is an index), for example `season rounds.1.pairings.0.reported true`. `set` uses `jq`.

`set` refuses a path that does not already exist, so a typo cannot add a stray field. The new value takes the type of the existing value: a string stays a string even if it looks numeric (Discord IDs are strings), a number must parse as a finite plain decimal (`nan`, `infinity` and values too large for a float64 are refused), a boolean must be `true` or `false`. When the existing value is `null`, `true`/`false` become booleans, a plain number of up to 15 digits becomes a number, text starting with `{` or `[` is refused, and anything else (including longer digit strings, so Discord IDs stay strings) is stored as a string. A path that holds an object or array is refused. The bot reads numbers as `float64`, so a changed type would panic a handler. Files are written back with 4-space indent and no trailing newline, exactly as the bot writes them.

Both go through one safety wrapper:

1. Record whether the service is running, then stop it. The bot holds the data in memory and rewrites it on every change and at shutdown, so a hand edit made while it runs would be lost.
2. Run `backup`.
3. Apply the change to a temp copy of the file.
4. Validate: the temp file is valid JSON and has the same top-level keys as the original. The file shapes are an interface to the Hugo site, so this guards it.
5. Show a `diff` and ask `apply? [y/N]`.
6. On yes, replace the original with the temp file via `install`, keeping its mode. On no, or on any failure, the original is untouched.
7. Start the service again only if it was running before step 1.

## Configuration

Defaults match `deploy/olycanlan.service`. Environment variables override them.

| Variable | Default |
|---|---|
| `BOTCTL_SERVICE` | `olycanlan` |
| `BOTCTL_BIN` | `~/.local/bin/olycanlan` |
| `BOTCTL_DATA_DIR` | `~/.local/share/olycanlan/data` |
| `BOTCTL_BACKUP_DIR` | `~/.local/share/olycanlan/backups` |
| `BOTCTL_REPO` | `OlyCanLan/scorekeeper` |
| `BOTCTL_HEALTH_WAIT` | `5` (seconds before `update` checks the service) |

`OlyCanLan/scorekeeper` is the correct repo (confirmed; it matches `origin` and the module in `go.mod`). The README's `gh release download` example still names `NonDairyNeutrino/olycanlan`, which is stale. Correct it as part of the docs change below.

## Errors

- `set -euo pipefail`. Every failure prints a one-line reason and exits non-zero.
- Up-front checks for the tools each command needs (`systemctl`, `journalctl`, `gh`, `sha256sum`, `jq`), each only where used. A missing tool prints how to install it.
- If `systemctl --user` cannot reach the bus, print the README's hint: log in with `ssh`, not `su` or `sudo -iu`.
- Temp dirs are removed by a `trap`.
- If a step fails after the service was stopped, restart it when it was running before. The exception is a failed `update` health check, which leaves the new binary in place and points to `rollback`.

## Testing

- `deploy/botctl_test.sh`, plain bash. Stub `systemctl`, `journalctl` and `gh` scripts go first on `PATH`, and the `BOTCTL_*` variables point at a temp dir, so no Pi is needed.
- Cases:
  - checksum mismatch aborts before the service stops
  - `rollback` with no `.prev` refuses and changes nothing
  - `set` on a missing path leaves the file unchanged
  - `set` keeps boolean and number types
  - a rejected diff leaves the file unchanged
  - invalid JSON is rejected
  - the service restarts only if it was running before
  - `backup` keeps only the newest 10
- `shellcheck` over both files.
- One manual run with real `systemctl`, on the Pi or against a test unit.
- CI: add `shellcheck` and `botctl_test.sh` to `.github/workflows/go.yml` or a small new workflow.

## Docs

Add a `botctl` section to `deploy/README.md` (commands, `jq` requirement, install to `~/.local/bin`) and replace the manual `systemctl` and `gh` steps in the project README's "Updating" section with `botctl update`, which also removes the stale `NonDairyNeutrino/olycanlan` repo name.

## Out of scope

- Editing the env file or the unit file.
- Named repair operations such as `fix-match` (a Go subcommand reusing `saveFiles` could add these later if Discord's `/admin` commands are not enough).
- Windows.
