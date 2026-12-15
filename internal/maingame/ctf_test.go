package maingame

import (
	"reflect"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/model"
)

func selectCTFLeaders(t *testing.T, g *Game) {
	t.Helper()
	gameStep(t, g, "leader 1")
	gameStep(t, g, "leader 6")
}

func TestConfiguredIncomeLimitCountsEachPlayersOwnTurns(t *testing.T) {
	for _, tc := range []struct {
		limit int
		want  int
	}{{0, 8}, {2, 5}, {4, 7}} {
		g, err := NewWithRules(CTF, 42, Rules{IncomeTurnLimit: tc.limit})
		if err != nil {
			t.Fatal(err)
		}
		selectCTFLeaders(t, g)
		for range 9 {
			gameStep(t, g, "end")
		}
		for side := range 2 {
			if got := g.battle.supply(side); got != tc.want {
				t.Errorf("limit %d, side %d on own turn 5: supply %d, want %d", tc.limit, side, got, tc.want)
			}
		}
	}
	if _, err := NewWithRules(CTF, 42, Rules{IncomeTurnLimit: -1}); err == nil {
		t.Fatal("negative income limit was accepted")
	}
}

func TestCTFSeparatesBattlefrontsAndHidesInactiveHand(t *testing.T) {
	g, _ := New(CTF, 42)
	selectCTFLeaders(t, g)
	addBattleUnit(g.battle, 0, "aether_archon", pkg.Point{X: 2, Y: 4})
	addBattleUnit(g.battle, 1, "aether_warden", pkg.Point{X: 4, Y: 4})
	g.battle.player(0).Hand = model.Cards{makeCard("aero_updraft"), makeCard("aether_radiance"), makeCard("aether_haven")}
	g.battle.player(0).SetMaterials(model.Materials{model.AERO: 1, model.AETHER: 4})
	g.battle.player(1).Hand = model.Cards{makeCard("land_aether")}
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
	if before.Battle.HandSide != 0 || before.Battle.Hand[0].Key != "aero_updraft" {
		t.Fatal("wrong hand for first player")
	}
	gameStep(t, g, "end")
	second := g.Snapshot()
	if second.Battle.HandSide != 1 || len(second.Battle.Hand) != 1 || second.Battle.Hand[0].Key != "land_aether" || len(second.Deck) != 0 {
		t.Fatal("snapshot exposed a hand or deck from another player")
	}
}

func TestCTFCastleVictoryForBothSidesAndTurnLimit(t *testing.T) {
	for side := range 2 {
		g, _ := New(CTF, 42)
		selectCTFLeaders(t, g)
		if side == 1 {
			gameStep(t, g, "end")
		}
		addBattleUnit(g.battle, side, "aether_warden", g.battle.castle(1-side))
		before := g.Snapshot()
		gameStep(t, g, "end")
		if g.phase != BattlePhase || before.Battle.Winner != ongoing {
			t.Fatal("occupying one's own castle ended the game")
		}
		gameStep(t, g, "end")
		addBattleUnit(g.battle, side, "aether_warden", g.battle.castle(side))
		gameStep(t, g, "end")
		if g.phase != EndedPhase || g.Snapshot().Battle.Winner != side || len(g.LegalCommands()) != 0 {
			t.Fatalf("wrong result for capturing side %d", side)
		}
	}
	g, _ := New(CTF, 42)
	selectCTFLeaders(t, g)
	for i := 0; i < turnLimit; i++ {
		gameStep(t, g, "end")
	}
	if g.phase != EndedPhase || g.Snapshot().Battle.Winner != draw {
		t.Fatal("CTF did not draw at the turn limit")
	}
}
