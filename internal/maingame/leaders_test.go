package maingame

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/model"
)

func leaderBattle(faction int) *battle {
	return newBattle(5, siege, [2][]string{}, rand.New(rand.NewSource(1)), Rules{},
		[2]leaderDefinition{leaderDefinitions[faction]}, nil)
}

func TestLeaderSelectionAndCoreDefeat(t *testing.T) {
	g, _ := New(CTF, 42)
	before := g.Snapshot()
	if before.Phase != LeaderSelectPhase || before.Battle != nil || *before.SelectSide != 0 {
		t.Fatal("game did not start with P1 leader selection")
	}
	for _, material := range model.EnumerateMaterial() {
		if !slices.ContainsFunc(before.LeaderChoices, func(choice LeaderView) bool {
			return choice.Material == material.Name()
		}) {
			t.Fatalf("no leader for %s", material.Name())
		}
	}
	for _, command := range []string{"leader 13", "end"} {
		if response := g.Execute(command); response.OK || !reflect.DeepEqual(before, *response.State) {
			t.Fatalf("invalid selection command changed the game: %s", command)
		}
	}
	gameStep(t, g, "leader 2")
	waiting := g.Snapshot()
	if waiting.Battle != nil || *waiting.SelectSide != 1 || waiting.Leaders[0].Material != "PYRO" {
		t.Fatal("first selection did not pass control to P2")
	}
	gameStep(t, g, "leader 3")
	for side, skill := range []skillDefinition{flare, mend} {
		p, ok := g.battle.board.GetPiece(g.battle.leaders[side])
		if !ok || !p.HaveSkill(skill.Tag()) || !p.HaveSkill(landbound.Tag()) ||
			!g.battle.ownsPlot(side, p.Position()) || p.HP() != leaderHP {
			t.Fatalf("P%d did not start with its chosen leader on its land", side+1)
		}
		material := g.leaders[side].material
		deck := append(slices.Clone(g.battle.player(side).MainDeck), g.battle.player(side).Hand...)
		for _, instance := range deck {
			card := cardDefinitions[string(instance.LocalizeTag())]
			if card.produces != material && card.materialCost[material] == 0 {
				t.Fatalf("P%d received a card outside its faction: %s", side+1, card.Key)
			}
		}
	}
	enemy, _ := g.battle.board.GetPiece(g.battle.leaders[1])
	enemy.(model.MutablePiece).SetHP(1)
	addBattleUnit(g.battle, 0, "aether_warden", pkg.Point{X: 5, Y: 1})
	gameStep(t, g, "attack F2 F1")
	if g.phase != EndedPhase || g.battle.winner != 0 {
		t.Fatal("defeating the CTF core did not end the game")
	}
}

func TestLeaderMovementAndExpansion(t *testing.T) {
	g, _ := New(Story, 42)
	gameStep(t, g, "leader 4")
	for _, command := range []string{"move B3 C3", "skill B3 windstep B1", "play 1 B3"} {
		if g.Execute(command).OK {
			t.Fatalf("leader or its core accepted an invalid action: %s", command)
		}
	}
	g.battle.player(0).Hand = model.Cards{makeCard("land_aero")}
	gameStep(t, g, "play 1 C3")
	gameStep(t, g, "move B3 C3")
	g.battle.winner = 0
	g.finishBattle()
	gameStep(t, g, "skip")
	gameStep(t, g, "pray")
	p, ok := g.battle.board.GetPiece(g.battle.leaders[0])
	if !ok || PointName(p.Position()) != "D5" || !p.HaveSkill(windstep.Tag()) || !g.battle.ownsPlot(0, p.Position()) {
		t.Fatal("selected leader did not follow its land to the expanded board")
	}
}

func TestActiveLeaderSkills(t *testing.T) {
	b4 := pkg.Point{X: 1, Y: 3}
	c5 := pkg.Point{X: 2, Y: 4}
	t.Run("flare", func(t *testing.T) {
		b := leaderBattle(1)
		addBattleUnit(b, 1, "aether_warden", b4)
		c, _ := ParseCommand("skill C5 flare B4")
		if !slices.ContainsFunc(b.legal(), func(legal Command) bool { return legal.String() == c.String() }) {
			t.Fatal("valid active skill missing from legal commands")
		}
		b = battleStep(t, b, c.String())
		if b.piece(b4).HP() != 2 {
			t.Fatal("flare did not damage the enemy")
		}
		if _, err := b.trial(c); err == nil {
			t.Fatal("leader activated twice in one turn")
		}
	})
	t.Run("mend", func(t *testing.T) {
		b := leaderBattle(2)
		b.piece(c5).(model.MutablePiece).SetHP(8)
		b = battleStep(t, b, "skill C5 mend C5")
		if b.piece(c5).HP() != 11 {
			t.Fatal("mend did not heal the leader")
		}
	})
	t.Run("windstep", func(t *testing.T) {
		b := leaderBattle(3)
		a5 := pkg.Point{X: 0, Y: 4}
		b.lands[a5] = land{Side: 1, Material: model.AERO, Income: 1}
		command, _ := ParseCommand("skill C5 windstep A5")
		if _, err := b.trial(command); err == nil {
			t.Fatal("windstep bypassed the owned land restriction")
		}
		b.lands[a5] = land{Side: 0, Material: model.AERO, Income: 1}
		b = battleStep(t, b, command.String())
		if p := b.piece(a5); p == nil || p.UsedActionCost() != 1 || b.piece(c5) != nil {
			t.Fatal("windstep did not move the leader and consume its action")
		}
	})
	t.Run("rewind", func(t *testing.T) {
		b := leaderBattle(7)
		addBattleUnit(b, 0, "aether_warden", b4)
		b.piece(b4).(model.MutablePiece).SetUsedActionCost(1)
		b = battleStep(t, b, "skill C5 rewind B4")
		if b.piece(b4).UsedActionCost() != 0 {
			t.Fatal("rewind did not refresh the allied unit")
		}
	})
	t.Run("foresight", func(t *testing.T) {
		b := leaderBattle(8)
		b.player(0).MainDeck = model.Cards{makeCard("aether_radiance")}
		b = battleStep(t, b, "skill C5 foresight")
		if len(b.player(0).Hand) != 1 || len(b.player(0).MainDeck) != 0 {
			t.Fatal("foresight did not draw a card")
		}
	})
	t.Run("bless", func(t *testing.T) {
		b := leaderBattle(10)
		addBattleUnit(b, 0, "aether_warden", b4)
		b = battleStep(t, b, "skill C5 bless B4")
		if got := b.piece(b4).ATK(); got != 3 {
			t.Fatalf("blessed guard's attack = %d, want 3", got)
		}
		b = battleStep(t, battleStep(t, b, "end"), "end")
		command, _ := ParseCommand("skill C5 bless B4")
		if _, err := b.trial(command); err == nil {
			t.Fatal("bless stacked on the same unit")
		}
	})
}

func TestPassiveLeaderSkills(t *testing.T) {
	b4 := pkg.Point{X: 1, Y: 3}
	b5 := pkg.Point{X: 1, Y: 4}
	c5 := pkg.Point{X: 2, Y: 4}
	t.Run("sanctuary", func(t *testing.T) {
		b := battleStep(t, leaderBattle(0), "end")
		b.player(1).Hand = model.Cards{makeCard("aether_radiance")}
		b = battleStep(t, b, "play 1 C5")
		if got := b.piece(c5).HP(); got != leaderHP-2 {
			t.Fatalf("sanctuary left the leader at %d HP", got)
		}
	})
	t.Run("regrowth", func(t *testing.T) {
		b := leaderBattle(4)
		b.piece(c5).(model.MutablePiece).SetHP(10)
		b = battleStep(t, battleStep(t, b, "end"), "end")
		if b.piece(c5).HP() != 11 {
			t.Fatal("regrowth did not heal at the start of the leader's own turn")
		}
	})
	t.Run("stone_skin", func(t *testing.T) {
		b := battleStep(t, leaderBattle(5), "end")
		addBattleUnit(b, 1, "aether_archon", b4)
		b = battleStep(t, b, "attack B4 C5")
		if got := b.piece(c5).HP(); got != leaderHP-1 {
			t.Fatalf("stone skin left the leader at %d HP", got)
		}
	})
	t.Run("blood_price", func(t *testing.T) {
		b := battleStep(t, leaderBattle(6), "end")
		b.piece(c5).(model.MutablePiece).SetHP(8)
		addBattleUnit(b, 0, "aether_warden", b5)
		b.piece(b5).(model.MutablePiece).SetHP(1)
		addBattleUnit(b, 1, "aether_warden", b4)
		b = battleStep(t, b, "attack B4 B5")
		if b.piece(b5) != nil || b.piece(c5).HP() != 9 {
			t.Fatal("a friendly defeat did not heal the BLOOD leader")
		}
	})
	t.Run("oath", func(t *testing.T) {
		b := leaderBattle(9)
		addBattleUnit(b, 0, "aether_warden", b5)
		addBattleUnit(b, 1, "aether_warden", b4)
		b = battleStep(t, b, "attack B5 B4")
		if b.piece(b4).HP() != 1 {
			t.Fatal("oath did not boost an adjacent ally's attack")
		}
	})
	t.Run("transmute", func(t *testing.T) {
		b := leaderBattle(11)
		b.lands[b5] = land{Side: 0, Material: model.PRIMA, Income: 1}
		b = battleStep(t, battleStep(t, b, "end"), "end")
		if b.player(0).Materials()[model.PRIMA] != initialSupply+2 {
			t.Fatal("two lands of the same type activated transmute")
		}
		b.lands[b5] = land{Side: 0, Material: model.PYRO, Income: 1}
		b = battleStep(t, battleStep(t, b, "end"), "end")
		if b.player(0).Materials()[model.PRIMA] != initialSupply+4 {
			t.Fatal("two different lands did not activate transmute")
		}
	})
}
