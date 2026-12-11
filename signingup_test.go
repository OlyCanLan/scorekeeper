package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// seasonPlayer returns one player's entry from the loaded season data.
func seasonPlayer(t *testing.T, id string) map[string]interface{} {
	t.Helper()
	players := botData.Season["season_players"].(map[string]interface{})
	p, ok := players[id].(map[string]interface{})
	if !ok {
		t.Fatalf("no season player %q", id)
	}
	return p
}

func TestDropMarksBattlerDroppedAndSwapsRoles(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("1001", bot.cfg.BattlerRoleID)

	i := slashInteraction("1001", []string{bot.cfg.BattlerRoleID}, "drop")
	bot.handleDrop(d, i)

	// What the player was told.
	replies := d.ephemeralReplies()
	if len(replies) != 1 || !strings.Contains(replies[0], "You have been dropped as a Battler") {
		t.Errorf("replies = %q, want one 'dropped as a Battler' message", replies)
	}

	// Which Discord calls were made: battler role off, inactive role on.
	wantRemove := roleChange{testGuildID, "1001", bot.cfg.BattlerRoleID}
	if len(d.roleRemoves) != 1 || d.roleRemoves[0] != wantRemove {
		t.Errorf("role removes = %+v, want [%+v]", d.roleRemoves, wantRemove)
	}
	wantAdd := roleChange{testGuildID, "1001", bot.cfg.InactiveRoleID}
	if len(d.roleAdds) != 1 || d.roleAdds[0] != wantAdd {
		t.Errorf("role adds = %+v, want [%+v]", d.roleAdds, wantAdd)
	}

	// Organizers were told, in the admin channel, with the default reason.
	if len(d.sent) != 1 || d.sent[0].channelID != bot.cfg.AdminChannelID {
		t.Fatalf("sent = %+v, want one message to the admin channel", d.sent)
	}
	if !strings.Contains(d.sent[0].content, "No Reason Provided") {
		t.Errorf("admin message %q should say no reason was given", d.sent[0].content)
	}

	// In memory.
	p := seasonPlayer(t, "1001")
	if p["dropped"] != true || p["active"] != false {
		t.Errorf("player = dropped %v, active %v; want true, false", p["dropped"], p["active"])
	}

	// And on disk, in the temp data directory.
	saved, err := os.ReadFile(filepath.Join(dataDir, "season.json"))
	if err != nil {
		t.Fatalf("reading saved season.json: %v", err)
	}
	var season map[string]interface{}
	if err := json.Unmarshal(saved, &season); err != nil {
		t.Fatalf("saved season.json is not valid JSON: %v", err)
	}
	onDisk := season["season_players"].(map[string]interface{})["1001"].(map[string]interface{})
	if onDisk["dropped"] != true {
		t.Errorf("saved player dropped = %v, want true", onDisk["dropped"])
	}
}

func TestDropReportsGivenReasonToOrganizers(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("1002", bot.cfg.BattlerRoleID)

	i := slashInteraction("1002", []string{bot.cfg.BattlerRoleID}, "drop", stringOpt("reason", "moving house"))
	bot.handleDrop(d, i)

	if len(d.sent) != 1 || !strings.Contains(d.sent[0].content, "moving house") {
		t.Errorf("sent = %+v, want an admin message containing the reason", d.sent)
	}
}

func TestDropByNonParticipantIsRejectedWithoutChanges(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("9999") // in the server, but no battler or jammer role

	i := slashInteraction("9999", nil, "drop")
	bot.handleDrop(d, i)

	replies := d.ephemeralReplies()
	if len(replies) != 1 || !strings.Contains(replies[0], "already not an active participant") {
		t.Errorf("replies = %q, want the 'not an active participant' message", replies)
	}
	if len(d.roleAdds)+len(d.roleRemoves)+len(d.sent) != 0 {
		t.Errorf("a rejected drop must not touch Discord: adds %+v removes %+v sent %+v",
			d.roleAdds, d.roleRemoves, d.sent)
	}
	// An existing player is unaffected.
	if p := seasonPlayer(t, "1001"); p["dropped"] != false {
		t.Errorf("player 1001 dropped = %v, want false", p["dropped"])
	}
}
