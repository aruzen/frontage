package maingame

import (
	"reflect"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/model"
)

func TestCTFSeparatesBattlefrontsAndHidesInactiveHand(t *testing.T) {
	g, _ := New(CTF, 42)
	addBattleUnit(g.battle, 0, "archer", pkg.Point{X: 2, Y: 4})
	addBattleUnit(g.battle, 1, "guard", pkg.Point{X: 4, Y: 4})
	g.battle.player(0).Hand = model.Cards{makeCard("gate"), makeCard("bolt"), makeCard("repair")}
	g.battle.player(1).Hand = model.Cards{makeCard("field")}
	before := g.Snapshot()
	for _, text := range []string{"move C5 D5", "attack C5 E5", "play 1 C5 E4", "play 1 A6 B1", "play 2 C5 E5", "play 3 E5", "play 2 G1"} {
		c, err := ParseCommand(text)
		if err != nil {
			t.Fatal(err)
		}
		if g.Apply(c) == nil || !reflect.DeepEqual(before, g.Snapshot()) {
			t.Fatalf("crossing or invalid command changed game: %s", text)
		}
	}
	if before.Battle.HandSide != 0 || before.Battle.Hand[0].Key != "gate" {
		t.Fatal("wrong hand for first player")
	}
	gameStep(t, g, "end")
	second := g.Snapshot()
	if second.Battle.HandSide != 1 || len(second.Battle.Hand) != 1 || second.Battle.Hand[0].Key != "field" || len(second.Deck) != 0 {
		t.Fatal("snapshot exposed a hand or deck from another player")
	}
}

func TestCTFCastleVictoryForBothSidesAndTurnLimit(t *testing.T) {
	for side := range 2 {
		g, _ := New(CTF, 42)
		if side == 1 {
			gameStep(t, g, "end")
		}
		addBattleUnit(g.battle, side, "guard", g.battle.castle(1-side))
		before := g.Snapshot()
		gameStep(t, g, "end")
		if g.phase != BattlePhase || before.Battle.Winner != ongoing {
			t.Fatal("occupying one's own castle ended the game")
		}
		gameStep(t, g, "end")
		addBattleUnit(g.battle, side, "guard", g.battle.castle(side))
		gameStep(t, g, "end")
		if g.phase != EndedPhase || g.Snapshot().Battle.Winner != side || len(g.LegalCommands()) != 0 {
			t.Fatalf("wrong result for capturing side %d", side)
		}
	}
	g, _ := New(CTF, 42)
	for i := 0; i < turnLimit; i++ {
		gameStep(t, g, "end")
	}
	if g.phase != EndedPhase || g.Snapshot().Battle.Winner != draw {
		t.Fatal("CTF did not draw at the turn limit")
	}
}
