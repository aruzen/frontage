package maingame

import (
	"reflect"
	"slices"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

func TestEveryLeaderStartsWithAPlayableFactionDeck(t *testing.T) {
	cardOwners := make(map[string]model.Material)
	for index, leader := range leaderDefinitions {
		t.Run(leader.material.Name(), func(t *testing.T) {
			g, _ := New(Story, 42)
			if err := g.Apply(Command{Kind: "leader", Index: index}); err != nil {
				t.Fatal(err)
			}
			if len(g.deck) != 14 || g.battle.primary[0] != leader.material ||
				g.battle.supply(0) != initialSupply+1 || g.battle.lands[g.battle.leaderStart(0)].Material != leader.material {
				t.Fatal("leader did not start with its own 14-card deck, matching stock, and matching core land")
			}
			composites := 0
			for _, key := range g.deck {
				def, ok := cardDefinitions[key]
				if !ok || (def.Kind == landCard && def.produces != leader.material) ||
					(def.Kind != landCard && (len(def.materialCost) != 1 || def.materialCost[leader.material] == 0)) {
					t.Fatalf("invalid card for this deck: %s", key)
				}
				if previous := cardOwners[key]; previous != nil && previous != leader.material {
					t.Fatalf("starter card shared with %s: %s", previous.Name(), key)
				}
				cardOwners[key] = leader.material
				if def.Kind == compositeCard && len(def.effects) > 1 {
					composites++
				}
			}
			if composites != 1 {
				t.Fatalf("starter deck has %d composite cards, want 1", composites)
			}
			if !slices.ContainsFunc(g.LegalCommands(), func(c Command) bool {
				return c.Kind == "play" && g.battle.catalog.isUnit(g.battle.player(0).Hand[c.Index])
			}) {
				t.Fatal("opening hand had no playable unit")
			}
		})
	}
}

func gameStep(t *testing.T, g *Game, text string) {
	t.Helper()
	t.Logf("replay: %s", text)
	command, err := ParseCommand(text)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Apply(command); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
}

func TestTerritorySurvivesExpansionAndMerchantUpdatesDeck(t *testing.T) {
	g, err := New(Story, 1)
	if err != nil {
		t.Fatal(err)
	}
	gameStep(t, g, "leader 1")
	front := pkg.Point{X: 2, Y: 1}
	back := pkg.Point{X: 2, Y: 2}
	w := wall{id: uuid.New(), side: 0, hp: 3}
	g.battle.board.SetStructure(back, w)
	g.battle.board.SetStructure(front, wall{id: uuid.New(), side: 0, hp: 5})
	g.battle.lands[back] = land{Side: 0, Income: 2, Material: model.AETHER}
	g.battle.lands[pkg.Point{X: 0, Y: 2}] = land{Side: 0, Income: 1, Material: model.NATURO}
	addBattleUnit(g.battle, 0, "aether_warden", pkg.Point{X: 0, Y: 2})
	usedHand := g.battle.player(0).Hand[0].Id()
	g.battle.player(0).SetMaterials(model.Materials{model.AETHER: 10, model.NATURO: 10})
	g.battle.winner = 0
	g.finishBattle()
	gameStep(t, g, "reward 1")
	gameStep(t, g, "merchant")
	gameStep(t, g, "buy 1")
	if g.phase != BattlePhase || g.battle.size() != 5 || g.gold != 0 || len(g.deck) != len(startingDeck(model.AETHER))+2 || g.battle.supply(0) != 8 {
		t.Fatalf("incorrect transition: stage %d, phase %s, gold %d, supply %d", g.stage, g.phase, g.gold, g.battle.supply(0))
	}
	atFive := pkg.Point{X: 3, Y: 4}
	if carried, ok := g.battle.wall(atFive); !ok || carried != w || g.battle.lands[atFive].Income != 2 {
		t.Fatal("home territory was not preserved")
	}
	if g.battle.lands[pkg.Point{X: 1, Y: 4}].Material != model.NATURO || g.battle.player(0).Materials()[model.NATURO] != carrySupply+1 {
		t.Fatal("typed land or capped materials did not carry over")
	}
	if _, ok := g.battle.board.GetStructure(w.id); !ok {
		t.Fatal("carried wall cannot be found by ID")
	}
	if _, ok := g.battle.wall(pkg.Point{X: 3, Y: 3}); ok || g.battle.piece(pkg.Point{X: 1, Y: 4}) != nil {
		t.Fatal("frontline wall or unit survived the encounter transition")
	}
	if _, exists := g.battle.player(0).Hand.FindById(usedHand); exists {
		t.Fatal("old hand instance survived the encounter transition")
	}
	g.battle.setSupply(0, 10)
	g.battle.winner = 0
	g.finishBattle()
	gameStep(t, g, "skip")
	gameStep(t, g, "pray")
	atSeven := pkg.Point{X: 4, Y: 6}
	if g.battle.size() != 7 || g.battle.supply(0) != maxSupply || g.battle.lands[atSeven].Income != 2 {
		t.Fatal("prayer, carry cap, or board expansion failed")
	}
	if carried, ok := g.battle.wall(atSeven); !ok || carried.hp != 3 {
		t.Fatal("wall lost HP on second expansion")
	}
	if g.battle.lands[pkg.Point{X: 2, Y: 6}].Material != model.NATURO || g.battle.player(0).Materials()[model.NATURO] != carrySupply+1 {
		t.Fatal("typed land or capped materials did not carry over to the final battle")
	}
}

func TestMerchantRemovalAndInvalidChoice(t *testing.T) {
	g, _ := New(Story, 4)
	gameStep(t, g, "leader 1")
	want := append([]string{g.deck[0]}, g.deck[2:]...)
	g.battle.winner = 0
	g.finishBattle()
	gameStep(t, g, "skip")
	gameStep(t, g, "merchant")
	before := g.battle
	if err := g.Apply(Command{Kind: "remove", Index: len(g.deck)}); err == nil || g.battle != before || g.gold != 1 {
		t.Fatal("invalid merchant choice changed the run")
	}
	gameStep(t, g, "remove 2")
	if !reflect.DeepEqual(g.deck, want) || g.gold != 0 || g.stage != 1 {
		t.Fatal("merchant did not remove the selected card")
	}
}

func TestStoryLossEndsRunWithoutRewards(t *testing.T) {
	g, _ := New(Story, 42)
	gameStep(t, g, "leader 1")
	g.battle.endedTurns = turnLimit - 1
	gameStep(t, g, "end")
	if g.phase != LostPhase || g.gold != 0 || len(g.LegalCommands()) != 0 {
		t.Fatal("a story loss incorrectly granted a reward or allowed further commands")
	}
}

func TestStoryRunCanBeCleared(t *testing.T) {
	g, _ := New(Story, 42)
	gameStep(t, g, "leader 1")
	for turn := 0; turn < 240 && g.phase != WonPhase && g.phase != LostPhase; turn++ {
		switch g.phase {
		case BattlePhase:
			for actions := 0; actions <= 32 && g.phase == BattlePhase; actions++ {
				c := Command{Kind: "end"}
				if actions < 32 {
					c = g.battle.bestCommand()
					if g.stage == 2 {
						for _, candidate := range g.LegalCommands() {
							if candidate.Kind == "play" && len(candidate.Points) > 0 && candidate.Points[len(candidate.Points)-1] == (pkg.Point{X: 3, Y: 0}) &&
								cardDefinitions[string(g.battle.player(0).Hand[candidate.Index].LocalizeTag())].Kind == damageCard {
								c = candidate
								break
							}
						}
					}
				}
				gameStep(t, g, c.String())
				if c.Kind == "end" {
					break
				}
			}
		case RewardPhase:
			index := slices.Index(g.offers, "aether_radiance")
			gameStep(t, g, Command{Kind: "reward", Index: max(0, index)}.String())
		case BranchPhase:
			if g.stage == 0 {
				gameStep(t, g, "merchant")
			} else {
				gameStep(t, g, "pray")
			}
		case MerchantPhase:
			index := slices.Index(g.offers, "aether_radiance")
			gameStep(t, g, Command{Kind: "buy", Index: max(0, index)}.String())
		}
	}
	if g.phase != WonPhase {
		t.Fatalf("seed %d did not clear: stage=%d phase=%s turn=%d boss=%v", g.seed, g.stage+1, g.phase, g.battle.endedTurns, g.battle.piece(pkg.Point{X: 3, Y: 0}))
	}
}
