package samplegame

import (
	"reflect"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/logic"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

func readyArchitect(t *testing.T) (*Game, uuid.UUID) {
	t.Helper()
	g := prepareCard(t, "architect")
	apply(t, g, "play 1 B4")
	actor := g.at(testPoint("B4"))
	if err := g.setActionCost(actor.Id(), 0); err != nil {
		t.Fatal(err)
	}
	return g, actor.Id()
}

func putTestStructure(t *testing.T, g *Game, side int, position string) uuid.UUID {
	t.Helper()
	point := testPoint(position)
	if g.occupied(point) {
		t.Fatal("structure fixture position is occupied")
	}
	id := uuid.New()
	g.Board.SetStructure(point, sampleStructure{id: id, owner: g.player(side).ID(), hp: BarricadeHP})
	return id
}

func assertConstructionUnchanged(t *testing.T, g, before *Game, board *model.Board) {
	t.Helper()
	if g.Board != board || g.Mana(0) != before.Mana(0) || g.Mana(1) != before.Mana(1) ||
		!reflect.DeepEqual(g.Stats, before.Stats) || !reflect.DeepEqual(g.Events, before.Events) ||
		!reflect.DeepEqual(g.frozen, before.frozen) || !reflect.DeepEqual(g.poisoned, before.poisoned) || !reflect.DeepEqual(g.shields, before.shields) ||
		!reflect.DeepEqual(g.Structures(), before.Structures()) {
		t.Fatal("operation changed the live game")
	}
}

func TestArchitectBuildReplacesUnitWithoutDeath(t *testing.T) {
	g := New(1)
	if len(g.Hand(0)) != 6 || g.Hand(0)[5].LocalizeTag() != "architect" {
		t.Fatal("architect should be available in the opening hand")
	}
	apply(t, g, "play 6 B4")
	actor := g.at(testPoint("B4"))
	if !actor.HaveSkill(BuildSkillTag) || g.SkillAvailable(actor.Position(), BuildSkillTag) {
		t.Fatal("summon lost its skill or bypassed summoning sickness")
	}
	command, _ := ParseCommand("skill B4 build")
	beforeBoard, before := g.Board, g.clone()
	if g.Apply(command) == nil {
		t.Fatal("newly summoned architect used a skill")
	}
	assertConstructionUnchanged(t, g, before, beforeBoard)
	apply(t, g, "play 4 B4") // Haste enables the skill during the summoning turn.
	if !g.SkillAvailable(actor.Position(), BuildSkillTag) {
		t.Fatal("haste did not enable the construction skill")
	}
	g.poisoned[actor.Id()], g.shields[actor.Id()] = 2, 3
	oldBoard := g.Board
	apply(t, g, "skill B4 build")
	structures := g.Structures()
	if g.at(testPoint("B4")) != nil || len(structures) != 1 || structures[0].Position != testPoint("B4") || structures[0].Side != 0 || structures[0].HP != 6 {
		t.Fatalf("architect was not replaced by an owned structure: %+v", structures)
	}
	if g.Mana(0) != 0 || g.Stats.Skills != 1 || g.Stats.StructuresBuilt != 1 || g.Stats.Deaths != 0 || g.Stats.StructuresDestroyed != 0 {
		t.Fatalf("wrong skill cost or construction statistics: mana=%d stats=%+v", g.Mana(0), g.Stats)
	}
	if g.PoisonTurns(actor.Id()) != 0 || g.Shield(actor.Id()) != 0 || g.Shield(structures[0].ID) != 0 {
		t.Fatal("consumed architect kept or transferred its statuses")
	}
	if oldBoard.Entities()[1][3] == nil || oldBoard.Structures()[1][3] != nil {
		t.Fatal("construction modified an earlier board")
	}
}

func TestConstructionValidationIsAtomic(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*Game, model.MutablePiece)
		text  string
	}{
		{"spent action", func(_ *Game, actor model.MutablePiece) { actor.SetUsedActionCost(1) }, "skill B4 build"},
		{"frozen", func(g *Game, actor model.MutablePiece) { g.frozen[actor.Id()] = 1 }, "skill B4 build"},
		{"insufficient mana", func(g *Game, _ model.MutablePiece) { g.player(0).SetMaterials(model.Materials{}) }, "skill B4 build"},
		{"enemy actor", func(g *Game, actor model.MutablePiece) { actor.SetOwner(g.player(1)) }, "skill B4 build"},
		{"missing skill", func(_ *Game, actor model.MutablePiece) { actor.RemoveSkill(buildSkill{}) }, "skill B4 build"},
		{"unknown skill", nil, "skill B4 nonexistent"},
		{"empty source", nil, "skill A4 build"},
		{"action limit", func(g *Game, _ model.MutablePiece) { g.turnActions = 32 }, "skill B4 build"},
		{"finished game", func(g *Game, _ model.MutablePiece) { g.Winner = 1 }, "skill B4 build"},
		{"occupied structure layer", func(g *Game, actor model.MutablePiece) {
			g.Board.SetStructure(actor.Position(), sampleStructure{id: uuid.New(), owner: g.player(0).ID(), hp: 6})
		}, "skill B4 build"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, id := readyArchitect(t)
			actor, _ := g.Board.GetPiece(id)
			if tc.setup != nil {
				tc.setup(g, actor.(model.MutablePiece))
			}
			board, before := g.Board, g.clone()
			command, err := ParseCommand(tc.text)
			if err != nil {
				t.Fatal(err)
			}
			if g.Apply(command) == nil {
				t.Fatal("invalid construction succeeded")
			}
			assertConstructionUnchanged(t, g, before, board)
			if _, exists := g.Board.GetPiece(id); !exists {
				t.Fatal("rejected skill consumed its actor")
			}
		})
	}
}

type failingConstructionSkill struct{ buildSkill }
type failingConstructionAction struct{ buildAction }

func (failingConstructionSkill) Action() logic.EffectAction { return failingConstructionAction{} }
func (failingConstructionAction) Solve(*model.Board, logic.ActionState, logic.EffectContext) (*model.Board, logic.Summary) {
	return nil, nil
}

func TestFailedConstructionEffectDoesNotChargeManaOrConsumeActor(t *testing.T) {
	g, id := readyArchitect(t)
	actor, _ := g.Board.GetPiece(id)
	mutable := actor.(model.MutablePiece)
	mutable.RemoveSkill(buildSkill{})
	mutable.AddSkill(failingConstructionSkill{})
	board, before := g.Board, g.clone()
	command, _ := ParseCommand("skill B4 build")
	if g.Apply(command) == nil {
		t.Fatal("failed effect was reported as a successful skill")
	}
	assertConstructionUnchanged(t, g, before, board)
	if _, exists := g.Board.GetPiece(id); !exists {
		t.Fatal("failed effect consumed the architect")
	}
}

func TestStructuresBlockLandingAndCanBeDestroyed(t *testing.T) {
	g, _ := readyArchitect(t)
	apply(t, g, "skill B4 build")
	structure := g.Structures()[0]
	oldBoard := g.Board
	addUnit(t, g, 0, "soldier", "A4")
	for _, tc := range []struct{ card, text string }{
		{"soldier", "play 1 B4"}, {"blink", "play 1 A4 B4"}, {"soldier", "move A4 B4"},
	} {
		def, _ := DefinitionFor(pkg.LocalizeTag(tc.card))
		g.player(0).Hand = model.Cards{newCard(def)}
		board, before := g.Board, g.clone()
		command, _ := ParseCommand(tc.text)
		if g.Apply(command) == nil {
			t.Fatalf("structure did not block %s", tc.text)
		}
		assertConstructionUnchanged(t, g, before, board)
	}
	addUnit(t, g, 1, "archer", "B3")
	apply(t, g, "end")
	apply(t, g, "attack B3 B4")
	if g.Structures()[0].HP != 4 {
		t.Fatal("attack did not damage the structure")
	}
	fireball, _ := DefinitionFor("fireball")
	g.player(1).Hand = model.Cards{newCard(fireball)}
	apply(t, g, "play 1 B4")
	if len(g.Structures()) != 0 || g.Stats.StructuresDestroyed != 1 || g.Stats.Deaths != 0 || g.Shield(structure.ID) != 0 {
		t.Fatal("structure destruction or its statistics were incorrect")
	}
	if old := oldBoard.Structures()[1][3].(sampleStructure); old.hp != 6 {
		t.Fatal("structure damage leaked into an earlier board")
	}
	apply(t, g, "end")
	apply(t, g, "move A4 B4")
}

func TestStructureShieldsRepairsAndAreaDamage(t *testing.T) {
	t.Run("shield and healing", func(t *testing.T) {
		g, _ := readyArchitect(t)
		apply(t, g, "skill B4 build")
		structure := g.Structures()[0]
		if err := g.changeHP(structure.ID, -4); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"barrier", "heal", "renewal"} {
			def, _ := DefinitionFor(pkg.LocalizeTag(key))
			g.player(0).Hand = model.Cards{newCard(def)}
			text := "play 1 B4"
			if key == "renewal" {
				text = "play 1"
			}
			apply(t, g, text)
			if key == "barrier" {
				if err := g.changeHP(structure.ID, -4); err != nil {
					t.Fatal(err)
				}
				if g.Structures()[0].HP != 1 || g.Shield(structure.ID) != 0 {
					t.Fatal("structure shield was ignored or applied twice")
				}
			}
		}
		if g.Structures()[0].HP != 6 {
			t.Fatal("repair did not cap structure HP")
		}
	})
	t.Run("chain, storm and drain include structures", func(t *testing.T) {
		g := prepareCard(t, "chain_lightning")
		primary := putTestStructure(t, g, 1, "C2")
		neighbor := putTestStructure(t, g, 1, "D2")
		enemy := addUnit(t, g, 1, "soldier", "B2")
		ally := addUnit(t, g, 0, "soldier", "C3")
		core, _ := g.Board.GetPiece(g.CoreIDs[0])
		core.(model.MutablePiece).SetHP(14)
		apply(t, g, "play 1 C2")
		first, _ := g.targetByID(primary)
		second, _ := g.targetByID(neighbor)
		if first.hp != 3 || second.hp != 5 || pieceHP(g, enemy.Id()) != 3 || pieceHP(g, ally.Id()) != 4 || g.CoreHealth(1) != 19 {
			t.Fatal("chain targeting mixed units and structures failed")
		}
		for _, key := range []string{"storm", "drain"} {
			def, _ := DefinitionFor(pkg.LocalizeTag(key))
			g.player(0).Hand = model.Cards{newCard(def)}
			text := "play 1"
			if key == "drain" {
				text = "play 1 C2"
			}
			apply(t, g, text)
		}
		if _, exists := g.targetByID(primary); exists || g.Stats.StructuresDestroyed != 1 || g.CoreHealth(0) != 17 {
			t.Fatal("storm/drain did not destroy the structure and heal the core")
		}
	})
}

func TestUnitOnlySpellsRejectStructures(t *testing.T) {
	for _, key := range []string{"poison", "freeze", "haste", "rally", "weaken", "recall", "sacrifice", "blink"} {
		t.Run(key, func(t *testing.T) {
			g := prepareCard(t, key)
			side, position := 0, "B4"
			if key == "poison" || key == "freeze" || key == "weaken" || key == "recall" {
				side, position = 1, "B2"
			}
			putTestStructure(t, g, side, position)
			text := "play 1 " + position
			if key == "blink" {
				text += " E4"
			}
			command, _ := ParseCommand(text)
			board, before := g.Board, g.clone()
			if g.Apply(command) == nil {
				t.Fatal("unit-only spell affected a structure")
			}
			assertConstructionUnchanged(t, g, before, board)
		})
	}
}

func TestConstructionPreviewIsIsolatedAndAIUsesSkill(t *testing.T) {
	g, id := readyArchitect(t)
	board, before := g.Board, g.clone()
	legal := false
	for _, command := range g.LegalCommands() {
		legal = legal || command.String() == "skill B4 build"
	}
	best := g.BestCommand()
	if !legal || best.String() != "skill B4 build" || g.BestCommand().String() != best.String() {
		t.Fatalf("AI did not choose the legal construction skill: %s", best)
	}
	assertConstructionUnchanged(t, g, before, board)
	if _, exists := g.Board.GetPiece(id); !exists {
		t.Fatal("preview consumed the architect")
	}
	if err := g.Apply(best); err != nil {
		t.Fatal(err)
	}
	if len(g.Structures()) != 1 {
		t.Fatal("AI skill did not create a structure")
	}
}

func TestSkillCommandRoundTrip(t *testing.T) {
	command, err := ParseCommand("SKILL b4 BUILD")
	if err != nil || command.String() != "skill B4 build" {
		t.Fatalf("skill command did not round trip: %s / %v", command, err)
	}
	for _, text := range []string{"skill", "skill B4", "skill Z9 build", "skill B4 build C4"} {
		if _, err := ParseCommand(text); err == nil {
			t.Fatalf("accepted malformed skill command %q", text)
		}
	}
}

func TestCatalogueSkillListsAreIndependent(t *testing.T) {
	catalogue := Catalogue()
	for i := range catalogue {
		if catalogue[i].Key == "architect" {
			catalogue[i].Skills[0] = nil
		}
	}
	first, _ := DefinitionFor("architect")
	if len(first.Skills) != 1 || first.Skills[0] == nil {
		t.Fatal("changing a catalogue entry changed the global skill definition")
	}
	first.Skills[0] = nil
	second, _ := DefinitionFor("architect")
	if second.Skills[0] == nil {
		t.Fatal("changing a returned definition changed future cards")
	}
}
