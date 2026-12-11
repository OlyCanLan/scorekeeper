# Matchmaking: how `/round new` pairs players

This document explains how the bot decides who plays whom each round, why it works that way, and how to change it. The code is in `matchmaking.go`. The tests are `matcher_test.go`, `paircost_test.go` and `pairround_test.go`.

## The goal

The league aims for **fair, fun matches for everyone**. That gives three priorities, from most to least important to avoid:

1. A player getting a **second bye**.
2. A **rematch** (two players being paired again).
3. A **big points mismatch** between opponents.

Everything else follows from those. The bot does not try to crown a winner quickly, as a competitive Swiss tournament would. It tries to give every player a close match against someone new.

Players are ranked by `standings.points` only. Points already reward variety: `/round close` gives both players a `+3` bonus for a first meeting, so avoiding rematches and the points system push the same way.

## The idea in one paragraph

Treat the players as the vertices of a graph. Every possible pairing is an edge with a **cost** (how undesirable that match is). A round is a set of edges that touches every player exactly once. Of all such sets, pick the one with the **lowest total cost**. In graph theory this is a *minimum-weight perfect matching* on a general graph. The algorithm finds the true optimum, not an approximation, so the results are deterministic apart from tie-breaking.

## The cost of a pairing

`pairCost(a, b)` adds up three things:

| Term | Value | Why |
|---|---|---|
| Points gap | `(a.Points − b.Points)²` | Squaring makes several small gaps cheaper than one large gap, so mismatches are spread evenly. |
| Rematch | `+1,000,000` if they have played | Loses to any realistic points mismatch (it equals a single gap of about 1,000 points). |
| Second bye | `+100,000,000` if one is the bye and the other has had one | More than 11 rematches (11 × 1,000,000), so it loses to any number of rematches. |

The penalties are deliberately larger than anything the tier below can add up to in one round. At most 11 pairs fit in a round, because the matcher is capped at 22 players. So the ordering is strict: a lower-priority problem is always accepted before a higher-priority one.

Nothing is forbidden, only expensive. That is what makes "allow a rematch if there is no alternative" automatic, with no special case.

### Worked example

Four players: A (30 points), B (28), C (2), D (0). A and B have already played each other.

| Arrangement | Cost |
|---|---|
| A–B, C–D | 2² + 2² + 1,000,000 = 1,000,008 (rematch) |
| A–C, B–D | 28² + 28² = 1,568 |
| A–D, B–C | 30² + 26² = 1,576 |

The bot picks **A–C, B–D**. It prefers two 28-point mismatches to a rematch. The rematch arrangement costs about 600 times more.

### The bye is a phantom opponent

With an odd number of players, one player sits out. The code models this by adding a **phantom player** whose points equal the *lowest* in the field. Being "paired with the phantom" means getting the bye.

This needs no special rule for who gets the bye:
- The gap term makes the bye cheapest for the lowest-ranked player and most expensive for the leader.
- The second-bye penalty steers it away from anyone who has already had one.

If every remaining player has had a bye, someone still gets a second one (the cost is high, but the round is still produced).

## The matcher: dynamic programming over subsets

`minCostPerfectMatching(cost)` takes the cost matrix and returns each vertex's partner.

A set of vertices is stored as a **bitmask**: the integer Σ 2^i over members i. Bit `i` set means vertex `i` is already paired. Go's bit operators then act as set operations (`|` is union, `&` tests membership).

Define

```
f[m] = the cheapest way to pair up every vertex NOT in m
f[full] = 0                       (everything paired: nothing left to pay for)
```

To compute `f[m]`, take the **lowest unpaired vertex** `i`. It must be paired with someone, so try every other unpaired `j > i`:

```
f[m] = min over unpaired j > i of   cost[i][j] + f[m ∪ {i, j}]
```

Always choosing the *lowest* unpaired vertex is the key trick. Without it, the same set of pairs reached in a different order would be counted as different states. With it, the number of arrangements collapses from n! to 2^n states. Filling `f` from the biggest masks down to 0 means every `f[m ∪ {i, j}]` is already computed when it is needed. The partner that wins at each mask is remembered, and the answer is read back from mask 0 by following those choices.

Masks with an odd number of members can never be completed by adding pairs, so they are skipped.

### Tiny trace (n = 4)

Vertices 0–3, `full = 1111`. From `m = 0000`, vertex 0 can pair with 1, 2 or 3:

```
f[0000] = min( cost[0][1] + f[0011],      f[0011] = cost[2][3]
               cost[0][2] + f[0101],      f[0101] = cost[1][3]
               cost[0][3] + f[1001] )     f[1001] = cost[1][2]
```

That is exactly the three ways to pair four vertices.

### Limits

The table has 2^n entries. The matcher is capped at **22 vertices** (including the phantom bye if the field is odd), which is about 38 MB and ran in about 0.16 s on the development machine. So 22 players pair, and 23 players (24 vertices with the phantom) return an error. Each extra vertex doubles the table.

For a league well beyond 22 players, the right replacement is Edmonds' blossom algorithm (O(n³)) behind the same `minCostPerfectMatching` signature, checked against this DP. **Do not use `github.com/std000/mvm-go`.** When tested on 2026-12-10 it returned a suboptimal matching in about 15–20% of random cases (even at 4 vertices) and panicked on an internal assertion in some runs. See issue #48 for a cheaper optimization (memoizing reachable states only).

Goroutines were considered and rejected: the 22-vertex case is already fast, memory (not time) is the limit, and it would make the code harder to follow.

## `pairRound`: putting it together

`pairRound(players, rng)` returns `([]RoundPairing, []Rematch, error)`. It has no side effects: no Discord, no `botData`, no mutex. In order:

1. **Validate.** Fewer than 2 players is an error.
2. **Copy** the input so the caller's slice is never reordered.
3. **Rank.** Shuffle with `rng`, then stable-sort by points, highest first. Shuffling before a stable sort breaks ties randomly but *reproducibly*, which matters in round 1, when everyone has 0 points and every pairing costs the same.
4. **Add the phantom bye** if the count is odd.
5. **Check the cap.** More than 22 vertices is an error (this runs *after* adding the phantom).
6. **Build the cost matrix** with `pairCost` and **match**.
7. **Emit tables in rank order.** The higher-ranked player of each pair is `Player1`. Any pair that has already played is also listed in the returned `[]Rematch`. The bye, if any, always takes the last table.

`RoundPairing` is unchanged, so `season.json` and the Hugo site that reads it are unaffected. Rematch warnings are not stored. They exist only in the admin preview.

## How `/round new` uses it

In `main.go`, the handler for `/round new`:

1. Reads the active battlers and their points, wins, losses, `pairings` and `received_bye` from `season.json`.
2. Calls `pairRound` with a freshly seeded random source.
3. On an error (too few or too many players), replies to the admin with a message and releases the lock.
4. Saves the pairings as the `pending` round and shows the admin a preview. If any rematches were forced, the preview gets a **⚠️ Rematches (no alternative found)** field.
5. The organizer reviews and posts with `/round post`.

Two things this does **not** change: the "lone undefeated player ends the league" check still sorts by wins, and the points awarded in `/round close` are untouched.

### What counts as a rematch

A rematch means the two players were **assigned to each other** in an earlier round, using each player's `pairings` list, as the old code did. `/round close` awards its first-meeting bonus using the broader `opponents` list, which also includes non-bounty meetings. Two players who only met in a non-bounty match therefore count as never paired here. Changing that is a one-line decision about which list `/round new` reads into `RoundPlayer.Pairings`.

## Tuning the policy

All the league's priorities live in two constants and one formula in `matchmaking.go`.

- **Make rematches more or less acceptable:** change `rematchPenalty`. Squared gaps make the penalty comparable to a single gap of √penalty points, so at about 2,000 the bot would accept a rematch rather than pair players roughly 45 points apart. The tests need a value of about 2,000 or more.
- **Change how second byes rank:** change `secondByePenalty`. Keep it above `11 × rematchPenalty` if you want a second bye to lose to any number of rematches. `TestPairCostPolicyOrdering` checks exactly that.
- **Change how mismatches are weighed:** change the gap term in `pairCost`. Squared gaps spread mismatches evenly. A plain `|gap|` would allow one huge mismatch if it saved several small ones.

After any change, run `go test ./...`. The tests encode the priorities, so a failing test tells you which one you changed.

## Testing

All tests are plain `go test`, with no Discord and no files.

- `matcher_test.go`: the DP is compared against exhaustive search on 2,000 random cost matrices of up to 10 vertices. This cross-check is how the unsafe library above was caught.
- `paircost_test.go`: the cost grows with the gap, is symmetric, penalizes rematches and second byes, and obeys the policy ordering.
- `pairround_test.go`: whole-round properties.
  - Everyone is paired exactly once.
  - Similar points are paired together.
  - The bye goes to the lowest-ranked player without one and takes the last table.
  - Rematches are avoided when possible and reported when forced.
  - The same seed gives the same result, and round 1 varies across seeds.
  - The input is not mutated.
  - The 22-player cap is enforced.

Manual checks for the Discord side (the preview embed, the ⚠️ field and the error replies) are in `testing/TESTING_CHECKLIST.md` under `/round new`.
