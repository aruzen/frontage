package main

import (
	"encoding/json"
	"testing"

	"frontage/samplegame/internal/samplegame"
)

type constructionSnapshot struct {
	Hand []struct {
		Key    string
		Skills []samplegame.SkillDefinition
	}
	Pieces []struct {
		ID, Key string
		Skills  []struct {
			samplegame.SkillDefinition
			Available bool
		}
	}
	Structures []struct {
		ID, Key        string
		X, Y, Side, HP int
		MaxHP          int `json:"max_hp"`
	}
	StructureCatalogue []samplegame.StructureDefinition `json:"structure_catalogue"`
	Legal              []struct {
		Kind, Command, Skill string
		Source               int
		Targets              []int
	}
	Stats struct {
		Skills, Deaths  int
		StructuresBuilt int `json:"structures_built"`
	}
}

func decodeConstructionSnapshot(t *testing.T, g *samplegame.Game) constructionSnapshot {
	t.Helper()
	encoded, err := json.Marshal(sampleGameSnapshot(g))
	if err != nil {
		t.Fatal(err)
	}
	var result constructionSnapshot
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSampleGameConstructionClientContract(t *testing.T) {
	g := samplegame.New(1)
	initial := decodeConstructionSnapshot(t, g)
	if len(initial.Hand) != 6 || initial.Hand[5].Key != "architect" || len(initial.Hand[5].Skills) != 1 || initial.Hand[5].Skills[0].Key != "build" || initial.Hand[5].Skills[0].Cost != 1 {
		t.Fatal("client did not receive the architect card's skill")
	}
	if len(initial.StructureCatalogue) != 1 || initial.StructureCatalogue[0].Key != "barricade" || initial.StructureCatalogue[0].HP != 6 || len(initial.Structures) != 0 {
		t.Fatal("client did not receive the structure definition or empty structure list")
	}
	perform := func(text string) {
		t.Helper()
		if _, err := applySampleCommand(g, text, func() bool { return false }); err != nil {
			t.Fatal(err)
		}
	}
	perform("play 6 B4")
	afterSummon := decodeConstructionSnapshot(t, g)
	actorID := ""
	for _, piece := range afterSummon.Pieces {
		if piece.Key == "architect" {
			actorID = piece.ID
			if len(piece.Skills) != 1 || piece.Skills[0].Available {
				t.Fatal("client could activate a newly summoned unit's skill")
			}
		}
	}
	if actorID == "" {
		t.Fatal("summoned architect is missing")
	}
	if _, err := applySampleCommand(g, "skill B4 build", func() bool { return false }); err == nil {
		t.Fatal("client activated a skill during summoning sickness")
	}
	perform("play 4 B4")
	ready := decodeConstructionSnapshot(t, g)
	available, legal := false, false
	for _, piece := range ready.Pieces {
		if piece.ID == actorID {
			available = len(piece.Skills) == 1 && piece.Skills[0].Available
		}
	}
	for _, command := range ready.Legal {
		if command.Kind == "skill" && command.Command == "skill B4 build" {
			legal = command.Source == 16 && command.Skill == "build" && len(command.Targets) == 0
		}
	}
	if !available || !legal {
		t.Fatal("client did not receive the available skill and its source coordinate")
	}
	perform("skill B4 build")
	built := decodeConstructionSnapshot(t, g)
	if len(built.Structures) != 1 {
		t.Fatal("client did not receive the built structure")
	}
	structure := built.Structures[0]
	if structure.ID == "" || structure.ID == actorID || structure.Key != "barricade" || structure.X != 1 || structure.Y != 3 || structure.Side != 0 || structure.HP != 6 || structure.MaxHP != 6 {
		t.Fatalf("invalid structure snapshot: %+v", structure)
	}
	for _, piece := range built.Pieces {
		if piece.ID == actorID {
			t.Fatal("consumed architect is still present in the client snapshot")
		}
	}
	if built.Stats.Skills != 1 || built.Stats.StructuresBuilt != 1 || built.Stats.Deaths != 0 {
		t.Fatalf("construction was counted as a death: %+v", built.Stats)
	}
}
