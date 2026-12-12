package main

import "testing"

func TestBetCost(t *testing.T) {
	cases := map[int]int64{6: 600, 7: 4200, 8: 16800, 9: 50400, 10: 126000, 15: 3003000, 20: 23256000}
	for n, want := range cases {
		if got := betCost(n, 600); got != want {
			t.Errorf("betCost(%d) = %d, want %d", n, got, want)
		}
	}
}

func sizes(p Plan) []int {
	var s []int
	for _, b := range p.Bets {
		s = append(s, b.Size)
	}
	return s
}

func TestPlanGreedy(t *testing.T) {
	// 20 people at R$12 = R$240: one 8-number (168) + one 7-number (42) + 5 simple (30).
	nums := make([]int, 20)
	for i := range nums {
		nums[i] = i + 1
	}
	p := planBets(nums, len(nums), 1200, 600, 20)
	if p.Total != 24000 {
		t.Fatalf("total = %d", p.Total)
	}
	want := []int{8, 7, 6, 6, 6, 6, 6}
	got := sizes(p)
	if len(got) != len(want) {
		t.Fatalf("sizes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sizes = %v, want %v", got, want)
		}
	}
	if p.Remainder != 0 {
		t.Errorf("remainder = %d", p.Remainder)
	}
}

func TestPlanTooLittleMoney(t *testing.T) {
	p := planBets(nil, 0, 1200, 600, 20)
	if len(p.Bets) != 0 || p.Total != 0 {
		t.Fatalf("got %+v", p)
	}
}

func TestPlanUnknownNumbers(t *testing.T) {
	// 4 people, all picked number 7 -> R$48 = one 7-number bet (R$42) + R$6 simple.
	p := planBets([]int{7, 7, 7, 7}, 4, 1200, 600, 20)
	if got := sizes(p); len(got) != 2 || got[0] != 7 || got[1] != 6 {
		t.Fatalf("sizes = %v", got)
	}
	for _, b := range p.Bets {
		if b.Numbers[0] == nil || *b.Numbers[0] != 7 {
			t.Errorf("first number = %v", b.Numbers[0])
		}
		for _, n := range b.Numbers[1:] {
			if n != nil {
				t.Errorf("expected unknown, got %d", *n)
			}
		}
	}
	// 4 picks of 7 but only 2 games: 2 left over.
	if len(p.Leftover) != 1 || p.Leftover[0].Number != 7 || p.Leftover[0].Count != 2 {
		t.Errorf("leftover = %+v", p.Leftover)
	}
	if p.Counts[7] != 4 {
		t.Errorf("count = %d", p.Counts[7])
	}
}

func TestPlanMostPopularFirstAndUnique(t *testing.T) {
	// 10 people -> R$120 = one 7-number bet (42) + 13 simple?  No: 120-42=78 = 13 simple bets.
	nums := []int{5, 5, 5, 9, 9, 1, 2, 3, 4, 60}
	p := planBets(nums, len(nums), 1200, 600, 20)
	if p.Bets[0].Size != 7 {
		t.Fatalf("first bet size = %d", p.Bets[0].Size)
	}
	if p.Ranking[0] != 5 || p.Ranking[1] != 9 {
		t.Errorf("ranking = %v", p.Ranking)
	}
	for _, b := range p.Bets {
		seen := map[int]bool{}
		for _, n := range b.Numbers {
			if n == nil {
				continue
			}
			if seen[*n] {
				t.Errorf("duplicate %d in bet %v", *n, b)
			}
			seen[*n] = true
		}
	}
}

func TestPlanEmptyIsNotNull(t *testing.T) {
	p := planBets(nil, 0, 1200, 600, 20)
	if p.Bets == nil || p.Ranking == nil {
		t.Fatal("empty plan must use empty slices so JSON is [] not null")
	}
}

func TestPlanPoolLimitsUses(t *testing.T) {
	// 20 people: number 1 picked 5 times, 2 picked twice, 3..15 once each.
	// R$240 -> games of 8, 7, 6, 6, 6, 6, 6.
	nums := []int{1, 1, 1, 1, 1, 2, 2}
	for n := 3; n <= 15; n++ {
		nums = append(nums, n)
	}
	p := planBets(nums, len(nums), 1200, 600, 20)
	if len(p.Bets) != 7 {
		t.Fatalf("sizes = %v", sizes(p))
	}
	used := map[int]int{}
	for _, b := range p.Bets {
		for _, n := range b.Numbers {
			if n != nil {
				used[*n]++
			}
		}
	}
	for n, c := range used {
		if c > p.Counts[n] {
			t.Errorf("number %d used %d times, picked only %d", n, c, p.Counts[n])
		}
	}
	// 20 picks in total, so exactly 20 filled spots across all games.
	total := 0
	for _, c := range used {
		total += c
	}
	if total != 20 {
		t.Errorf("filled spots = %d, want 20", total)
	}
	if used[1] != 5 {
		t.Errorf("number 1 used %d times, want 5", used[1])
	}
}

func TestPlanTwoNumbersPerPerson(t *testing.T) {
	// 3 people with 2 numbers each: R$36 = one 7-number game (42)? no -> six simple games.
	p := planBets([]int{1, 2, 1, 3, 4, 5}, 3, 1200, 600, 20)
	if p.Total != 3600 || len(p.Bets) != 6 {
		t.Fatalf("total=%d sizes=%v", p.Total, sizes(p))
	}
	if p.Counts[1] != 2 {
		t.Errorf("count[1] = %d", p.Counts[1])
	}
}

func TestLegacyPicks(t *testing.T) {
	if got := (Player{LegacyNumber: 7}).Picks(); len(got) != 1 || got[0] != 7 {
		t.Errorf("legacy picks = %v", got)
	}
	if got := (Player{Numbers: []int{3, 9}, LegacyNumber: 7}).Picks(); len(got) != 2 {
		t.Errorf("picks = %v", got)
	}
}
