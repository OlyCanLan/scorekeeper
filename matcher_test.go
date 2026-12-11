package main

import (
	"math/rand/v2"
	"testing"
)

// bruteMinCost tries every perfect matching and returns the cheapest total.
// It is slow but obviously correct, so it is the referee for the DP matcher.
func bruteMinCost(cost [][]int64, used []bool) int64 {
	first := -1
	for k := range used {
		if !used[k] {
			first = k
			break
		}
	}
	if first == -1 {
		return 0
	}
	used[first] = true
	best := int64(1) << 60
	for j := first + 1; j < len(used); j++ {
		if used[j] {
			continue
		}
		used[j] = true
		if v := cost[first][j] + bruteMinCost(cost, used); v < best {
			best = v
		}
		used[j] = false
	}
	used[first] = false
	return best
}

func newRNG(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, seed+1)) }

func TestMatcherMatchesBruteForce(t *testing.T) {
	rng := newRNG(1)
	for trial := 0; trial < 2000; trial++ {
		n := 2 * (1 + rng.IntN(5)) // 2, 4, 6, 8 or 10 vertices
		cost := make([][]int64, n)
		for i := range cost {
			cost[i] = make([]int64, n)
		}
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				c := rng.Int64N(1000)
				if rng.IntN(4) == 0 {
					c += 100000 // a "rematch"-sized penalty
				}
				cost[i][j], cost[j][i] = c, c
			}
		}

		partner := minCostPerfectMatching(cost)
		if len(partner) != n {
			t.Fatalf("trial %d: got %d partners for %d vertices", trial, len(partner), n)
		}
		var got int64
		for i, j := range partner {
			if j < 0 || j >= n || j == i || partner[j] != i {
				t.Fatalf("trial %d: partner list is not a valid matching: %v", trial, partner)
			}
			if i < j {
				got += cost[i][j]
			}
		}
		if want := bruteMinCost(cost, make([]bool, n)); got != want {
			t.Fatalf("trial %d: matcher cost %d, brute force cost %d", trial, got, want)
		}
	}
}

func TestMatcherTwoVertices(t *testing.T) {
	got := minCostPerfectMatching([][]int64{{0, 7}, {7, 0}})
	if len(got) != 2 || got[0] != 1 || got[1] != 0 {
		t.Fatalf("got %v, want [1 0]", got)
	}
}
