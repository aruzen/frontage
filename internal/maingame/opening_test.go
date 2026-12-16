package maingame

import "testing"

func TestSecondPlayerOpensWithAnExtraCard(t *testing.T) {
	config := DefaultCardGeneration()
	for _, mode := range []Mode{CTF, Duel} {
		for _, rules := range []Rules{{}, {CardGeneration: &config}} {
			g, err := NewWithRules(mode, 11, rules)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := g.Apply(Command{Kind: "leader", Index: 2}); err != nil {
					t.Fatal(err)
				}
			}
			if first, second := len(g.battle.player(0).Hand), len(g.battle.player(1).Hand); first != openingHand || second != openingHand+secondHand {
				t.Fatalf("%s (generated %t): opening hands are %d and %d", mode, rules.CardGeneration != nil, first, second)
			}
			if g.ActiveSide() != 0 {
				t.Fatalf("%s: the side with the smaller hand does not move first", mode)
			}
		}
	}
	story, err := New(Story, 11)
	if err != nil {
		t.Fatal(err)
	}
	if err := story.Apply(Command{Kind: "leader", Index: 2}); err != nil {
		t.Fatal(err)
	}
	if got := len(story.battle.player(0).Hand); got != openingHand {
		t.Fatalf("the story player opens with %d cards", got)
	}
}
