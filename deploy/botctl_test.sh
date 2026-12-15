#!/usr/bin/env bash
# Tests for deploy/botctl. Run: bash deploy/botctl_test.sh
# Stub systemctl, journalctl, gh and uname go first on PATH, so no systemd,
# network or Raspberry Pi is needed. Every function named t_* is a test.
# shellcheck disable=SC2016 # editor snippets are meant to expand in the editor script, not here
set -u

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
BOTCTL=$HERE/botctl
ORIG_PATH=$PATH
FAILED=0
CURRENT=""
OUT=""
RC=0
IN=""
T=""
STUB=""

P1=125788378607255552 # Shannon
P2=226175837869703169 # Bob

fail() { echo "  FAIL [$CURRENT]: $*"; FAILED=$((FAILED + 1)); }
assert_eq() { [[ $2 == "$3" ]] || fail "$1: expected '$2', got '$3'"; }
assert_contains() { [[ $2 == *"$3"* ]] || fail "$1: expected to contain '$3', got: $2"; }
assert_not_contains() { [[ $2 != *"$3"* ]] || fail "$1: expected NOT to contain '$3', got: $2"; }
assert_rc() { [[ $RC -eq $2 ]] || fail "$1: expected exit $2, got $RC ($OUT)"; }
assert_called() { grep -q -- "$2" "$STUB/systemctl.log" 2>/dev/null || fail "$1: expected systemctl call '$2'"; }
assert_not_called() { ! grep -q -- "$2" "$STUB/systemctl.log" 2>/dev/null || fail "$1: unexpected systemctl call '$2'"; }
sum() { sha256sum < "$1" | cut -d' ' -f1; }
count() { find "$1" -mindepth 1 -maxdepth 1 | wc -l | tr -d ' '; }
nbackups() { if [[ -d $BOTCTL_BACKUP_DIR ]]; then count "$BOTCTL_BACKUP_DIR"; else echo 0; fi; }
backup_dir() { find "$BOTCTL_BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d | sort | tail -1; }

# Run botctl with $IN on stdin. Sets OUT (stdout+stderr) and RC.
run() { OUT=$("$BOTCTL" "$@" 2>&1 <<<"$IN"); RC=$?; }

# Write stdin to a file without a trailing newline, like the Go bot does.
write_json() { printf '%s' "$(cat)" > "$1"; }

make_stubs() {
  cat > "$STUB/systemctl" <<'EOF'
#!/usr/bin/env bash
echo "$*" >> "$STUB_DIR/systemctl.log"
shift # drop --user
case $1 in
  start|restart)
    [[ -z ${STUB_START_FAIL:-} ]] || exit 1
    if [[ -n ${STUB_DIES:-} ]]; then echo no > "$STUB_DIR/active"; else echo yes > "$STUB_DIR/active"; fi ;;
  stop) echo no > "$STUB_DIR/active" ;;
  is-active)
    case $(cat "$STUB_DIR/active") in
      yes) echo active ;;
      activating|deactivating) cat "$STUB_DIR/active"; exit 3 ;;
      *) echo inactive; exit 3 ;;
    esac ;;
  show) echo "Mon 2026-12-14 10:00:00 PST" ;;
  show-environment) [[ -z ${STUB_NO_BUS:-} ]] ;;
esac
EOF
  cat > "$STUB/journalctl" <<'EOF'
#!/usr/bin/env bash
echo "$*" >> "$STUB_DIR/journalctl.log"
echo "log line"
EOF
  cat > "$STUB/gh" <<'EOF'
#!/usr/bin/env bash
echo "gh $*" >> "$STUB_DIR/gh.log"
dir=.
pats=()
while (($#)); do
  case $1 in
    --dir) dir=$2; shift 2 ;;
    --pattern) pats+=("$2"); shift 2 ;;
    *) shift ;;
  esac
done
if [[ -n ${STUB_GH_FAIL:-} ]]; then echo "gh: HTTP 404" >&2; exit 1; fi
asset=""
for p in "${pats[@]}"; do
  [[ $p == SHA256SUMS ]] && continue
  echo "new-binary" > "$dir/$p"
  asset=$p
done
if [[ -n ${STUB_BAD_SUM:-} ]]; then
  printf '%064d  %s\n' 0 "$asset" > "$dir/SHA256SUMS"
else
  (cd "$dir" && sha256sum "$asset" > SHA256SUMS)
fi
EOF
  cat > "$STUB/uname" <<'EOF'
#!/usr/bin/env bash
if [[ ${1:-} == -m ]]; then echo "$STUB_ARCH"; else exec /usr/bin/uname "$@"; fi
EOF
  chmod +x "$STUB"/*
}

make_data() {
  local d=$BOTCTL_DATA_DIR
  write_json "$d/metadata.json" <<'EOF'
{
    "current_season": {
        "current_round": 1,
        "season": 8,
        "signups": false
    },
    "league": {
        "name": "Test League"
    }
}
EOF
  write_json "$d/players.json" <<'EOF'
{
    "metadata": {
        "last_updated": "2026-12-09T15:59:49Z"
    },
    "players": {
        "125788378607255552": {
            "discord_nickname": "Shannon",
            "historical_record": {
                "wins": 2
            }
        },
        "226175837869703169": {
            "discord_nickname": "Bob",
            "historical_record": {
                "wins": 0
            }
        }
    }
}
EOF
  write_json "$d/matches.json" <<'EOF'
{
    "archive": {
        "matches": {}
    },
    "current_season": {
        "matches": {
            "S08-001": {
                "bounty": false,
                "loser": "226175837869703169",
                "result": "2-1",
                "status": "logged",
                "winner": "125788378607255552"
            }
        }
    }
}
EOF
  write_json "$d/season.json" <<'EOF'
{
    "players": {
        "125788378607255552": {
            "wins": 1
        },
        "226175837869703169": {
            "wins": 0
        }
    },
    "rounds": {
        "1": {
            "pairings": [
                {
                    "bye": false,
                    "match_id": "S08-001",
                    "player1": "125788378607255552",
                    "player2": "226175837869703169",
                    "reported": false,
                    "result": "",
                    "table": 1,
                    "winner": ""
                }
            ]
        }
    }
}
EOF
}

setup() {
  T=$(mktemp -d)
  STUB=$T/stub
  mkdir -p "$STUB" "$T/bin" "$T/data" "$T/home"
  export STUB_DIR=$STUB HOME=$T/home
  export BOTCTL_BIN=$T/bin/olycanlan BOTCTL_DATA_DIR=$T/data
  export BOTCTL_BACKUP_DIR=$T/backups BOTCTL_HEALTH_WAIT=0 BOTCTL_REPO=Test/repo
  export STUB_ARCH=aarch64 EDITOR=true
  unset STUB_START_FAIL STUB_BAD_SUM STUB_DIES STUB_NO_BUS STUB_GH_FAIL
  PATH=$STUB:$ORIG_PATH
  IN=""
  make_stubs
  make_data
  echo yes > "$STUB/active"
}

teardown() { rm -rf "$T"; }

# ---- tests: service control ----

t_no_args_prints_usage() {
  run
  assert_rc "exit code" 2
  assert_contains "usage" "$OUT" "botctl start"
}

t_help_exits_zero() {
  run help
  assert_rc "exit code" 0
  assert_contains "usage" "$OUT" "Usage:"
}

t_unknown_command() {
  run frobnicate
  assert_rc "exit code" 2
  assert_contains "message" "$OUT" "unknown command 'frobnicate'"
}

t_start_stop_restart() {
  local v
  for v in start stop restart; do
    run "$v"
    assert_rc "$v exit code" 0
    assert_called "$v" "--user $v olycanlan"
  done
}

t_service_name_is_configurable() {
  BOTCTL_SERVICE=testunit run start
  assert_called "custom unit" "--user start testunit"
}

t_no_session_gives_ssh_hint() {
  export STUB_NO_BUS=1
  run start
  assert_rc "exit code" 1
  assert_contains "hint" "$OUT" "ssh"
  assert_not_called "no start attempted" "--user start"
}

t_status_active() {
  echo v1.0.0 > "$BOTCTL_BIN.version"
  run status
  assert_rc "exit code" 0
  assert_contains "state" "$OUT" "(active)"
  assert_contains "version" "$OUT" "v1.0.0"
  assert_contains "since" "$OUT" "Mon 2026-12-14"
  assert_contains "logs" "$OUT" "log line"
}

t_status_inactive_unknown_version() {
  echo no > "$STUB/active"
  run status
  assert_rc "exit code" 0
  assert_contains "state" "$OUT" "(inactive)"
  assert_contains "version" "$OUT" "unknown"
}

t_logs_defaults_and_options() {
  run logs
  assert_rc "default exit code" 0
  assert_contains "default lines" "$(cat "$STUB/journalctl.log")" "-n 50"
  : > "$STUB/journalctl.log"
  run logs -n 20 -f
  assert_not_contains "no default count" "$(cat "$STUB/journalctl.log")" "-n 50"
  assert_contains "-n" "$(cat "$STUB/journalctl.log")" "-n 20"
  assert_contains "-f" "$(cat "$STUB/journalctl.log")" "-f"
  assert_contains "unit" "$(cat "$STUB/journalctl.log")" "-u olycanlan"
}

t_logs_rejects_bad_count() {
  run logs -n abc
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "-n needs a number"
}

# ---- tests: backup ----

t_backup_copies_all_four_files() {
  run backup
  assert_rc "exit code" 0
  local dir
  dir=$(backup_dir)/
  local f
  for f in metadata players matches season; do
    assert_eq "$f copy" "$(sum "$BOTCTL_DATA_DIR/$f.json")" "$(sum "$dir$f.json")"
  done
  assert_contains "message" "$OUT" "backed up to"
}

t_backup_keeps_newest_ten() {
  local i
  for i in 01 02 03 04 05 06 07 08 09 10 11 12; do
    mkdir -p "$BOTCTL_BACKUP_DIR/20200101-0000$i"
  done
  run backup
  assert_rc "exit code" 0
  assert_eq "count" "10" "$(count "$BOTCTL_BACKUP_DIR")"
  [[ ! -d $BOTCTL_BACKUP_DIR/20200101-000001 ]] || fail "oldest backup should be pruned"
  [[ -d $BOTCTL_BACKUP_DIR/20200101-000012 ]] || fail "newest fixture should be kept"
}

t_backup_does_not_stop_the_service() {
  run backup
  assert_not_called "no stop" "--user stop"
}

t_backup_twice_in_a_second_keeps_both() {
  printf '#!/bin/sh\necho 20300101-000000\n' > "$STUB/date"
  chmod +x "$STUB/date"
  run backup
  run backup
  assert_rc "exit code" 0
  assert_eq "two folders" "2" "$(count "$BOTCTL_BACKUP_DIR")"
  [[ -d $BOTCTL_BACKUP_DIR/20300101-000000 ]] || fail "first folder"
  [[ -d $BOTCTL_BACKUP_DIR/20300101-000000-2 ]] || fail "second folder should get -2"
}

t_backup_prune_leaves_non_stamp_folders_alone() {
  local i
  mkdir -p "$BOTCTL_BACKUP_DIR/my-notes"
  for i in 01 02 03 04 05 06 07 08 09 10 11 12; do
    mkdir -p "$BOTCTL_BACKUP_DIR/20200101-0000$i"
  done
  run backup
  assert_rc "exit code" 0
  [[ -d $BOTCTL_BACKUP_DIR/my-notes ]] || fail "non-stamp folder should survive"
  assert_eq "ten stamped folders" "10" "$(find "$BOTCTL_BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d -name '[0-9]*' | wc -l | tr -d ' ')"
}

t_backup_prune_never_deletes_the_new_folder() {
  local i
  for i in 01 02 03 04 05 06 07 08 09 10 11; do
    mkdir -p "$BOTCTL_BACKUP_DIR/20990101-0000$i" # a clock that was ahead
  done
  run backup
  assert_rc "exit code" 0
  [[ $OUT == *"backed up to "* ]] || fail "no backup message"
  local dest=${OUT##*backed up to }
  [[ -d $dest ]] || fail "the new backup $dest should survive pruning"
}

t_backup_prune_ignores_stray_files() {
  local i
  mkdir -p "$BOTCTL_BACKUP_DIR"
  echo x > "$BOTCTL_BACKUP_DIR/stray.txt"
  for i in 01 02 03 04 05 06 07 08 09 10 11 12; do
    mkdir -p "$BOTCTL_BACKUP_DIR/20200101-0000$i"
  done
  run backup
  assert_rc "exit code" 0
  assert_eq "ten folders" "10" "$(find "$BOTCTL_BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d | wc -l | tr -d ' ')"
  [[ -f $BOTCTL_BACKUP_DIR/stray.txt ]] || fail "stray file should survive"
}

t_backup_missing_file_fails_cleanly() {
  rm "$BOTCTL_DATA_DIR/season.json"
  run backup
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "season.json not found"
  [[ ! -d $BOTCTL_BACKUP_DIR ]] || assert_eq "no folder created" "0" "$(count "$BOTCTL_BACKUP_DIR")"
}

# ---- tests: update and rollback ----

install_old_bin() {
  echo old-binary > "$BOTCTL_BIN"
  echo v0.9.0 > "$BOTCTL_BIN.version"
}

t_update_installs_and_restarts() {
  install_old_bin
  run update v1.0.1 --yes
  assert_rc "exit code" 0
  assert_eq "new binary" "new-binary" "$(cat "$BOTCTL_BIN")"
  assert_eq "previous kept" "old-binary" "$(cat "$BOTCTL_BIN.prev")"
  assert_eq "version" "v1.0.1" "$(cat "$BOTCTL_BIN.version")"
  assert_eq "previous version" "v0.9.0" "$(cat "$BOTCTL_BIN.prev.version")"
  [[ -x $BOTCTL_BIN ]] || fail "binary should be executable"
  assert_called "stopped" "--user stop olycanlan"
  assert_called "started" "--user start olycanlan"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
  assert_contains "gh tag" "$(cat "$STUB/gh.log")" "release download v1.0.1"
  assert_contains "gh repo" "$(cat "$STUB/gh.log")" "--repo Test/repo"
  assert_contains "gh asset" "$(cat "$STUB/gh.log")" "--pattern olycanlan-linux-arm64"
  assert_eq "backup taken" "1" "$(count "$BOTCTL_BACKUP_DIR")"
}

t_update_backup_failure_restarts_and_keeps_binary() {
  install_old_bin
  rm "$BOTCTL_DATA_DIR/season.json"
  run update v1.0.1 --yes
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "season.json not found"
  assert_called "stopped" "--user stop olycanlan"
  assert_called "started again" "--user start olycanlan"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
  assert_eq "binary untouched" "old-binary" "$(cat "$BOTCTL_BIN")"
}

t_update_works_with_no_existing_binary() {
  run update v1.0.1 --yes
  assert_rc "exit code" 0
  assert_eq "new binary" "new-binary" "$(cat "$BOTCTL_BIN")"
  [[ ! -e $BOTCTL_BIN.prev ]] || fail "no .prev expected on a first install"
}

t_update_picks_asset_by_architecture() {
  STUB_ARCH=armv7l run update v1.0.1 --yes
  assert_contains "armv7" "$(cat "$STUB/gh.log")" "olycanlan-linux-armv7"
  STUB_ARCH=x86_64 run update v1.0.1 --yes
  assert_contains "amd64" "$(cat "$STUB/gh.log")" "olycanlan-linux-amd64"
}

t_update_unsupported_architecture() {
  install_old_bin
  STUB_ARCH=riscv64 run update v1.0.1 --yes
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "no release binary for architecture 'riscv64'"
  assert_eq "binary untouched" "old-binary" "$(cat "$BOTCTL_BIN")"
}

t_update_checksum_mismatch_changes_nothing() {
  install_old_bin
  STUB_BAD_SUM=1 run update v1.0.1 --yes
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "checksum verification failed for olycanlan-linux-arm64; nothing was changed"
  assert_eq "binary untouched" "old-binary" "$(cat "$BOTCTL_BIN")"
  assert_not_called "service never stopped" "--user stop"
  assert_eq "service still active" "yes" "$(cat "$STUB/active")"
  [[ ! -d $BOTCTL_BACKUP_DIR ]] || fail "no backup before verification"
}

t_update_download_failure_changes_nothing() {
  install_old_bin
  STUB_GH_FAIL=1 run update v9.9.9 --yes
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "download of v9.9.9 failed"
  assert_not_called "service never stopped" "--user stop"
  assert_eq "binary untouched" "old-binary" "$(cat "$BOTCTL_BIN")"
}

t_update_asks_before_changing_anything() {
  install_old_bin
  IN="" run update v1.0.1
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "cancelled"
  assert_contains "prompt shown" "$OUT" "Update now?"
  assert_contains "shows target" "$OUT" "v1.0.1"
  assert_eq "binary untouched" "old-binary" "$(cat "$BOTCTL_BIN")"
  assert_not_called "no stop" "--user stop"
  IN=y run update v1.0.1
  assert_rc "confirmed exit code" 0
  assert_eq "binary replaced" "new-binary" "$(cat "$BOTCTL_BIN")"
}

t_update_needs_a_tag() {
  run update
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "usage: botctl update"
}

t_update_health_failure_points_to_rollback() {
  install_old_bin
  export STUB_DIES=1
  run update v1.0.1 --yes
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "rollback"
  assert_eq "new binary stays" "new-binary" "$(cat "$BOTCTL_BIN")"
  assert_eq "no extra restart" "1" "$(grep -c -- '--user start' "$STUB/systemctl.log")"
}

t_update_start_failure_does_not_start_twice_and_keeps_backup() {
  install_old_bin
  export STUB_START_FAIL=1
  run update v1.0.1 --yes
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "could not start olycanlan"
  assert_eq "one start attempt" "1" "$(grep -c -- '--user start' "$STUB/systemctl.log")"
  assert_eq "update keeps its backup" "1" "$(nbackups)"
}

t_rollback_start_failure_does_not_start_twice() {
  install_old_bin
  echo older > "$BOTCTL_BIN.prev"
  export STUB_START_FAIL=1
  run rollback
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "could not start olycanlan"
  assert_eq "one start attempt" "1" "$(grep -c -- '--user start' "$STUB/systemctl.log")"
}

t_update_install_failure_restores_previous_binary() {
  install_old_bin
  printf '#!/bin/sh\nexit 1\n' > "$STUB/install"
  chmod +x "$STUB/install"
  run update v1.0.1 --yes
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "install failed; previous binary restored"
  assert_eq "binary restored" "old-binary" "$(cat "$BOTCTL_BIN")"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
}

t_rollback_without_previous_changes_nothing() {
  install_old_bin
  run rollback
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "nothing to roll back"
  assert_not_called "no stop" "--user stop"
  assert_eq "binary untouched" "old-binary" "$(cat "$BOTCTL_BIN")"
}

t_rollback_restores_previous() {
  install_old_bin
  run update v1.0.1 --yes
  run rollback
  assert_rc "exit code" 0
  assert_eq "binary" "old-binary" "$(cat "$BOTCTL_BIN")"
  assert_eq "version" "v0.9.0" "$(cat "$BOTCTL_BIN.version")"
  [[ ! -e $BOTCTL_BIN.prev ]] || fail ".prev should be consumed"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
}

# ---- tests: data find ----

t_find_by_nickname_ignores_case() {
  run data find shannon
  assert_rc "exit code" 0
  assert_contains "id" "$OUT" "$P1"
  assert_contains "player record" "$OUT" '"at": "players.'"$P1"'"'
  assert_contains "match as winner" "$OUT" '"at": "current_season.matches.S08-001"'
  assert_contains "pairing" "$OUT" '"at": "rounds.1.pairings.0"'
  assert_contains "season stats" "${OUT#*== season.json}" '"at": "players.'"$P1"'"'
  assert_not_contains "other player not listed as a needle" "$OUT" "######## $P2"
}

t_find_by_discord_id() {
  run data find "$P2"
  assert_rc "exit code" 0
  assert_contains "player record" "$OUT" '"at": "players.'"$P2"'"'
}

t_find_by_match_id() {
  run data find S08-001
  assert_rc "exit code" 0
  assert_contains "match" "$OUT" '"at": "current_season.matches.S08-001"'
  assert_contains "pairing" "$OUT" '"at": "rounds.1.pairings.0"'
}

t_find_without_players_file() {
  rm "$BOTCTL_DATA_DIR/players.json"
  run data find shannon
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "find: $BOTCTL_DATA_DIR/players.json not found"
}

t_find_players_file_without_players_key() {
  echo '{}' > "$BOTCTL_DATA_DIR/players.json"
  run data find shannon
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "nothing found for 'shannon'"
}

t_find_unknown_text() {
  run data find nobody
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "nothing found for 'nobody'"
}

t_find_does_not_stop_the_service() {
  run data find shannon
  assert_not_called "no stop" "--user stop"
  [[ ! -d $BOTCTL_BACKUP_DIR ]] || fail "find must not create backups"
}

t_data_rejects_unknown_subcommand() {
  run data frob
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "usage: botctl data"
}

# ---- tests: data edit and set ----

# jq assertion against the live data file: assert_jq <file> <filter>
assert_jq() { jq -e "$2" "$BOTCTL_DATA_DIR/$1.json" >/dev/null 2>&1 || fail "$1.json: expected $2"; }

make_editor() { # make_editor <shell snippet using $1 as the file>
  printf '#!/usr/bin/env bash\n%s\n' "$1" > "$T/editor.sh"
  chmod +x "$T/editor.sh"
  export EDITOR=$T/editor.sh
}

t_set_boolean_applies_after_confirmation() {
  IN=y run data set season rounds.1.pairings.0.reported true
  assert_rc "exit code" 0
  assert_contains "diff shown" "$OUT" '-                    "reported": false,'
  assert_jq season '.rounds["1"].pairings[0].reported == true'
}

t_set_number_stays_a_number() {
  IN=y run data set season rounds.1.pairings.0.table 3
  assert_rc "exit code" 0
  assert_jq season '.rounds["1"].pairings[0].table == 3'
}

t_set_string_stays_a_string_even_if_numeric() {
  IN=y run data set season rounds.1.pairings.0.winner "$P1"
  assert_rc "exit code" 0
  assert_jq season '.rounds["1"].pairings[0].winner == "'"$P1"'"'
}

t_set_resolves_object_keys_that_look_like_numbers() {
  IN=y run data set players players."$P1".historical_record.wins 5
  assert_rc "exit code" 0
  assert_jq players '.players["'"$P1"'"].historical_record.wins == 5'
}

t_set_missing_path_changes_nothing() {
  local before
  before=$(sum "$BOTCTL_DATA_DIR/season.json")
  IN=y run data set season rounds.1.pairings.0.typo true
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "no such path"
  assert_contains "names the real file" "$OUT" "set failed; $BOTCTL_DATA_DIR/season.json left unchanged"
  assert_eq "file unchanged" "$before" "$(sum "$BOTCTL_DATA_DIR/season.json")"
}

t_set_rejects_wrong_type() {
  local before
  before=$(sum "$BOTCTL_DATA_DIR/season.json")
  IN=y run data set season rounds.1.pairings.0.table abc
  assert_rc "number exit code" 1
  assert_contains "number message" "$OUT" "expected a number"
  IN=y run data set season rounds.1.pairings.0.reported maybe
  assert_rc "boolean exit code" 1
  assert_contains "boolean message" "$OUT" "expected true or false"
  IN=y run data set season rounds.1.pairings.0 x
  assert_rc "object exit code" 1
  assert_contains "object message" "$OUT" "set a single field"
  assert_eq "file unchanged" "$before" "$(sum "$BOTCTL_DATA_DIR/season.json")"
}

t_set_same_value_is_no_change() {
  IN=y run data set season rounds.1.pairings.0.table 1
  assert_rc "exit code" 0
  assert_contains "message" "$OUT" "no changes"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
  assert_eq "one start" "1" "$(grep -c -- '--user start' "$STUB/systemctl.log")"
  [[ ! -d $BOTCTL_BACKUP_DIR ]] || assert_eq "no backup" "0" "$(count "$BOTCTL_BACKUP_DIR")"
}

t_set_number_field_rejects_non_finite_values() {
  local before v
  before=$(sum "$BOTCTL_DATA_DIR/season.json")
  for v in nan infinity 1e400 0x10 " 7"; do
    IN=y run data set season rounds.1.pairings.0.table "$v"
    assert_rc "exit code for '$v'" 1
    assert_contains "message for '$v'" "$OUT" "expected a number"
    assert_eq "file unchanged for '$v'" "$before" "$(sum "$BOTCTL_DATA_DIR/season.json")"
  done
  IN=y run data set season rounds.1.pairings.0.table 2.5
  assert_rc "2.5 exit code" 0
  assert_jq season '.rounds["1"].pairings[0].table == 2.5'
  IN=y run data set season rounds.1.pairings.0.table -3
  assert_rc "-3 exit code" 0
  assert_jq season '.rounds["1"].pairings[0].table == -3'
  IN=y run data set season rounds.1.pairings.0.table 1e2
  assert_rc "1e2 exit code" 0
  assert_jq season '.rounds["1"].pairings[0].table == 100'
}

make_pending_null() {
  local out
  out=$(jq --indent 4 '.rounds.pending = null' "$BOTCTL_DATA_DIR/season.json")
  printf '%s' "$out" > "$BOTCTL_DATA_DIR/season.json"
}

t_set_null_field_infers_safely() {
  local before
  make_pending_null
  IN=y run data set season rounds.pending true
  assert_rc "true exit code" 0
  assert_jq season '.rounds.pending == true'
  make_pending_null
  IN=y run data set season rounds.pending 7
  assert_rc "7 exit code" 0
  assert_jq season '.rounds.pending == 7 and (.rounds.pending|type) == "number"'
  make_pending_null
  IN=y run data set season rounds.pending 123456789012345678901
  assert_rc "id exit code" 0
  assert_jq season '.rounds.pending == "123456789012345678901"'
  make_pending_null
  IN=y run data set season rounds.pending hello
  assert_rc "hello exit code" 0
  assert_jq season '.rounds.pending == "hello"'
  make_pending_null
  before=$(sum "$BOTCTL_DATA_DIR/season.json")
  IN=y run data set season rounds.pending '{}'
  assert_rc "object exit code" 1
  assert_contains "object message" "$OUT" "set a single field"
  IN=y run data set season rounds.pending '[1]'
  assert_rc "array exit code" 1
  assert_contains "array message" "$OUT" "set a single field"
  assert_eq "file unchanged" "$before" "$(sum "$BOTCTL_DATA_DIR/season.json")"
}

t_set_declined_leaves_file_and_restarts_service() {
  local before
  before=$(sum "$BOTCTL_DATA_DIR/season.json")
  IN=n run data set season rounds.1.pairings.0.reported true
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "cancelled"
  assert_eq "file unchanged" "$before" "$(sum "$BOTCTL_DATA_DIR/season.json")"
  assert_called "stopped" "--user stop olycanlan"
  assert_eq "one start" "1" "$(grep -c -- '--user start' "$STUB/systemctl.log")"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
}

t_activating_service_is_stopped_for_a_change() {
  local state
  for state in activating deactivating; do
    : > "$STUB/systemctl.log"
    echo "$state" > "$STUB/active"
    IN=y run data set season rounds.1.pairings.0.reported true
    assert_rc "$state exit code" 0
    assert_called "$state stopped" "--user stop olycanlan"
    assert_called "$state started again" "--user start olycanlan"
    make_data
  done
}

t_edit_trailing_newline_only_is_no_change() {
  make_editor 'echo >> "$1"'
  IN=y run data edit players
  assert_rc "exit code" 0
  assert_contains "message" "$OUT" "no changes"
}

t_edit_reformatted_file_shows_only_the_real_change() {
  make_editor 'jq --indent 2 ".players[\"$P1\"].discord_nickname = \"Shannon2\"" "$1" > "$1.x" && mv "$1.x" "$1"'
  export P1
  IN=y run data edit players
  assert_rc "exit code" 0
  assert_contains "new value" "$OUT" '+            "discord_nickname": "Shannon2",'
  assert_not_contains "no format noise" "$OUT" '"metadata": {'
  assert_eq "format kept" "4 spaces" "$(grep -q '^    "metadata"' "$BOTCTL_DATA_DIR/players.json" && echo '4 spaces')"
}

t_edit_sorts_keys_like_the_bot() {
  make_editor 'sed -i "s/\"name\": \"Test League\"/\"zebra\": 1, \"aardvark\": 2, \"name\": \"Test League\"/" "$1"'
  IN=y run data edit metadata
  assert_rc "exit code" 0
  assert_jq metadata '(.league | keys_unsorted) == (.league | keys)'
  assert_jq metadata '.league.zebra == 1 and .league.aardvark == 2'
}

t_rollback_removes_stale_prev_version() {
  echo old-binary > "$BOTCTL_BIN.prev"
  echo stale > "$BOTCTL_BIN.prev.version"
  run rollback
  assert_rc "exit code" 0
  [[ ! -e $BOTCTL_BIN.prev.version ]] || fail "stale prev.version should be gone"
}

t_update_removes_stale_prev_version() {
  echo old-binary > "$BOTCTL_BIN"
  echo stale > "$BOTCTL_BIN.prev.version"
  run update v1.0.1 --yes
  assert_rc "exit code" 0
  [[ ! -e $BOTCTL_BIN.prev.version ]] || fail "stale prev.version should be gone"
}

t_set_takes_a_backup_first() {
  IN=y run data set season rounds.1.pairings.0.reported true
  assert_eq "one backup" "1" "$(count "$BOTCTL_BACKUP_DIR")"
  local dir
  dir=$(backup_dir)/
  assert_contains "backup holds the old value" "$(cat "${dir}season.json")" '"reported": false'
}

t_service_started_only_if_it_was_running() {
  echo no > "$STUB/active"
  IN=y run data set season rounds.1.pairings.0.reported true
  assert_rc "exit code" 0
  assert_not_called "no stop" "--user stop"
  assert_not_called "no start" "--user start"
  assert_eq "still stopped" "no" "$(cat "$STUB/active")"
}

t_set_mistyped_path_stops_nothing_and_backs_up_nothing() {
  IN=y run data set season rounds.1.pairings.0.typo true
  assert_rc "exit code" 1
  assert_not_called "no stop" "--user stop"
  [[ ! -d $BOTCTL_BACKUP_DIR ]] || assert_eq "no backup" "0" "$(count "$BOTCTL_BACKUP_DIR")"
}

t_declined_change_leaves_no_backup() {
  IN=n run data set season rounds.1.pairings.0.reported true
  assert_rc "exit code" 1
  [[ ! -d $BOTCTL_BACKUP_DIR ]] || assert_eq "no backup" "0" "$(count "$BOTCTL_BACKUP_DIR")"
}

t_applied_change_keeps_one_backup() {
  IN=y run data set season rounds.1.pairings.0.reported true
  assert_eq "one backup" "1" "$(count "$BOTCTL_BACKUP_DIR")"
}

t_set_does_not_leave_temp_files_behind() {
  IN=y run data set season rounds.1.pairings.0.reported true
  assert_eq "only the four files" "4" "$(count "$BOTCTL_DATA_DIR")"
}

t_set_rejects_unknown_file_name() {
  IN=y run data set frob a b
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "unknown data file 'frob'"
}

t_edit_applies_editor_change() {
  make_editor 'sed -i "s/Shannon/Shannon2/" "$1"'
  IN=y run data edit players
  assert_rc "exit code" 0
  assert_jq players '.players["'"$P1"'"].discord_nickname == "Shannon2"'
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
  assert_eq "applied edit keeps one backup" "1" "$(nbackups)"
}

t_edit_failing_editor_restarts_service() {
  local before
  before=$(sum "$BOTCTL_DATA_DIR/players.json")
  make_editor 'exit 3'
  IN=y run data edit players
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "editor failed (exit 3)"
  assert_eq "file unchanged" "$before" "$(sum "$BOTCTL_DATA_DIR/players.json")"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
  assert_eq "one start" "1" "$(grep -c -- '--user start' "$STUB/systemctl.log")"
  assert_eq "failed edit keeps no backup" "0" "$(nbackups)"
}

t_set_failing_install_cleans_up_and_restarts() {
  local before
  before=$(sum "$BOTCTL_DATA_DIR/season.json")
  # a partial write, as a full disk would leave
  printf '#!/bin/sh\nfor a; do last=$a; done\necho partial > "$last"\nexit 1\n' > "$STUB/install"
  chmod +x "$STUB/install"
  IN=y run data set season rounds.1.pairings.0.reported true
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "could not write"
  assert_eq "file unchanged" "$before" "$(sum "$BOTCTL_DATA_DIR/season.json")"
  assert_eq "only the four files" "4" "$(count "$BOTCTL_DATA_DIR")"
  [[ ! -e $BOTCTL_DATA_DIR/season.json.botctl-new ]] || fail "partial .botctl-new should be removed"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
  assert_eq "failed set keeps no backup" "0" "$(nbackups)"
}

t_signal_during_edit_restarts_service() {
  # The editor makes a real change, so without the signal botctl would ask
  # "apply?" and end differently.
  make_editor 'sed -i "s/Shannon/Shannon2/" "$1"; kill -TERM $PPID; sleep 1'
  IN=y run data edit players
  assert_rc "exit code" 143
  assert_not_contains "did not reach the no-change path" "$OUT" "no changes"
  assert_not_contains "did not reach the prompt" "$OUT" "apply?"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
  assert_eq "one start" "1" "$(grep -c -- '--user start' "$STUB/systemctl.log")"
  assert_eq "start comes after stop" "stop start" "$(grep -o -E -- 'stop|start' "$STUB/systemctl.log" | tr '\n' ' ' | sed 's/ $//')"
  assert_contains "players.json untouched" "$(cat "$BOTCTL_DATA_DIR/players.json")" '"Shannon"'
}

t_hup_with_unwritable_stderr_still_restarts_service() {
  make_editor 'sed -i "s/Shannon/Shannon2/" "$1"; kill -HUP $PPID; sleep 1'
  OUT=$("$BOTCTL" data edit players 2>/dev/full <<<"y"); RC=$?
  assert_rc "exit code" 129
  assert_not_contains "did not reach the no-change path" "$OUT" "no changes"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
  assert_eq "one start" "1" "$(grep -c -- '--user start' "$STUB/systemctl.log")"
  assert_eq "start comes after stop" "stop start" "$(grep -o -E -- 'stop|start' "$STUB/systemctl.log" | tr '\n' ' ' | sed 's/ $//')"
}

t_edit_invalid_json_is_rejected() {
  local before
  before=$(sum "$BOTCTL_DATA_DIR/players.json")
  make_editor 'echo "garbage" >> "$1"'
  IN=y run data edit players
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "not valid JSON"
  assert_eq "file unchanged" "$before" "$(sum "$BOTCTL_DATA_DIR/players.json")"
  assert_eq "service active" "yes" "$(cat "$STUB/active")"
  assert_eq "invalid edit keeps no backup" "0" "$(nbackups)"
}

t_edit_changed_top_level_keys_is_rejected() {
  local before
  before=$(sum "$BOTCTL_DATA_DIR/players.json")
  make_editor 'jq "del(.metadata)" "$1" > "$1.x" && mv "$1.x" "$1"'
  IN=y run data edit players
  assert_rc "exit code" 1
  assert_contains "message" "$OUT" "top-level keys changed"
  assert_eq "file unchanged" "$before" "$(sum "$BOTCTL_DATA_DIR/players.json")"
  assert_eq "key change keeps no backup" "0" "$(nbackups)"
}

t_unchanged_file_survives_a_jq_round_trip_byte_for_byte() {
  # Guards the file format: jq --indent 4 plus no trailing newline must
  # reproduce what the Go bot writes, or every set would show noise.
  local f
  for f in metadata players matches season; do
    IN=y run data set "$f" "$(jq -r 'paths(scalars) | map(tostring) | join(".")' "$BOTCTL_DATA_DIR/$f.json" | head -1)" \
      "$(jq -r 'first(paths(scalars) as $p | getpath($p))' "$BOTCTL_DATA_DIR/$f.json")"
    assert_contains "$f round trip" "$OUT" "no changes"
  done
}

# ---- runner ----
for fn in $(declare -F | awk '{print $3}' | grep '^t_'); do
  CURRENT=$fn
  echo "$fn"
  setup
  "$fn"
  teardown
done
if ((FAILED)); then
  echo "$FAILED assertion(s) failed"
  exit 1
fi
echo "all tests passed"
