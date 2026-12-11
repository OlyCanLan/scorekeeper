package main

import "math/bits"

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
