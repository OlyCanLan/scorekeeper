package main

import (
	"errors"
	"fmt"
	"math/bits"
	"math/rand/v2"
	"sort"
)

// minCostPerfectMatching pairs up every vertex at the lowest total cost.
// cost is a symmetric n×n matrix (n even). partner[i] is the vertex that
// vertex i is paired with, so partner[partner[i]] == i.
//
// It is dynamic programming over subsets. A subset of vertices is stored as
// a bitmask: bit i set means vertex i is already paired.
//
// TODO(#48): this fills the whole 2^n table bottom-up, including masks that
// can never be reached from mask 0. A memoized recursion from the empty mask
// would only visit reachable states, which may be faster and could use a map
// instead of a full array (raising the 22-vertex cap). Measure before
// changing; it must keep TestMatcherMatchesBruteForce passing. Goroutines were
// considered and rejected (memory, not time, is the limit). For a much larger
// league, replace this with Edmonds' blossom algorithm behind the same
// signature, checked against this DP. Do not use std000/mvm-go; it returns
// wrong answers.
func minCostPerfectMatching(cost [][]int64) []int {
	n := len(cost)
	full := 1<<n - 1 // the mask with every vertex paired
	const inf = int64(1) << 60

	// f[m] = the cheapest way to pair up every vertex NOT in m.
	// choice[m] = the partner picked for m's lowest unpaired vertex.
	f := make([]int64, full+1)
	choice := make([]int8, full+1)
	for m := range f {
		f[m] = inf
	}
	f[full] = 0 // nothing left to pair costs nothing

	// Fill the table from big masks down to small ones, so the larger mask
	// that f[m] depends on is always already computed.
	for m := full - 1; m >= 0; m-- {
		// An odd number of paired vertices can never be completed by adding pairs.
		if bits.OnesCount(uint(m))%2 == 1 {
			continue
		}

		// The lowest unpaired vertex must be paired with someone. Always
		// branching on it means each set of pairs is counted exactly once.
		i := bits.TrailingZeros(^uint(m))

		for j := i + 1; j < n; j++ {
			if m&(1<<j) != 0 {
				continue // j is already paired
			}
			next := m | 1<<i | 1<<j
			if f[next] == inf {
				continue // unreachable state; don't add to inf
			}
			if candidate := cost[i][j] + f[next]; candidate < f[m] {
				f[m] = candidate
				choice[m] = int8(j)
			}
		}
	}

	// Read the answer back, following the same path the table took.
	partner := make([]int, n)
	for m := 0; m != full; {
		i := bits.TrailingZeros(^uint(m))
		j := int(choice[m])
		partner[i] = j
		partner[j] = i
		m |= 1<<i | 1<<j
	}
	return partner
}

// byeID is the ID of the phantom opponent used to represent a bye.
const byeID = "BYE"

// havePlayed reports whether a and b have been paired before, checking both
// players' histories.
func havePlayed(a, b RoundPlayer) bool {
	for _, id := range a.Pairings {
		if id == b.ID {
			return true
		}
	}
	for _, id := range b.Pairings {
		if id == a.ID {
			return true
		}
	}
	return false
}

// Penalties added to a pairing's cost. They encode the league's priorities,
// from most to least important to avoid:
//
//	second bye  >  rematch  >  a big points mismatch
//
// Each penalty is larger than anything the tier below it can add up to in one
// round (at most 11 pairs, since the matcher is capped at 22 players), so a
// lower-priority problem is always accepted before a higher-priority one:
//   - a rematch costs as much as a points gap of about 1000, far beyond any
//     realistic standings spread, so it loses to any real mismatch
//   - a second bye costs more than 11 rematches (11 * 1,000,000), so it loses
//     to any number of rematches
const (
	rematchPenalty   int64 = 1_000_000
	secondByePenalty int64 = 100_000_000
)

// pairCost is how undesirable it is for a and b to play each other.
// Lower is better. It is symmetric: pairCost(a, b) == pairCost(b, a).
//
// It adds up three things:
//   - the squared points gap, so several small gaps beat one large one
//   - rematchPenalty if they have already played
//   - secondByePenalty if one of them is the phantom bye opponent and the
//     other has already had a bye. The phantom's points equal the lowest in
//     the field, so the gap term already makes the lowest-ranked player the
//     cheapest bye.
func pairCost(a, b RoundPlayer) int64 {
	gap := int64(a.Points - b.Points)
	cost := gap * gap

	if havePlayed(a, b) {
		cost += rematchPenalty
	}
	if (a.ID == byeID && b.ReceivedBye) || (b.ID == byeID && a.ReceivedBye) {
		cost += secondByePenalty
	}
	return cost
}

// Rematch names two players who have already met but are being paired again
// because no better arrangement existed.
type Rematch struct{ Player1, Player2 string }

// maxMatchVertices is the largest field the matcher handles, counting the
// phantom bye. Its table has 2^n entries, which is about 38 MB at 22.
const maxMatchVertices = 22

// pairRound pairs the players for a round. Players with similar points are
// paired together; rematches and repeat byes are avoided where possible.
//
// It returns one RoundPairing per table, in rank order, with the bye (if the
// field is odd) as the last table. Any rematch it was forced to allow is
// reported in the second return value so the caller can warn the organizer.
// The input slice is not modified. rng breaks ties between equal players, so
// a seeded rng gives reproducible pairings.
func pairRound(players []RoundPlayer, rng *rand.Rand) ([]RoundPairing, []Rematch, error) {
	if len(players) < 2 {
		return nil, nil, errors.New("need at least 2 active players to pair a round")
	}

	// Rank by points, highest first. Shuffling first and then sorting stably
	// makes ties break randomly (round 1 is all ties) but reproducibly.
	ranked := append([]RoundPlayer(nil), players...)
	rng.Shuffle(len(ranked), func(i, j int) { ranked[i], ranked[j] = ranked[j], ranked[i] })
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].Points > ranked[j].Points })

	// With an odd field, add a phantom opponent for the bye. Its points equal
	// the lowest in the field, so the bye is cheapest for the lowest-ranked player.
	if len(ranked)%2 == 1 {
		ranked = append(ranked, RoundPlayer{ID: byeID, Points: ranked[len(ranked)-1].Points})
	}

	n := len(ranked)
	if n > maxMatchVertices {
		return nil, nil, fmt.Errorf("too many players for the pairing engine (%d, max %d)", len(players), maxMatchVertices)
	}

	cost := make([][]int64, n)
	for i := range cost {
		cost[i] = make([]int64, n)
		for j := range cost[i] {
			if i != j {
				cost[i][j] = pairCost(ranked[i], ranked[j])
			}
		}
	}
	partner := minCostPerfectMatching(cost)

	// Turn the matching into tables, in rank order. The higher-ranked player
	// of each pair is Player1.
	var pairings []RoundPairing
	var rematches []Rematch
	var bye *RoundPairing
	for i := 0; i < n; i++ {
		j := partner[i]
		if j < i {
			continue // this pair was already handled from its other side
		}
		a, b := ranked[i], ranked[j]
		if b.ID == byeID {
			bye = &RoundPairing{Player1: a.ID, Bye: true}
			continue
		}
		if havePlayed(a, b) {
			rematches = append(rematches, Rematch{Player1: a.ID, Player2: b.ID})
		}
		pairings = append(pairings, RoundPairing{Table: len(pairings) + 1, Player1: a.ID, Player2: b.ID})
	}

	// The bye always takes the last table.
	if bye != nil {
		bye.Table = len(pairings) + 1
		pairings = append(pairings, *bye)
	}
	return pairings, rematches, nil
}
