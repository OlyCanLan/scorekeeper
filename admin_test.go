package main

import (
	"strings"
	"testing"
)

func TestAdminPlayerDropDropsTheChosenPlayer(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("1003", bot.cfg.JammerRoleID) // the player being dropped
	// 1003 is a battler in the fixture's season data; the role in Discord is
	// what handleAdminPlayerDrop checks, and it names the role in the reply.

	organizerRoles := []string{bot.cfg.OrganizerRoleID}
	i := slashInteraction("org-1", organizerRoles, "admin",
		subcommand("player-drop", userOpt("player", "1003")))
	bot.handleAdmin(d, i)

	replies := d.ephemeralReplies()
	if len(replies) != 1 || !strings.Contains(replies[0], "<@1003> has been dropped as a Jammer") {
		t.Errorf("replies = %q, want a 'dropped as a Jammer' message about 1003", replies)
	}
	// The role change is for the chosen player, not for the organizer who ran it.
	wantRemove := roleChange{testGuildID, "1003", bot.cfg.JammerRoleID}
	if len(d.roleRemoves) != 1 || d.roleRemoves[0] != wantRemove {
		t.Errorf("role removes = %+v, want [%+v]", d.roleRemoves, wantRemove)
	}
	if p := seasonPlayer(t, "1003"); p["dropped"] != true || p["active"] != false {
		t.Errorf("player 1003 = dropped %v, active %v; want true, false", p["dropped"], p["active"])
	}
	if len(d.sent) != 1 || !strings.Contains(d.sent[0].content, "admin-dropped") {
		t.Errorf("sent = %+v, want one admin-drop announcement", d.sent)
	}
}

func TestAdminCommandsAreRefusedForNonOrganizers(t *testing.T) {
	bot := newTestBot(t, midSeason)
	d := newFakeDiscord()
	d.addMember("1003", bot.cfg.BattlerRoleID)

	// A battler, not an organizer, tries to drop someone else.
	i := slashInteraction("1001", []string{bot.cfg.BattlerRoleID}, "admin",
		subcommand("player-drop", userOpt("player", "1003")))
	bot.handleAdmin(d, i)

	replies := d.ephemeralReplies()
	if len(replies) != 1 || !strings.Contains(replies[0], "Only admins/organizers") {
		t.Errorf("replies = %q, want the organizers-only refusal", replies)
	}
	if len(d.roleAdds)+len(d.roleRemoves)+len(d.sent) != 0 {
		t.Error("a refused admin command must not touch Discord")
	}
	if p := seasonPlayer(t, "1003"); p["dropped"] != false {
		t.Errorf("player 1003 dropped = %v, want false", p["dropped"])
	}
}
