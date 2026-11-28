package samplegame

import (
	"reflect"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/impl/card"
	"frontage/pkg/engine/model"
)

func TestExpandedDeckAndSummons(t *testing.T) {
	g := New(1)
	if len(Catalogue()) != 25 {
		t.Fatalf("got %d card types, want 25", len(Catalogue()))
	}
	for side := 0; side < 2; side++ {
		counts := make(map[string]int)
		for _, instance := range append(g.Hand(side), g.player(side).MainDeck...) {
			counts[string(instance.LocalizeTag())]++
		}
		if len(counts) != 25 || len(g.Hand(side))+g.DeckCount(side) != 50 {
			t.Fatalf("side %d has an incomplete deck: %v", side, counts)
		}
		for key, count := range counts {
			if count != 2 {
				t.Errorf("side %d has %d copies of %s", side, count, key)
			}
		}
	}
	t.Run("scout jumps two squares", func(t *testing.T) {
		g := prepareCard(t, "scout")
		addUnit(t, g, 1, "guardian", "C4")
		apply(t, g, "play 1 B4")
		scout := g.at(testPoint("B4"))
		if scout.UsedActionCost() != 1 {
			t.Fatal("scout bypassed summoning sickness")
		}
		apply(t, g, "end")
		apply(t, g, "end")
		apply(t, g, "move B4 D4")
		if g.at(testPoint("B4")) != nil || g.at(testPoint("D4")).Id() != scout.Id() || g.at(testPoint("C4")) == nil {
			t.Fatal("scout did not jump over the intervening unit")
		}
	})
	t.Run("cleric heals without exceeding core HP", func(t *testing.T) {
		g := prepareCard(t, "cleric")
		core, _ := g.Board.GetPiece(g.CoreIDs[0])
		core.(model.MutablePiece).SetHP(19)
		apply(t, g, "play 1 B4")
		if g.CoreHealth(0) != CoreHP || g.at(testPoint("B4")).HP() != 4 {
			t.Fatal("cleric summon or capped healing failed")
		}
	})
	t.Run("sage draws after consuming its card", func(t *testing.T) {
		g := prepareCard(t, "sage")
		deck := g.player(0).MainDeck
		top := deck[len(deck)-1].Id()
		apply(t, g, "play 1 B4")
		if len(g.Hand(0)) != 1 || g.Hand(0)[0].Id() != top || g.DeckCount(0) != len(deck)-1 || len(g.player(0).Graveyard) != 1 {
			t.Fatal("sage did not draw exactly one card in deck order")
		}
	})
}

func TestPoisonTicksOnlyOnOwnerTurns(t *testing.T) {
	g := prepareCard(t, "poison")
	enemy := addUnit(t, g, 1, "guardian", "B2")
	apply(t, g, "play 1 B2")
	if pieceHP(g, enemy.Id()) != 7 || g.PoisonTurns(enemy.Id()) != 2 {
		t.Fatal("poison should not deal immediate damage")
	}
	for i, wantHP := range []int{5, 5, 3, 3, 3} {
		apply(t, g, "end")
		if pieceHP(g, enemy.Id()) != wantHP {
			t.Fatalf("turn change %d: HP=%d, want %d", i+1, pieceHP(g, enemy.Id()), wantHP)
		}
	}
	if g.PoisonTurns(enemy.Id()) != 0 || enemy.HP() != 7 {
		t.Fatal("poison did not expire or changed an older board")
	}
}

func TestShieldAbsorbsDamageSources(t *testing.T) {
	t.Run("partial shields refill without stacking", func(t *testing.T) {
		g := prepareCard(t, "barrier")
		ally := addUnit(t, g, 0, "soldier", "B4")
		g.shields[ally.Id()] = 1
		apply(t, g, "play 1 B4")
		if g.Shield(ally.Id()) != 3 {
			t.Fatal("shield refill stacked beyond its cap")
		}
	})
	t.Run("attacks spend actions even when fully blocked", func(t *testing.T) {
		g := prepareCard(t, "barrier")
		ally := addUnit(t, g, 0, "soldier", "B4")
		enemy := addUnit(t, g, 1, "archer", "B3")
		apply(t, g, "play 1 B4")
		apply(t, g, "end")
		apply(t, g, "attack B3 B4")
		attacker, _ := g.Board.GetPiece(enemy.Id())
		if pieceHP(g, ally.Id()) != 4 || g.Shield(ally.Id()) != 1 || attacker.UsedActionCost() != 1 {
			t.Fatal("fully blocked attack did not consume the shield and action")
		}
		apply(t, g, "end")
		apply(t, g, "end")
		apply(t, g, "attack B3 B4")
		if pieceHP(g, ally.Id()) != 3 || g.Shield(ally.Id()) != 0 || ally.HP() != 4 {
			t.Fatal("remaining attack damage or board isolation failed")
		}
	})
	t.Run("spells", func(t *testing.T) {
		g := prepareCard(t, "barrier")
		ally := addUnit(t, g, 0, "soldier", "B4")
		apply(t, g, "play 1 B4")
		apply(t, g, "end")
		fireball, _ := DefinitionFor("fireball")
		g.player(1).Hand = model.Cards{newCard(fireball)}
		apply(t, g, "play 1 B4")
		if pieceHP(g, ally.Id()) != 3 || g.Shield(ally.Id()) != 0 {
			t.Fatal("spell damage bypassed the shield")
		}
	})
	t.Run("fatigue", func(t *testing.T) {
		g := prepareCard(t, "barrier")
		apply(t, g, "play 1 C5")
		g.player(0).MainDeck = nil
		for _, wantHP := range []int{20, 20, 17} {
			apply(t, g, "end")
			apply(t, g, "end")
			if g.CoreHealth(0) != wantHP {
				t.Fatalf("fatigue HP=%d, want %d", g.CoreHealth(0), wantHP)
			}
		}
	})
	t.Run("poison and death clean up statuses", func(t *testing.T) {
		g := prepareCard(t, "poison")
		enemy := addUnit(t, g, 1, "archer", "B2")
		g.shields[enemy.Id()] = 1
		g.frozen[enemy.Id()] = 1
		apply(t, g, "play 1 B2")
		apply(t, g, "end")
		if pieceHP(g, enemy.Id()) != 2 || g.Shield(enemy.Id()) != 0 {
			t.Fatal("shield did not absorb poison damage")
		}
		apply(t, g, "end")
		apply(t, g, "end")
		if _, exists := g.Board.GetPiece(enemy.Id()); exists || g.Frozen(enemy.Id()) || g.PoisonTurns(enemy.Id()) != 0 || g.Stats.Deaths != 1 {
			t.Fatal("poison death left a unit or status behind")
		}
	})
}

func TestNewSpellInteractions(t *testing.T) {
	t.Run("weaken stops at zero", func(t *testing.T) {
		g := prepareCard(t, "weaken")
		enemy := addUnit(t, g, 1, "archer", "B2")
		enemy.SetATK(1)
		apply(t, g, "play 1 B2")
		changed, _ := g.Board.GetPiece(enemy.Id())
		if changed.ATK() != 0 || enemy.ATK() != 1 {
			t.Fatal("weaken made attack negative or changed an older board")
		}
	})
	t.Run("chain hits orthogonal enemies after killing its target", func(t *testing.T) {
		g := prepareCard(t, "chain_lightning")
		primary := addUnit(t, g, 1, "archer", "B2")
		adjacent := addUnit(t, g, 1, "guardian", "C2")
		shielded := addUnit(t, g, 1, "soldier", "B3")
		ally := addUnit(t, g, 0, "soldier", "A2")
		far := addUnit(t, g, 1, "guardian", "E2")
		g.shields[shielded.Id()] = 1
		apply(t, g, "play 1 B2")
		if _, exists := g.Board.GetPiece(primary.Id()); exists || pieceHP(g, adjacent.Id()) != 6 || pieceHP(g, shielded.Id()) != 4 || g.Shield(shielded.Id()) != 0 {
			t.Fatal("chain damage or shield handling failed")
		}
		if pieceHP(g, ally.Id()) != 4 || pieceHP(g, far.Id()) != 7 || g.CoreHealth(1) != CoreHP {
			t.Fatal("chain hit an ally, distant enemy, or diagonal core")
		}
	})
	t.Run("recall resets the returned card without counting a death", func(t *testing.T) {
		g := prepareCard(t, "recall")
		enemy := addUnit(t, g, 1, "soldier", "B2")
		enemy.SetHP(1)
		enemy.SetATK(8)
		g.poisoned[enemy.Id()], g.frozen[enemy.Id()], g.shields[enemy.Id()] = 2, 1, 3
		def, _ := DefinitionFor("guardian")
		for len(g.Hand(1)) < HandLimit-1 {
			g.player(1).Hand = append(g.player(1).Hand, newCard(def))
		}
		apply(t, g, "play 1 B2")
		returned := g.Hand(1)[HandLimit-1].(card.Piece)
		if g.at(testPoint("B2")) != nil || returned.HP() != 4 || returned.ATK() != 2 || returned.LocalizeTag() != "soldier" || g.Stats.Deaths != 0 {
			t.Fatal("recall did not return a reset card to its owner")
		}
		if g.PoisonTurns(enemy.Id()) != 0 || g.Frozen(enemy.Id()) || g.Shield(enemy.Id()) != 0 {
			t.Fatal("recall left statuses on the removed unit")
		}
		apply(t, g, "end")
		apply(t, g, "play 8 B2")
		if piece := g.at(testPoint("B2")); piece.HP() != 4 || piece.ATK() != 2 || piece.UsedActionCost() != 1 {
			t.Fatal("returned card could not be summoned normally")
		}
	})
	t.Run("sacrifice bypasses a shield then heals and draws", func(t *testing.T) {
		g := prepareCard(t, "sacrifice")
		ally := addUnit(t, g, 0, "guardian", "B4")
		g.shields[ally.Id()], g.poisoned[ally.Id()] = 3, 2
		core, _ := g.Board.GetPiece(g.CoreIDs[0])
		core.(model.MutablePiece).SetHP(12)
		deck := g.player(0).MainDeck
		apply(t, g, "play 1 B4")
		if g.at(testPoint("B4")) != nil || g.CoreHealth(0) != 16 || len(g.Hand(0)) != 1 || g.Hand(0)[0].Id() != deck[len(deck)-1].Id() || g.Stats.Deaths != 1 {
			t.Fatal("sacrifice did not finish all secondary effects")
		}
		if g.Shield(ally.Id()) != 0 || g.PoisonTurns(ally.Id()) != 0 {
			t.Fatal("sacrifice left status behind")
		}
	})
	t.Run("blizzard does not extend an existing freeze", func(t *testing.T) {
		g := prepareCard(t, "blizzard")
		first := addUnit(t, g, 1, "guardian", "B2")
		second := addUnit(t, g, 1, "archer", "D2")
		g.frozen[second.Id()] = 0
		apply(t, g, "play 1")
		if g.frozen[first.Id()] != 1 || g.frozen[second.Id()] != 0 || g.Frozen(g.CoreIDs[1]) {
			t.Fatal("blizzard extended an old freeze or froze a core")
		}
		apply(t, g, "end")
		command, _ := ParseCommand("move B2 B3")
		if g.Apply(command) == nil || g.Frozen(second.Id()) {
			t.Fatal("freeze duration was not tied to the owner's turn")
		}
		apply(t, g, "move D2 D3")
		apply(t, g, "end")
		apply(t, g, "end")
		apply(t, g, "move B2 B3")
	})
	t.Run("renewal heals and cleanses only allies", func(t *testing.T) {
		g := prepareCard(t, "renewal")
		ally := addUnit(t, g, 0, "soldier", "B4")
		ally.SetHP(1)
		enemy := addUnit(t, g, 1, "archer", "B2")
		enemy.SetHP(1)
		g.poisoned[ally.Id()], g.poisoned[enemy.Id()] = 2, 2
		core, _ := g.Board.GetPiece(g.CoreIDs[0])
		core.(model.MutablePiece).SetHP(19)
		apply(t, g, "play 1")
		if pieceHP(g, ally.Id()) != 3 || g.PoisonTurns(ally.Id()) != 0 || g.CoreHealth(0) != CoreHP || pieceHP(g, enemy.Id()) != 1 || g.PoisonTurns(enemy.Id()) != 2 {
			t.Fatal("renewal did not cap healing, cleanse allies, or preserve enemies")
		}
	})
	t.Run("recharge caps mana without changing its maximum", func(t *testing.T) {
		for _, start := range []int{4, 6} {
			g := prepareCard(t, "recharge")
			g.maxMana[0] = 6
			g.player(0).SetMaterials(model.Materials{model.AETHER: start})
			deck := g.player(0).MainDeck
			apply(t, g, "play 1")
			if g.Mana(0) != min(6, start+1) || g.MaxMana(0) != 6 || len(g.Hand(0)) != 1 || g.Hand(0)[0].Id() != deck[len(deck)-1].Id() {
				t.Fatal("recharge did not respect costs, mana cap, or draw order")
			}
		}
	})
}

func TestInvalidNewSpellsLeaveGameUnchanged(t *testing.T) {
	cases := []struct {
		name, key, command string
		setup              func(*Game)
	}{
		{"poison ally", "poison", "play 1 B4", nil},
		{"poison core", "poison", "play 1 C1", nil},
		{"already poisoned", "poison", "play 1 B2", func(g *Game) { g.poisoned[g.at(testPoint("B2")).Id()] = 1 }},
		{"shield enemy", "barrier", "play 1 B2", nil},
		{"full shield", "barrier", "play 1 B4", func(g *Game) { g.shields[g.at(testPoint("B4")).Id()] = 3 }},
		{"weaken ally", "weaken", "play 1 B4", nil},
		{"zero attack", "weaken", "play 1 B2", func(g *Game) { g.at(testPoint("B2")).(model.MutablePiece).SetATK(0) }},
		{"recall ally", "recall", "play 1 B4", nil},
		{"recall core", "recall", "play 1 C1", nil},
		{"full enemy hand", "recall", "play 1 B2", func(g *Game) {
			def, _ := DefinitionFor("soldier")
			for len(g.Hand(1)) < HandLimit {
				g.player(1).Hand = append(g.player(1).Hand, newCard(def))
			}
		}},
		{"sacrifice enemy", "sacrifice", "play 1 B2", nil},
		{"sacrifice core", "sacrifice", "play 1 C5", nil},
		{"all enemies frozen", "blizzard", "play 1", func(g *Game) { g.frozen[g.at(testPoint("B2")).Id()] = 1 }},
		{"nothing to cleanse or heal", "renewal", "play 1", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := prepareCard(t, tc.key)
			addUnit(t, g, 0, "soldier", "B4")
			addUnit(t, g, 1, "archer", "B2")
			if tc.setup != nil {
				tc.setup(g)
			}
			beforeBoard, before := g.Board, g.clone()
			command, err := ParseCommand(tc.command)
			if err != nil {
				t.Fatal(err)
			}
			if g.Apply(command) == nil {
				t.Fatal("invalid card use succeeded")
			}
			if g.Board != beforeBoard || g.Mana(0) != before.Mana(0) || len(g.Hand(0)) != 1 || g.Hand(0)[0].Id() != before.Hand(0)[0].Id() ||
				!reflect.DeepEqual(g.Stats, before.Stats) || !reflect.DeepEqual(g.Events, before.Events) ||
				!reflect.DeepEqual(g.frozen, before.frozen) || !reflect.DeepEqual(g.poisoned, before.poisoned) || !reflect.DeepEqual(g.shields, before.shields) {
				t.Fatal("rejected operation changed the live game")
			}
		})
	}
}

func TestNewStatusesAreIsolatedDuringAIPreview(t *testing.T) {
	g := New(42)
	ally := addUnit(t, g, 0, "soldier", "B4")
	ally.SetHP(2)
	enemy := addUnit(t, g, 1, "guardian", "B2")
	g.poisoned[ally.Id()], g.shields[enemy.Id()] = 2, 1
	g.player(0).Hand = nil
	for _, key := range []string{"poison", "barrier", "recall", "renewal", "blizzard"} {
		def, _ := DefinitionFor(pkg.LocalizeTag(key))
		g.player(0).Hand = append(g.player(0).Hand, newCard(def))
	}
	g.player(0).SetMaterials(model.Materials{model.AETHER: 10})
	beforeBoard, before := g.Board, g.clone()
	if len(g.LegalCommands()) == 0 || g.BestCommand().String() != g.BestCommand().String() {
		t.Fatal("legal commands or deterministic AI failed")
	}
	if g.Board != beforeBoard || !reflect.DeepEqual(g.poisoned, before.poisoned) || !reflect.DeepEqual(g.shields, before.shields) ||
		!reflect.DeepEqual(g.frozen, before.frozen) || !reflect.DeepEqual(g.Stats, before.Stats) || !reflect.DeepEqual(g.Events, before.Events) ||
		pieceHP(g, ally.Id()) != 2 || pieceHP(g, enemy.Id()) != 7 || len(g.Hand(1)) != len(before.Hand(1)) {
		t.Fatal("AI previews leaked status, healing, or recall into the live game")
	}
}
