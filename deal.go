package main

import (
	"math"
	"math/rand/v2"
	"slices"
)

// The level of a word: 0 = its set has no levels, 1 easy, 2 normal, 3 hard.
var levelNames = []string{"easy", "normal", "hard"}

// mixShares are the average shares of the selected levels, the easiest first. "even" has equal shares,
// "natural" the shares that the levels have in the selected sets.
var mixShares = map[string]map[int][]float64{
	"natural": {},
	"easier":  {2: {70, 30}, 3: {50, 30, 20}},
	"even":    {},
	"harder":  {2: {30, 70}, 3: {20, 30, 50}},
}

// themeLimit: at most 3 cards of one theme on 5×5, and the same share on other fields.
func themeLimit(cards int) int { return (3*cards + 24) / 25 }

const (
	usedRank    = 1000    // more than the themes of any card
	similarRank = 1000000 // a similar word is on the field: worse than a card of an earlier game
)

// deal takes n cards for a new game and marks them as used.
//
// Each card gets its level by chance with the shares of the setting, so one field is easier than another. Words without
// a level keep their part of the pool. In each level the cards that this room has not seen come first.
// The limit of the themes is a wish: a level that has no other new cards breaks it. Two similar words come on one field
// only if the level has no other cards at all.
func deal(pool []item, n int, s Settings, used map[string]bool) []item {
	groups := make([][]item, len(levelNames)+1)
	for _, it := range pool {
		groups[it.level] = append(groups[it.level], it)
	}
	weights, levels := make([]float64, len(groups)), 0
	for i, g := range groups[1:] {
		rand.Shuffle(len(g), func(a, b int) { g[a], g[b] = g[b], g[a] })
		if len(g) > 0 {
			levels++
			weights[i+1] = 1
			if s.Mix == "natural" {
				weights[i+1] = float64(len(g))
			}
		}
	}
	plain := groups[0]
	rand.Shuffle(len(plain), func(a, b int) { plain[a], plain[b] = plain[b], plain[a] })
	if shares := mixShares[s.Mix][levels]; shares != nil {
		k := 0
		for i := range weights {
			if weights[i] > 0 {
				weights[i] = shares[k]
				k++
			}
		}
	}
	sum := weights[1] + weights[2] + weights[3]
	for i := range weights {
		if sum > 0 {
			weights[i] *= float64(len(pool)-len(plain)) / sum
		}
	}
	weights[0] = float64(len(plain))

	themes, limit := map[string]int{}, themeLimit(n)
	full := func(it item) (n int) { // how many of its themes have enough cards on the field
		if s.Themes {
			for _, t := range it.themes {
				if themes[t] >= limit {
					n++
				}
			}
		}
		return n
	}
	similar := map[int64]bool{}
	// take removes the best card from the group: no similar word on the field, new before used, then the fewest full themes.
	take := func(g int) item {
		best, rank := 0, math.MaxInt
		for i, it := range groups[g] {
			r := full(it)
			if used[it.key] {
				r += usedRank
			}
			if slices.ContainsFunc(it.similar, func(id int64) bool { return similar[id] }) {
				r += similarRank
			}
			if r < rank {
				best, rank = i, r
			}
			if r == 0 {
				break
			}
		}
		it := groups[g][best]
		if used[it.key] { // no new cards: this level begins again
			for _, x := range groups[g] {
				delete(used, x.key)
			}
		}
		groups[g][best] = groups[g][len(groups[g])-1]
		groups[g] = groups[g][:len(groups[g])-1]
		return it
	}
	cards := make([]item, 0, n)
	for len(cards) < n {
		total := 0.0
		for i, g := range groups {
			if len(g) > 0 {
				total += weights[i]
			}
		}
		g, at := -1, rand.Float64()*total
		for i := range groups {
			if len(groups[i]) == 0 {
				continue
			}
			g = i
			if at -= weights[i]; at < 0 {
				break
			}
		}
		if g < 0 {
			break // the pool has fewer than n cards
		}
		it := take(g)
		for _, t := range it.themes {
			themes[t]++
		}
		for _, id := range it.similar {
			similar[id] = true
		}
		cards = append(cards, it)
	}
	for _, it := range cards {
		used[it.key] = true
	}
	rand.Shuffle(len(cards), func(a, b int) { cards[a], cards[b] = cards[b], cards[a] })
	return cards
}
