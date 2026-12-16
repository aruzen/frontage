package maingame

import (
	"maps"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"

	"frontage/pkg/engine/model"
)

func totalCost(def CardDefinition) int {
	total := 0
	for _, amount := range def.materialCost {
		total += amount
	}
	return total
}

func generatedCards(config CardGeneration, rounds int) []CardDefinition {
	var cards []CardDefinition
	for seed := range int64(rounds) {
		_, catalog := generateDecks(rand.New(rand.NewSource(seed)), config, [2]model.Material{model.AETHER, model.GEO})
		for _, key := range slices.Sorted(maps.Keys(catalog)) {
			cards = append(cards, catalog[key])
		}
	}
	return cards
}

func TestGeneratedDecksAreSeededAndOpaque(t *testing.T) {
	colors := [2]model.Material{model.PYRO, model.HYDRO}
	config := DefaultCardGeneration()
	decks, catalog := generateDecks(rand.New(rand.NewSource(7)), config, colors)
	again, catalogAgain := generateDecks(rand.New(rand.NewSource(7)), config, colors)
	if !reflect.DeepEqual(decks, again) || !reflect.DeepEqual(catalog, catalogAgain) {
		t.Fatal("the same seed produced different decks")
	}
	if other, _ := generateDecks(rand.New(rand.NewSource(8)), config, colors); reflect.DeepEqual(decks, other) {
		t.Fatal("different seeds produced the same decks")
	}
	for side, deck := range decks {
		if len(deck) != len(startingDeck(colors[side])) {
			t.Fatalf("P%d deck has %d cards, want the starter size", side+1, len(deck))
		}
		for _, key := range deck {
			if _, ok := catalog.find(key); !ok {
				t.Fatalf("deck references unknown card %s", key)
			}
		}
	}
	if len(catalog) == 0 {
		t.Fatal("no cards were generated")
	}
	for key, def := range catalog {
		if !strings.HasPrefix(key, "gen_") || def.Key != key {
			t.Fatalf("generated card has a non-opaque key %q", key)
		}
		if _, implemented := cardDefinitions[key]; implemented {
			t.Fatalf("generated key %s shadows an implemented card", key)
		}
	}
}

func TestGeneratedCardsFollowTheCostCurve(t *testing.T) {
	onCurve := DefaultCardGeneration()
	onCurve.OffCurveShare = 0
	kinds := make(map[cardKind]int)
	harmless := 0
	for _, def := range generatedCards(onCurve, 200) {
		kinds[def.Kind]++
		if def.Kind == unitCard && def.ATK == 0 {
			harmless++
		}
		fair, cost := curveCost(def), totalCost(def)
		clamped := cost == 0 && fair < 0 || cost == maxGeneratedCost && fair > maxGeneratedCost
		if math.Abs(float64(cost)-fair) > 0.5+1e-9 && !clamped {
			t.Errorf("%+v costs %d, curve says %.2f", def, cost, fair)
		}
		inRange := cost >= 0 && cost <= maxGeneratedCost
		switch def.Kind {
		case unitCard:
			inRange = inRange && def.HP >= 1 && def.HP <= maxGeneratedHP && def.ATK >= 0 && def.ATK <= maxGeneratedATK &&
				def.Range >= 1 && def.Range < len(rangeWeights)
		case damageCard:
			inRange = inRange && def.Value >= 1 && def.Value <= maxGeneratedDamage
		case healCard:
			inRange = inRange && def.Value >= 1 && def.Value <= maxGeneratedHeal
		case drawSpell:
			inRange = inRange && def.Value >= 1 && def.Value <= maxGeneratedDraw
		case compositeCard:
			inRange = inRange && len(def.effects) >= 2 && len(def.effects) <= 3
		}
		if !inRange {
			t.Errorf("generated card is out of range: %+v", def)
		}
	}
	for _, kind := range generatedKinds {
		if kinds[kind] == 0 {
			t.Errorf("no %s card was generated", kind)
		}
	}
	if share := float64(harmless) / float64(kinds[unitCard]); share > 2*zeroAttackChance {
		t.Errorf("%.2f of generated units cannot attack", share)
	}

	config := DefaultCardGeneration()
	cards := generatedCards(config, 200)
	off := 0
	for _, def := range cards {
		if shift := abs(totalCost(def) - clampRound(curveCost(def), 0, maxGeneratedCost)); shift > 0 {
			if shift > 2 {
				t.Errorf("%+v is %d away from the curve", def, shift)
			}
			off++
		}
	}
	if share := float64(off) / float64(len(cards)); math.Abs(share-config.OffCurveShare) > 0.05 {
		t.Fatalf("off-curve share %.3f, want about %.2f", share, config.OffCurveShare)
	}
}

func TestCostCurveTracksImplementedCards(t *testing.T) {
	total, count := 0.0, 0
	for _, key := range slices.Sorted(maps.Keys(cardDefinitions)) {
		def := cardDefinitions[key]
		if def.Kind == landCard {
			continue
		}
		total += math.Abs(float64(totalCost(def)) - curveCost(def))
		count++
	}
	if mean := total / float64(count); mean > 0.5 {
		t.Fatalf("implemented cards are %.2f away from the cost curve on average; refit the generator", mean)
	}
}

func TestStableDecksCanPayForTheirCards(t *testing.T) {
	config := DefaultCardGeneration()
	config.UnstableDeckShare = 0
	materials := model.EnumerateMaterial()
	for seed := range 100 {
		colors := [2]model.Material{materials[seed%len(materials)], materials[(seed+5)%len(materials)]}
		decks, catalog := generateDecks(rand.New(rand.NewSource(int64(seed))), config, colors)
		for side, deck := range decks {
			available := map[model.Material]bool{colors[side]: true}
			lands, units := 0, 0
			for _, key := range deck {
				if def, _ := catalog.find(key); def.Kind == landCard {
					available[def.produces] = true
					lands++
				}
			}
			for _, key := range deck {
				def, _ := catalog.find(key)
				for material := range def.materialCost {
					if !available[material] {
						t.Fatalf("seed %d: %s costs %s without a matching land", seed, key, material.Name())
					}
				}
				for _, material := range def.landTypes {
					if !available[material] {
						t.Fatalf("seed %d: %s requires %s without a matching land", seed, key, material.Name())
					}
				}
				if def.Kind == unitCard {
					units++
				}
			}
			if units < (len(deck)-lands)/3 {
				t.Fatalf("seed %d: P%d deck has only %d units", seed, side+1, units)
			}
		}
	}
}

func TestImplementedShareControlsTheMix(t *testing.T) {
	for _, share := range []float64{0, DefaultCardGeneration().ImplementedShare, 1} {
		config := DefaultCardGeneration()
		config.ImplementedShare = share
		implemented, slots := 0, 0
		for seed := range int64(200) {
			decks, catalog := generateDecks(rand.New(rand.NewSource(seed)), config, [2]model.Material{model.FAITH, model.MELO})
			for _, deck := range decks {
				for _, key := range deck {
					if def, _ := catalog.find(key); def.Kind == landCard {
						continue
					}
					slots++
					if _, generated := catalog[key]; !generated {
						implemented++
					}
				}
			}
		}
		// Slots reserved for units are always generated, so the share can fall slightly short.
		if got := float64(implemented) / float64(slots); got > share+0.02 || got < share-0.06 {
			t.Errorf("implemented share %.3f, want about %.2f", got, share)
		}
	}
}

func TestCTFWithGeneratedCardsAcceptsEveryLegalCommand(t *testing.T) {
	config := DefaultCardGeneration()
	played := 0
	for seed := range int64(4) {
		g, err := NewWithRules(CTF, seed, Rules{CardGeneration: &config})
		if err != nil {
			t.Fatal(err)
		}
		selectCTFLeaders(t, g)
		if len(g.battle.catalog) == 0 {
			t.Fatalf("seed %d: no generated cards were dealt", seed)
		}
		random := rand.New(rand.NewSource(seed))
		for step := 0; g.phase == BattlePhase; step++ {
			if step == 1000 {
				t.Fatalf("seed %d: the game did not end", seed)
			}
			legal := g.LegalCommands()
			c := legal[len(legal)-1]
			if random.Intn(10) > 0 {
				c = legal[random.Intn(len(legal))]
			}
			if c.Kind == "play" {
				if _, generated := g.battle.catalog[string(g.battle.player(g.battle.side()).Hand[c.Index].LocalizeTag())]; generated {
					played++
				}
			}
			if err := g.Apply(c); err != nil {
				t.Fatalf("seed %d: legal command %s failed: %v", seed, c, err)
			}
		}
	}
	if played == 0 {
		t.Fatal("no generated card was played")
	}
}

func TestCardGenerationRules(t *testing.T) {
	config := DefaultCardGeneration()
	if _, err := NewWithRules(Story, 1, Rules{CardGeneration: &config}); err == nil {
		t.Fatal("generated cards were accepted in story mode")
	}
	for _, invalid := range []CardGeneration{
		{DeckSize: minGeneratedDeck - 1}, {DeckSize: maxGeneratedDeck + 1}, {OffCurveShare: -0.1},
		{ImplementedShare: 1.5}, {UnstableDeckShare: math.NaN()},
	} {
		if _, err := NewWithRules(CTF, 1, Rules{CardGeneration: &invalid}); err == nil {
			t.Fatalf("invalid generation settings were accepted: %+v", invalid)
		}
	}
	g, err := NewWithRules(CTF, 1, Rules{CardGeneration: &config})
	if err != nil {
		t.Fatal(err)
	}
	config.DeckSize = maxGeneratedDeck
	selectCTFLeaders(t, g)
	player := g.battle.player(0)
	if got, want := len(player.Hand)+len(player.MainDeck), len(startingDeck(g.leaders[0].material)); got != want {
		t.Fatalf("deck has %d cards after the caller changed its settings, want %d", got, want)
	}
}
