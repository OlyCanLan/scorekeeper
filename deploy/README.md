# deploy

Files for running the bot on a Linux machine such as the Raspberry Pi 3 B+. The project README has the release process and the one-time install, and `botctl update` does the updating. This page covers what is in this folder and how to check it.

## Contents

| File | What it is |
|---|---|
| `olycanlan.service` | A systemd **user** unit. It runs the bot as an ordinary user, with no root needed for routine deploys. |
| `botctl` | An admin script for the running bot: start, stop, update, rollback, backup and safe data repair. |

The release binaries are built by `.github/workflows/release.yml`, not by anything in this folder.

## Where things live on the Pi

All paths are under the home directory of the user running the bot (`%h` in the unit file).

| Path | Contents |
|---|---|
| `~/.local/bin/olycanlan` | The bot binary, replaced on every deploy |
| `~/.local/bin/olycanlan.prev` | The previous binary, kept by `botctl update` for `botctl rollback` |
| `~/.local/share/olycanlan/backups/` | Timestamped copies of the four JSON files; the newest 10 are kept |
| `~/.config/olycanlan/env` | Token and Discord IDs (`chmod 600`). Same variables as `.env.example`. |
| `~/.local/share/olycanlan/data/` | Live JSON state: `metadata.json`, `players.json`, `matches.json`, `season.json` |
| `~/.config/systemd/user/olycanlan.service` | A copy of `olycanlan.service` |

A deploy replaces the binary (keeping the previous one as `olycanlan.prev`). Config and live data are never touched, though a backup copy of the data is taken first.

## Setup in short

1. As an admin, create the account and let its services outlive logins:
   ```
   sudo useradd --create-home olycanlan
   sudo loginctl enable-linger olycanlan
   ```
2. Log in as that user (`ssh`, not `su`) and create the folders and files listed above.
3. Copy `olycanlan.service` into `~/.config/systemd/user/`, then run `systemctl --user daemon-reload` and `systemctl --user enable olycanlan`.
4. Install the admin script: `install -m 755 deploy/botctl ~/.local/bin/botctl`. The data commands need `jq` (`sudo apt install jq`).
5. Install a release binary with `botctl update <tag>` and the service starts.

The exact commands are in the project README under "Installing on the Raspberry Pi" and "Updating".

## Day-to-day commands

`botctl` wraps the commands below. Run `botctl` with no arguments for the list.

```
botctl status                    # state, uptime, installed version, last log lines
botctl start | stop | restart    # restart stops (saving data) then starts
botctl logs -f                   # follow the logs; -n 100 for the last 100 lines
botctl update v1.0.1             # shows versions and asks to confirm; --yes skips the question
botctl update v1.0.1 --yes       # unattended: download, verify checksum, back up, swap binary, restart
botctl rollback                  # put the binary from before the last update back
botctl backup                    # copy the data files to backups/<timestamp>/
```

### Repairing data by hand

The bot keeps its data in memory and rewrites it at shutdown, so `botctl` stops the bot, takes a backup, changes a temp copy, shows you a diff, asks, and only then replaces the file and starts the bot again. Declining or any error leaves the file untouched.

```
botctl data find shannon                                       # every place a nickname, ID or match ID appears, with a path for each
botctl data set season rounds.1.pairings.0.reported true       # change one field
botctl data edit players                                       # open the file in $EDITOR
```

`data set` keeps each value's type: a string stays a string (Discord IDs are strings), a number must be a finite plain decimal, a boolean must be `true` or `false`. Where the existing value is `null`, only `true`, `false` and plain numbers of up to 15 digits change type; everything else is stored as a string. It refuses paths that don't exist. Use `/admin` commands in Discord when they cover the fix, because they keep the files consistent with each other. Use `botctl data` when they don't.

Notes on the data commands: they are tested against jq 1.8. On jq 1.6 (older Raspberry Pi OS) very long fractional numbers print with 17 digits and a number such as `1e400` is not refused; neither occurs in the current data. The Go bot escapes `&`, `<` and `>` in text (as `\u0026` and so on) and jq does not, so a nickname containing them shows as harmless noise in the diff. A path segment cannot contain a dot.

Without `botctl`, the plain commands still work:

```
systemctl --user status olycanlan
journalctl --user -u olycanlan -f
```

Settings can be overridden with `BOTCTL_SERVICE`, `BOTCTL_BIN`, `BOTCTL_DATA_DIR`, `BOTCTL_BACKUP_DIR`, `BOTCTL_REPO` (default `OlyCanLan/scorekeeper`) and `BOTCTL_HEALTH_WAIT` (seconds `update` waits before checking the service; default 5).

## Changing the unit

Edit `olycanlan.service` in the repo, copy it to `~/.config/systemd/user/` on the Pi, then run `systemctl --user daemon-reload` and `systemctl --user restart olycanlan`. A new binary alone doesn't pick up unit changes.

## Troubleshooting

- **`Failed to connect to bus` from `systemctl --user`:** the shell has no user session. Log in with `ssh` instead of `su` or `sudo -iu`.
- **The service stops after you log out, or doesn't start at boot:** lingering isn't enabled. Check with `loginctl show-user olycanlan | grep Linger`.
- **Exits immediately with an error about the env file or settings:** check that `~/.config/olycanlan/env` exists and that every required variable is filled in. The log line says which one is missing.
- **`Exec format error`:** the binary doesn't match the machine. `uname -m` prints `armv7l` for the `armv7` binary and `aarch64` for the `arm64` one.
- **Commands fail in Discord but the service looks healthy:** only one process can use a bot token. Make sure no other copy, such as a `go run` on another machine, is still running.
- **No output from `journalctl --user`:** the user may lack permission to read the journal. Try `sudo journalctl _SYSTEMD_USER_UNIT=olycanlan.service`.
