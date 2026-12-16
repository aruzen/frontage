package maingame

import (
	"math/rand"
	"slices"
	"strings"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

func fixtureBattle(size int, goal objective) *battle {
	return newBattle(size, goal, [2][]string{}, rand.New(rand.NewSource(1)), Rules{}, [2]leaderDefinition{}, nil)
}

func battleStep(t *testing.T, b *battle, text string) *battle {
	t.Helper()
	command, err := ParseCommand(text)
	if err != nil {
		t.Fatal(err)
	}
	next, err := b.trial(command)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return next
}

func TestBattleConstructionAndIncomeCaps(t *testing.T) {
	b := leaderBattle(5)
	b.player(0).Hand = model.Cards{makeCard("geo_builder"), makeCard("land_geo"), makeCard("land_geo")}
	if err := b.startTurn(); err != nil {
		t.Fatal(err)
	}
	b = battleStep(t, b, "play 1 B5")
	build, _ := ParseCommand("skill B5 build")
	if _, err := b.trial(build); err == nil {
		t.Fatal("newly summoned architect built a wall")
	}
	b = battleStep(t, b, "play 1 B5") // Land can share a tile with a unit.
	b = battleStep(t, b, "end")
	b = battleStep(t, b, "end")
	before := b
	b = battleStep(t, b, "skill B5 build")
	point := pkg.Point{X: 1, Y: 4}
	w, exists := b.wall(point)
	if !exists || w.hp != wallHP || b.piece(point) != nil || before.piece(point) == nil || b.supply(0) != before.supply(0)-1 {
		t.Fatal("construction failed to replace the architect atomically")
	}
	extraLand, _ := ParseCommand("play 1 D5")
	if _, err := b.trial(extraLand); err == nil {
		t.Fatal("construction and land placement did not share the cap")
	}
	for range 2 {
		b = battleStep(t, battleStep(t, b, "end"), "end")
	}
	if b.supply(0) != 7 {
		t.Fatalf("unexpected supply after four turns: %d", b.supply(0))
	}
	for _, want := range []int{9, maxSupply} {
		b = battleStep(t, battleStep(t, b, "end"), "end")
		if got := b.supply(0); got != want {
			t.Fatalf("supply on own turn %d = %d, want %d", b.ownTurns[0], got, want)
		}
	}
}

func TestStoryBattleOutcomes(t *testing.T) {
	t.Run("elimination", func(t *testing.T) {
		b := fixtureBattle(3, eliminate)
		addBattleUnit(b, 1, "aero_scout", pkg.Point{X: 0, Y: 0})
		b.player(0).Hand = model.Cards{makeCard("aether_radiance")}
		if got := battleStep(t, b, "play 1 A1").winner; got != 0 {
			t.Fatalf("eliminating last enemy returned winner %d", got)
		}
	})
	t.Run("occupation", func(t *testing.T) {
		b := fixtureBattle(5, siege)
		addBattleUnit(b, 0, "aether_warden", pkg.Point{X: 2, Y: 3})
		b = battleStep(t, b, "move C4 C3")
		if b.winner != ongoing || battleStep(t, b, "end").winner != 0 {
			t.Fatal("occupation did not resolve at end of turn")
		}
	})
	t.Run("boss and simultaneous defeat", func(t *testing.T) {
		b := fixtureBattle(7, boss)
		b.piece(pkg.Point{X: 3, Y: 0}).(model.MutablePiece).SetHP(3)
		b.player(0).Hand = model.Cards{makeCard("aether_radiance")}
		if battleStep(t, b, "play 1 D1").winner != 0 {
			t.Fatal("boss defeat did not end the battle")
		}
		b.board.RemovePiece(pkg.Point{X: 3, Y: 0})
		b.board.RemovePiece(pkg.Point{X: 3, Y: 6})
		b.checkOutcome()
		if b.winner != 1 {
			t.Fatal("simultaneous leader defeat did not count as a loss")
		}
	})
	t.Run("turn limit", func(t *testing.T) {
		b := fixtureBattle(5, siege)
		b.endedTurns = turnLimit - 1
		if battleStep(t, b, "end").winner != 1 {
			t.Fatal("time limit did not end the battle")
		}
	})
}

func TestWallBlocksLandingAndCanBeDestroyed(t *testing.T) {
	b := fixtureBattle(5, siege)
	addBattleUnit(b, 0, "allegro_knight", pkg.Point{X: 0, Y: 3})
	b.board.SetStructure(pkg.Point{X: 1, Y: 3}, wall{id: uuid.New(), side: 1, hp: 6})
	b.player(0).Hand = model.Cards{makeCard("aero_updraft"), makeCard("aether_warden"), makeCard("aether_radiance")}
	b.player(0).SetMaterials(model.Materials{model.AERO: 1, model.AETHER: 3})
	for _, text := range []string{"move A4 B4", "play 1 A4 B4", "play 2 B4"} {
		c, _ := ParseCommand(text)
		if _, err := b.trial(c); err == nil {
			t.Fatalf("wall did not block %s", text)
		}
	}
	b = battleStep(t, b, "attack A4 B4")
	b = battleStep(t, b, "play 3 B4")
	if !b.vacant(pkg.Point{X: 1, Y: 3}) {
		t.Fatal("combined attack and spell did not clear wall")
	}
}

func TestPrimaCanFundCardPlayAndConstruction(t *testing.T) {
	b := leaderBattle(5)
	architect := makeCard("geo_builder").(model.MutableCard)
	architect.SetPlayCost(model.Materials{model.PYRO: 1, model.HYDRO: 1})
	b.player(0).Hand = model.Cards{architect}
	b.player(0).SetMaterials(model.Materials{model.PYRO: 1, model.PRIMA: 2})
	command, _ := ParseCommand("play 1 B5")
	b.rules.MaterialPayment = model.NewMaterialPaymentRules(model.HYDRO)
	if _, err := b.trial(command); err == nil {
		t.Fatal("played card using Prima for an excluded material")
	}
	b.rules.MaterialPayment = model.MaterialPaymentRules{}
	found := false
	for _, legal := range b.legal() {
		found = found || legal.String() == command.String()
	}
	if !found {
		t.Fatal("the Prima-funded card was missing from legal moves")
	}
	b = battleStep(t, b, command.String())
	if balance := b.player(0).Materials(); balance[model.PYRO] != 0 || balance[model.PRIMA] != 1 {
		t.Fatalf("wrong balance after card play: %v", balance)
	}
	b = battleStep(t, battleStep(t, b, "end"), "end")
	if b.player(0).Materials()[model.PRIMA] != 1 {
		t.Fatal("land income overwrote Prima")
	}
	b.setSupply(0, 0)
	b = battleStep(t, b, "skill B5 build")
	if _, exists := b.wall(pkg.Point{X: 1, Y: 4}); !exists || b.player(0).Materials()[model.PRIMA] != 0 {
		t.Fatal("construction did not spend Prima")
	}
}

func TestEveryMaterialHasPlayableLand(t *testing.T) {
	for _, material := range model.EnumerateMaterial() {
		t.Run(material.Name(), func(t *testing.T) {
			b := fixtureBattle(5, siege)
			b.player(0).Hand = model.Cards{makeCard(landKey(material))}
			b = battleStep(t, b, "play 1 B5")
			before := b.player(0).Materials()[material]
			b = battleStep(t, b, "end")
			if enemy := b.player(1).Materials()[material]; material != model.AETHER && enemy != 0 {
				t.Fatalf("enemy received land income: %d", enemy)
			}
			b = battleStep(t, b, "end")
			want := before + 1
			if material == model.AETHER {
				want++ // Each side starts with an AETHER land.
			}
			view := b.view()
			if got := view.Players[0].Materials[material.Name()]; got != want {
				t.Fatalf("%s balance = %d, want %d", material.Name(), got, want)
			}
			tile := view.Cells[21].Land // B5
			if tile == nil || tile.Material != material.Name() || tile.Income != 1 {
				t.Fatalf("wrong land view: %+v", tile)
			}
		})
	}
}

func TestFactionSpellsDrawAndRefresh(t *testing.T) {
	b := leaderBattle(8)
	b.player(0).Hand = model.Cards{makeCard("melo_forecast")}
	b.player(0).MainDeck = model.Cards{makeCard("melo_shift"), makeCard("melo_observer")}
	b = battleStep(t, b, "play 1")
	if player := b.player(0); len(player.Hand) != 2 || len(player.MainDeck) != 0 ||
		len(player.Graveyard) != 1 || player.Materials()[model.MELO] != initialSupply-1 {
		t.Fatal("forecast did not spend MELO and draw two cards")
	}

	b = leaderBattle(7)
	b.player(0).Hand = model.Cards{makeCard("paleo_reprise")}
	point := pkg.Point{X: 1, Y: 4}
	addBattleUnit(b, 0, "paleo_relic", point)
	command, _ := ParseCommand("play 1 B5")
	if _, err := b.trial(command); err == nil {
		t.Fatal("refresh accepted an ally that can already act")
	}
	b.piece(point).(model.MutablePiece).SetUsedActionCost(1)
	b = battleStep(t, b, command.String())
	if b.piece(point).UsedActionCost() != 0 || b.player(0).Materials()[model.PALEO] != initialSupply-1 {
		t.Fatal("reprise did not spend PALEO and restore the unit's action")
	}
}

func TestMixedCardRequiresOwnedLandsInAdditionToPayment(t *testing.T) {
	b := fixtureBattle(5, siege)
	b.player(0).Hand = model.Cards{makeCard("ember_treant"), makeCard("land_pyro"), makeCard("land_naturo")}
	b.player(0).SetMaterials(model.Materials{model.PYRO: 1, model.PRIMA: 1})
	b.lands[pkg.Point{X: 1, Y: 0}] = land{Side: 1, Income: 1, Material: model.NATURO}
	command, _ := ParseCommand("play 1 B5")
	isLegal := func(b *battle) bool {
		return slices.ContainsFunc(b.legal(), func(c Command) bool { return c.String() == command.String() })
	}
	if _, err := b.trial(command); err == nil || !strings.Contains(err.Error(), "PYRO") || isLegal(b) {
		t.Fatalf("first land requirement did not block play: %v", err)
	}
	b = battleStep(t, b, "play 2 B5")
	if _, err := b.trial(command); err == nil || !strings.Contains(err.Error(), "NATURO") || isLegal(b) {
		t.Fatalf("opponent land or Prima satisfied land requirement: %v", err)
	}
	b = battleStep(t, b, "play 2 D5")
	card := b.view().Hand[0]
	if card.MaterialCost["PYRO"] != 1 || card.MaterialCost["NATURO"] != 1 ||
		!slices.Equal(card.RequiredLands, []string{"PYRO", "NATURO"}) {
		t.Fatalf("card view did not show the required lands and costs: %+v", card)
	}
	if !isLegal(b) {
		t.Fatal("card with both required lands and sufficient resources is missing from legal moves")
	}
	b = battleStep(t, b, command.String())
	balance := b.player(0).Materials()
	if b.piece(pkg.Point{X: 1, Y: 4}) == nil || balance[model.PYRO] != 0 ||
		balance[model.PRIMA] != 0 || len(b.lands) != 5 {
		t.Fatal("mixed card did not spend typed resources and Prima while keeping the lands")
	}
}
