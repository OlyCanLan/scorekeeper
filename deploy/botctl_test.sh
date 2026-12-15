#!/usr/bin/env bash
# Tests for deploy/botctl. Run: bash deploy/botctl_test.sh
# Stub systemctl, journalctl, gh and uname go first on PATH, so no systemd,
# network or Raspberry Pi is needed. Every function named t_* is a test.
# shellcheck disable=SC2034 # used by tests added in later tasks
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
    if [[ -n ${STUB_DIES:-} ]]; then echo no > "$STUB_DIR/active"; else echo yes > "$STUB_DIR/active"; fi ;;
  stop) echo no > "$STUB_DIR/active" ;;
  is-active)
    if [[ $(cat "$STUB_DIR/active") == yes ]]; then echo active; else echo inactive; exit 3; fi ;;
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
  unset STUB_BAD_SUM STUB_DIES STUB_NO_BUS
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
  run logs -n 20 -f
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
  assert_contains "message" "$OUT" "checksum mismatch"
  assert_eq "binary untouched" "old-binary" "$(cat "$BOTCTL_BIN")"
  assert_not_called "service never stopped" "--user stop"
  assert_eq "service still active" "yes" "$(cat "$STUB/active")"
  [[ ! -d $BOTCTL_BACKUP_DIR ]] || fail "no backup before verification"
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
  assert_contains "season stats" "$OUT" '"at": "players.'"$P1"'"'
  assert_not_contains "other player not listed as a needle" "$OUT" "######## $P2"
}

t_find_by_discord_id() {
  run data find "$P2"
  assert_rc "exit code" 0
  assert_contains "nickname" "$OUT" "Bob"
}

t_find_by_match_id() {
  run data find S08-001
  assert_rc "exit code" 0
  assert_contains "match" "$OUT" '"at": "current_season.matches.S08-001"'
  assert_contains "pairing" "$OUT" '"at": "rounds.1.pairings.0"'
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
