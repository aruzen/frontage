package maingame

import (
	"math/rand"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

func fixtureBattle(size int, goal objective) *battle {
	return newBattle(size, goal, [2][]string{}, rand.New(rand.NewSource(1)), Rules{})
}

func addUnit(b *battle, side int, key string, point pkg.Point) {
	def := cardDefinitions[key]
	var skills []model.Skill
	if key == "architect" {
		skills = []model.Skill{constructionSkill{}}
	}
	piece := model.NewBasePiece(uuid.New(), b.player(side), point, def.HP, 0, def.ATK, offsets(1), offsets(def.Range), skills...)
	piece.SetLocalizeTag(pkg.LocalizeTag(key))
	b.board.SetPiece(point, piece)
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
	b := fixtureBattle(5, siege)
	b.player(0).Hand = model.Cards{makeCard("architect"), makeCard("field"), makeCard("field")}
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
		addUnit(b, 1, "archer", pkg.Point{X: 0, Y: 0})
		b.player(0).Hand = model.Cards{makeCard("bolt")}
		if got := battleStep(t, b, "play 1 A1").winner; got != 0 {
			t.Fatalf("eliminating last enemy returned winner %d", got)
		}
	})
	t.Run("occupation", func(t *testing.T) {
		b := fixtureBattle(5, siege)
		addUnit(b, 0, "guard", pkg.Point{X: 2, Y: 3})
		b = battleStep(t, b, "move C4 C3")
		if b.winner != ongoing || battleStep(t, b, "end").winner != 0 {
			t.Fatal("occupation did not resolve at end of turn")
		}
	})
	t.Run("boss and simultaneous defeat", func(t *testing.T) {
		b := fixtureBattle(7, boss)
		b.piece(pkg.Point{X: 3, Y: 0}).(model.MutablePiece).SetHP(3)
		b.player(0).Hand = model.Cards{makeCard("bolt")}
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
	addUnit(b, 0, "knight", pkg.Point{X: 0, Y: 3})
	b.board.SetStructure(pkg.Point{X: 1, Y: 3}, wall{id: uuid.New(), side: 1, hp: 6})
	b.player(0).Hand = model.Cards{makeCard("gate"), makeCard("guard"), makeCard("bolt")}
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
