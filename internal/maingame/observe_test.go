package maingame

import (
	"maps"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"testing"

	"frontage/pkg/engine/model"
)

type observation struct {
	board, global, hand []float32
	actions             []int32
}

func observeGame(g *Game) (observation, []Command) {
	legal := g.LegalCommands()
	o := observation{
		board: make([]float32, ObsBoardChannels*ObsCells), global: make([]float32, ObsGlobalSize),
		hand: make([]float32, ObsHandSlots*ObsCardSize), actions: make([]int32, len(legal)*ObsActionFields),
	}
	g.Observe(legal, o.board, o.global, o.hand)
	for i, c := range legal {
		g.EncodeCommand(c, o.actions[i*ObsActionFields:(i+1)*ObsActionFields])
	}
	return o, legal
}

func TestCardFeaturesIgnoreKeysAndNames(t *testing.T) {
	b := fixtureBattle(7, flag)
	slots := b.materialSlots(0)
	for _, key := range slices.Sorted(maps.Keys(cardDefinitions)) {
		def := cardDefinitions[key]
		renamed := def
		renamed.Key, renamed.Name = "gen_999", "試作"
		original, opaque := make([]float32, ObsCardSize), make([]float32, ObsCardSize)
		b.encodeCard(original, def, def.materialCost, 0, slots, true)
		b.encodeCard(opaque, renamed, renamed.materialCost, 0, slots, true)
		if !reflect.DeepEqual(original, opaque) {
			t.Fatalf("%s is encoded differently after renaming", key)
		}
	}
}

func TestObservationIsRotatedForTheSecondSide(t *testing.T) {
	g, err := New(CTF, 3)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := g.Apply(Command{Kind: "leader", Index: 0}); err != nil {
			t.Fatal(err)
		}
	}
	first, _ := observeGame(g)
	if err := g.Apply(Command{Kind: "end"}); err != nil {
		t.Fatal(err)
	}
	if g.ActiveSide() != 1 {
		t.Fatal("the second side is not to act")
	}
	second, _ := observeGame(g)
	if !reflect.DeepEqual(first.board, second.board) {
		for channel := range ObsBoardChannels {
			a, b := first.board[channel*ObsCells:(channel+1)*ObsCells], second.board[channel*ObsCells:(channel+1)*ObsCells]
			if !reflect.DeepEqual(a, b) {
				t.Fatalf("channel %d differs between the mirrored openings:\n%v\n%v", channel, a, b)
			}
		}
	}
	goal := slices.Index(first.board[boardGoal*ObsCells:(boardGoal+1)*ObsCells], 1)
	if goal != 1 {
		t.Fatalf("the goal castle is at cell %d, want the top row", goal)
	}
}

func TestDuelObservationHasNoCastlesOrWall(t *testing.T) {
	g, err := New(Duel, 3)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := g.Apply(Command{Kind: "leader", Index: 0}); err != nil {
			t.Fatal(err)
		}
	}
	first, _ := observeGame(g)
	channel := func(o observation, c int) []float32 { return o.board[c*ObsCells : (c+1)*ObsCells] }
	for cell, value := range channel(first, boardValid) {
		if value != 1 {
			t.Fatalf("cell %d is not playable on the open duel board", cell)
		}
	}
	for _, c := range []int{boardGoal, boardDefend} {
		if slices.Contains(channel(first, c), 1) {
			t.Fatalf("channel %d marks a castle in a duel", c)
		}
	}
	if err := g.Apply(Command{Kind: "end"}); err != nil {
		t.Fatal(err)
	}
	second, _ := observeGame(g)
	if !reflect.DeepEqual(first.board, second.board) {
		t.Fatal("the mirrored duel openings are observed differently")
	}
}

func TestObservationsStayInRangeDuringPlay(t *testing.T) {
	config := DefaultCardGeneration()
	for seed := range int64(8) {
		rules := Rules{}
		if seed%2 == 0 {
			rules.CardGeneration = &config
		}
		mode := []Mode{CTF, Duel}[seed/2%2]
		g, err := NewWithRules(mode, seed, rules)
		if err != nil {
			t.Fatal(err)
		}
		random := rand.New(rand.NewSource(seed))
		for range 2 {
			if err := g.Apply(Command{Kind: "leader", Index: random.Intn(len(leaderDefinitions))}); err != nil {
				t.Fatal(err)
			}
		}
		for g.phase == BattlePhase {
			o, legal := observeGame(g)
			for name, values := range map[string][]float32{"board": o.board, "global": o.global, "hand": o.hand} {
				for i, value := range values {
					if math.IsNaN(float64(value)) || value < -2 || value > 4 {
						t.Fatalf("seed %d: %s[%d] = %v", seed, name, i, value)
					}
				}
			}
			hand := g.battle.player(g.ActiveSide()).Hand
			for i, c := range legal {
				action := o.actions[i*ObsActionFields : (i+1)*ObsActionFields]
				for _, cell := range action[2:4] {
					if cell >= 0 && o.board[boardValid*ObsCells+int(cell)] != 1 {
						t.Fatalf("seed %d: %s points at an invalid cell %d", seed, c, cell)
					}
				}
				switch c.Kind {
				case "play":
					if action[0] != ActionPlay || int(action[1]) != c.Index || action[1] >= int32(len(hand)) {
						t.Fatalf("seed %d: %s is encoded as %v", seed, c, action)
					}
					if o.hand[c.Index*ObsCardSize+cardPlayable] != 1 {
						t.Fatalf("seed %d: %s is legal but its card is not marked playable", seed, c)
					}
				case "skill":
					if action[0] != ActionSkill || action[4] < 0 {
						t.Fatalf("seed %d: %s is encoded as %v", seed, c, action)
					}
				case "end":
					if action[0] != ActionEnd || i != len(legal)-1 {
						t.Fatalf("seed %d: end is encoded as %v at %d", seed, action, i)
					}
				}
			}
			c := legal[random.Intn(len(legal))]
			if random.Intn(8) == 0 {
				c = legal[len(legal)-1]
			}
			if err := g.Apply(c); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestMaterialsAreOrderedByLeaderColor(t *testing.T) {
	b := fixtureBattle(7, flag)
	b.primary = [2]model.Material{model.GEO, model.MELO}
	if slots := b.materialSlots(0); slots[model.GEO] != 0 || slots[model.MELO] != 1 || len(slots) != materialCount {
		t.Fatalf("side 0 slots %v", slots)
	}
	if slots := b.materialSlots(1); slots[model.MELO] != 0 || slots[model.GEO] != 1 {
		t.Fatalf("side 1 slots %v", slots)
	}
}
