package main

import (
	"fmt"
	"testing"
)

// pairKeys returns the set of "A-B" keys (ids sorted) for non-bye pairings.
func pairKeys(ps []RoundPairing) map[string]bool {
	keys := map[string]bool{}
	for _, p := range ps {
		if p.Bye {
			continue
		}
		a, b := p.Player1, p.Player2
		if a > b {
			a, b = b, a
		}
		keys[a+"-"+b] = true
	}
	return keys
}

func TestPairRoundEvenFieldPairsEveryoneOnce(t *testing.T) {
	players := []RoundPlayer{player("a", 40), player("b", 30), player("c", 20), player("d", 10), player("e", 5), player("f", 0)}
	pairings, rematches, err := pairRound(players, newRNG(1))
	if err != nil {
		t.Fatal(err)
	}
	if len(pairings) != 3 || len(rematches) != 0 {
		t.Fatalf("got %d pairings and %d rematches, want 3 and 0", len(pairings), len(rematches))
	}
	seen := map[string]int{}
	for i, p := range pairings {
		if p.Table != i+1 {
			t.Errorf("pairing %d has table %d", i, p.Table)
		}
		if p.Bye {
			t.Errorf("even field produced a bye: %+v", p)
		}
		seen[p.Player1]++
		seen[p.Player2]++
	}
	for _, p := range players {
		if seen[p.ID] != 1 {
			t.Errorf("player %s appears %d times", p.ID, seen[p.ID])
		}
	}
}

func TestPairRoundPairsSimilarPoints(t *testing.T) {
	players := []RoundPlayer{player("a", 30), player("b", 28), player("c", 2), player("d", 0)}
	pairings, _, err := pairRound(players, newRNG(1))
	if err != nil {
		t.Fatal(err)
	}
	keys := pairKeys(pairings)
	if !keys["a-b"] || !keys["c-d"] {
		t.Fatalf("expected a-b and c-d, got %v", keys)
	}
}

func TestPairRoundByeGoesToLowestRankedLast(t *testing.T) {
	players := []RoundPlayer{player("a", 30), player("b", 20), player("c", 10), player("d", 5), player("e", 0)}
	pairings, _, err := pairRound(players, newRNG(1))
	if err != nil {
		t.Fatal(err)
	}
	last := pairings[len(pairings)-1]
	if !last.Bye || last.Player1 != "e" || last.Player2 != "" {
		t.Fatalf("expected e to have the last-table bye, got %+v", last)
	}
	if last.Table != len(pairings) {
		t.Fatalf("bye table is %d, want %d", last.Table, len(pairings))
	}
	for _, p := range pairings[:len(pairings)-1] {
		if p.Bye {
			t.Fatalf("a bye appears before the last table: %+v", p)
		}
	}
}

func TestPairRoundByeSkipsPlayerWhoHadOne(t *testing.T) {
	e := player("e", 0)
	e.ReceivedBye = true
	players := []RoundPlayer{player("a", 30), player("b", 20), player("c", 10), player("d", 5), e}
	pairings, _, err := pairRound(players, newRNG(1))
	if err != nil {
		t.Fatal(err)
	}
	last := pairings[len(pairings)-1]
	if !last.Bye || last.Player1 != "d" {
		t.Fatalf("expected d (lowest without a bye) to get the bye, got %+v", last)
	}
}

func TestPairRoundAvoidsRematchWhenPossible(t *testing.T) {
	a, b := player("a", 30), player("b", 28)
	havePlayedEachOther(&a, &b)
	players := []RoundPlayer{a, b, player("c", 2), player("d", 0)}
	pairings, rematches, err := pairRound(players, newRNG(1))
	if err != nil {
		t.Fatal(err)
	}
	if len(rematches) != 0 {
		t.Fatalf("a legal arrangement exists but got rematches: %v", rematches)
	}
	if pairKeys(pairings)["a-b"] {
		t.Fatalf("a and b were paired again: %v", pairings)
	}
}

func TestPairRoundReportsForcedRematch(t *testing.T) {
	a, b := player("a", 10), player("b", 8)
	havePlayedEachOther(&a, &b)
	pairings, rematches, err := pairRound([]RoundPlayer{a, b}, newRNG(1))
	if err != nil {
		t.Fatal(err)
	}
	if len(pairings) != 1 || len(rematches) != 1 {
		t.Fatalf("got %d pairings and %d rematches, want 1 and 1", len(pairings), len(rematches))
	}
	r := rematches[0]
	if !((r.Player1 == "a" && r.Player2 == "b") || (r.Player1 == "b" && r.Player2 == "a")) {
		t.Fatalf("rematch names the wrong players: %+v", r)
	}
}

func TestPairRoundForcedSecondByeStillPairs(t *testing.T) {
	a, b, c := player("a", 10), player("b", 8), player("c", 6)
	a.ReceivedBye, b.ReceivedBye, c.ReceivedBye = true, true, true
	pairings, _, err := pairRound([]RoundPlayer{a, b, c}, newRNG(1))
	if err != nil {
		t.Fatal(err)
	}
	if len(pairings) != 2 || !pairings[1].Bye {
		t.Fatalf("expected one match and one bye, got %+v", pairings)
	}
}

func TestPairRoundSameSeedSameResult(t *testing.T) {
	players := make([]RoundPlayer, 8)
	for i := range players {
		players[i] = player(fmt.Sprintf("p%d", i), 0) // round 1: all tied
	}
	first, _, _ := pairRound(players, newRNG(42))
	second, _, _ := pairRound(players, newRNG(42))
	if fmt.Sprint(first) != fmt.Sprint(second) {
		t.Fatalf("same seed gave different pairings:\n%v\n%v", first, second)
	}
}

func TestPairRoundRoundOneVariesAcrossSeeds(t *testing.T) {
	players := make([]RoundPlayer, 8)
	for i := range players {
		players[i] = player(fmt.Sprintf("p%d", i), 0)
	}
	distinct := map[string]bool{}
	for seed := uint64(0); seed < 20; seed++ {
		ps, _, err := pairRound(players, newRNG(seed))
		if err != nil {
			t.Fatal(err)
		}
		distinct[fmt.Sprint(pairKeys(ps))] = true
	}
	if len(distinct) < 2 {
		t.Fatalf("20 seeds produced only %d distinct round-1 pairings", len(distinct))
	}
}

func TestPairRoundDoesNotMutateInput(t *testing.T) {
	players := []RoundPlayer{player("a", 1), player("b", 9), player("c", 5), player("d", 7)}
	if _, _, err := pairRound(players, newRNG(3)); err != nil {
		t.Fatal(err)
	}
	if players[0].ID != "a" || players[1].ID != "b" || players[2].ID != "c" || players[3].ID != "d" {
		t.Fatalf("pairRound reordered the caller's slice: %+v", players)
	}
}

func TestPairRoundTooFewPlayers(t *testing.T) {
	if _, _, err := pairRound(nil, newRNG(1)); err == nil {
		t.Error("0 players should be an error")
	}
	if _, _, err := pairRound([]RoundPlayer{player("a", 0)}, newRNG(1)); err == nil {
		t.Error("1 player should be an error")
	}
}

func TestPairRoundSizeCap(t *testing.T) {
	makePlayers := func(n int) []RoundPlayer {
		ps := make([]RoundPlayer, n)
		for i := range ps {
			ps[i] = player(fmt.Sprintf("p%d", i), i*3)
		}
		return ps
	}
	if _, _, err := pairRound(makePlayers(22), newRNG(1)); err != nil {
		t.Errorf("22 players should pair, got %v", err)
	}
	if _, _, err := pairRound(makePlayers(23), newRNG(1)); err == nil {
		t.Error("23 players (24 vertices with the bye) should be an error")
	}
}
