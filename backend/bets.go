package main

import "sort"

// Bet is one Mega-Sena ticket. Numbers holds nil where the pool did not have
// enough distinct numbers yet (shown as "?" in the site).
type Bet struct {
	Size    int    `json:"quantidade"`
	Cost    int64  `json:"custoCentavos"`
	Numbers []*int `json:"numeros"`
}

type Plan struct {
	Counts    [61]int `json:"-"`
	Total     int64   `json:"totalCentavos"`
	Bets      []Bet   `json:"apostas"`
	Remainder int64   `json:"saldoCentavos"`
	Ranking   []int   `json:"ranking"`
}

// binom returns C(n, k).
func binom(n, k int) int64 {
	if k < 0 || k > n {
		return 0
	}
	r := int64(1)
	for i := 1; i <= k; i++ {
		r = r * int64(n-k+i) / int64(i)
	}
	return r
}

// betCost is the official Mega-Sena price for a bet with n numbers:
// every combination of 6 costs one simple bet.
func betCost(n int, simple int64) int64 { return binom(n, 6) * simple }

// planBets turns the money collected into the fewest, most expensive bets
// possible and fills them with the most popular numbers.
func planBets(numbers []int, contribution, simple int64, maxNumbers int) Plan {
	p := Plan{Bets: []Bet{}, Ranking: []int{}}
	for _, n := range numbers {
		if n >= 1 && n <= 60 {
			p.Counts[n]++
		}
	}
	p.Total = int64(len(numbers)) * contribution

	// Ranking: most picked first, ties broken by the lower number.
	for n := 1; n <= 60; n++ {
		if p.Counts[n] > 0 {
			p.Ranking = append(p.Ranking, n)
		}
	}
	sort.SliceStable(p.Ranking, func(i, j int) bool {
		return p.Counts[p.Ranking[i]] > p.Counts[p.Ranking[j]]
	})

	// Greedy: biggest bet that still fits, until money runs out.
	remaining := p.Total
	for size := maxNumbers; size >= 6; size-- {
		c := betCost(size, simple)
		for c <= remaining {
			p.Bets = append(p.Bets, Bet{Size: size, Cost: c})
			remaining -= c
		}
	}
	p.Remainder = remaining

	// Fill each bet walking down the ranking, so bets differ as much as
	// possible; wrap around to the top once every number was used.
	cursor := 0
	k := len(p.Ranking)
	for i := range p.Bets {
		b := &p.Bets[i]
		take := min(b.Size, k)
		picked := make([]int, 0, take)
		for j := 0; j < take; j++ {
			picked = append(picked, p.Ranking[(cursor+j)%max(k, 1)])
		}
		if k > 0 {
			cursor = (cursor + take) % k
		}
		sort.Ints(picked)
		for _, n := range picked {
			b.Numbers = append(b.Numbers, &n)
		}
		for len(b.Numbers) < b.Size {
			b.Numbers = append(b.Numbers, nil)
		}
	}
	return p
}
