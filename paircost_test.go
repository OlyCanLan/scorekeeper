package main

import "testing"

// player builds a RoundPlayer with the given id and points.
func player(id string, points int) RoundPlayer { return RoundPlayer{ID: id, Points: points} }

// havePlayedEachOther records a past pairing on both sides.
func havePlayedEachOther(a, b *RoundPlayer) {
	a.Pairings = append(a.Pairings, b.ID)
	b.Pairings = append(b.Pairings, a.ID)
}

func TestPairCostGrowsWithPointsGap(t *testing.T) {
	near := pairCost(player("a", 10), player("b", 12))
	far := pairCost(player("a", 10), player("c", 40))
	if !(near < far) {
		t.Fatalf("a small gap (%d) should cost less than a big gap (%d)", near, far)
	}
}

func TestPairCostPrefersSeveralSmallGapsOverOneBig(t *testing.T) {
	// squared gaps: two gaps of 10 must beat one gap of 20 plus one of 0
	two := 2 * pairCost(player("a", 0), player("b", 10))
	one := pairCost(player("a", 0), player("b", 20)) + pairCost(player("c", 5), player("d", 5))
	if !(two < one) {
		t.Fatalf("two small gaps (%d) should cost less than one big gap (%d)", two, one)
	}
}

func TestPairCostIsSymmetric(t *testing.T) {
	a, b := player("a", 3), player("b", 20)
	if pairCost(a, b) != pairCost(b, a) {
		t.Fatalf("pairCost(a,b)=%d but pairCost(b,a)=%d", pairCost(a, b), pairCost(b, a))
	}
	a.ReceivedBye = true
	bye := player(byeID, 3)
	if pairCost(a, bye) != pairCost(bye, a) {
		t.Fatalf("bye cost is not symmetric")
	}
}

func TestPairCostPenalizesRematch(t *testing.T) {
	a, b := player("a", 10), player("b", 10)
	fresh := pairCost(a, b)
	havePlayedEachOther(&a, &b)
	if !(pairCost(a, b) > fresh) {
		t.Fatalf("a rematch (%d) should cost more than a first meeting (%d)", pairCost(a, b), fresh)
	}
}

func TestPairCostRematchSeenFromOneSideOnly(t *testing.T) {
	// real data should be symmetric, but be robust if only one side recorded it
	a, b := player("a", 10), player("b", 10)
	a.Pairings = []string{"b"}
	if !(pairCost(a, b) > pairCost(player("a", 10), player("b", 10))) {
		t.Fatalf("rematch recorded only on a's side was not penalized")
	}
	if pairCost(a, b) != pairCost(b, a) {
		t.Fatalf("one-sided rematch made pairCost asymmetric")
	}
}

func TestPairCostByeFavoursLowestRankedPlayer(t *testing.T) {
	// the phantom bye sits at the lowest points in the field (here 0)
	bye := player(byeID, 0)
	top := pairCost(player("top", 30), bye)
	low := pairCost(player("low", 2), bye)
	if !(low < top) {
		t.Fatalf("bye for the low player (%d) should cost less than for the leader (%d)", low, top)
	}
}

func TestPairCostPenalizesSecondBye(t *testing.T) {
	bye := player(byeID, 0)
	first := player("a", 5)
	second := player("a", 5)
	second.ReceivedBye = true
	if !(pairCost(second, bye) > pairCost(first, bye)) {
		t.Fatalf("a second bye (%d) should cost more than a first bye (%d)", pairCost(second, bye), pairCost(first, bye))
	}
}

// The league's priorities, most important to avoid first:
// second bye > rematch > big points mismatch.
func TestPairCostPolicyOrdering(t *testing.T) {
	const maxPairs = 11 // the matcher is capped at 22 players

	// a rematch loses to even a huge points mismatch (a 200-point gap)
	rematchA, rematchB := player("a", 10), player("b", 10)
	havePlayedEachOther(&rematchA, &rematchB)
	rematch := pairCost(rematchA, rematchB)
	hugeMismatch := pairCost(player("c", 0), player("d", 200))
	if !(rematch > hugeMismatch) {
		t.Errorf("a rematch (%d) should cost more than a 200-point mismatch (%d)", rematch, hugeMismatch)
	}

	// a second bye loses to every pair in a full round being a rematch
	repeatBye := player("e", 5)
	repeatBye.ReceivedBye = true
	secondBye := pairCost(repeatBye, player(byeID, 5))
	if !(secondBye > maxPairs*rematch) {
		t.Errorf("a second bye (%d) should cost more than %d rematches (%d)", secondBye, maxPairs, maxPairs*rematch)
	}
}
