package main

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestMemberHasRole(t *testing.T) {
	member := &discordgo.Member{Roles: []string{"a", "b"}}
	tests := []struct {
		name    string
		member  *discordgo.Member
		allowed []string
		want    bool
	}{
		{"has one of the allowed roles", member, []string{"x", "b"}, true},
		{"has none of the allowed roles", member, []string{"x", "y"}, false},
		{"no allowed roles at all", member, nil, false},
		{"member with no roles", &discordgo.Member{}, []string{"a"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := memberHasRole(tc.member, tc.allowed); got != tc.want {
				t.Errorf("memberHasRole = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFilterActiveMatchesDropsLoggedAndVoided(t *testing.T) {
	matches := map[string]interface{}{
		"S01-001": map[string]interface{}{"status": "active"},
		"S01-002": map[string]interface{}{"status": "edited"},
		"S01-003": map[string]interface{}{"status": "logged"},
		"S01-004": map[string]interface{}{"status": "voided"},
		"S01-005": map[string]interface{}{"status": "archived"}, // archived is not logged/voided, so it stays
	}

	got := filterActiveMatches(matches)

	for _, id := range []string{"S01-001", "S01-002", "S01-005"} {
		if _, ok := got[id]; !ok {
			t.Errorf("%s should be kept", id)
		}
	}
	for _, id := range []string{"S01-003", "S01-004"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s should be dropped", id)
		}
	}
	if len(matches) != 5 {
		t.Error("the input map must not be modified")
	}
}

func TestOptionUserUsesTheLookedUpProfileAndFallsBackToTheID(t *testing.T) {
	opt := userOpt("player", "42")

	t.Run("profile found", func(t *testing.T) {
		d := newFakeDiscord()
		d.users["42"] = &discordgo.User{ID: "42", Username: "found"}
		if u := optionUser(d, opt); u.Username != "found" {
			t.Errorf("user = %+v, want the looked-up profile", u)
		}
	})
	t.Run("lookup fails", func(t *testing.T) {
		d := newFakeDiscord()
		d.failOn["User"] = errFake
		if u := optionUser(d, opt); u.ID != "42" {
			t.Errorf("user = %+v, want a user with just the ID 42", u)
		}
	})
}

func TestReplyEphemeralIsPrivate(t *testing.T) {
	d := newFakeDiscord()

	replyEphemeral(d, slashInteraction("1", nil, "drop"), "hello")

	if len(d.responses) != 1 {
		t.Fatalf("responses = %d, want 1", len(d.responses))
	}
	r := d.responses[0]
	if r.Type != discordgo.InteractionResponseChannelMessageWithSource || r.Data.Content != "hello" ||
		r.Data.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Errorf("response = %+v, want a private 'hello'", r)
	}
}

func TestReplyEphemeralDeferredEditsTheDeferredReply(t *testing.T) {
	d := newFakeDiscord()

	replyEphemeralDeferred(d, slashInteraction("1", nil, "league"), "done")

	if got := d.deferredReplies(); len(got) != 1 || got[0] != "done" {
		t.Errorf("deferred replies = %q, want [done]", got)
	}
}

func TestReplyHelpersSurviveDiscordErrors(t *testing.T) {
	d := newFakeDiscord()
	d.failOn["InteractionRespond"] = errFake
	d.failOn["InteractionResponseEdit"] = errFake

	// They log the failure and carry on; the point is that they do not panic.
	replyEphemeral(d, slashInteraction("1", nil, "drop"), "hello")
	replyEphemeralDeferred(d, slashInteraction("1", nil, "league"), "done")
}
