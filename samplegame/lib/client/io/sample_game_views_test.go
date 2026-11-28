package main

import (
	"encoding/json"
	"testing"

	"frontage/pkg"
	"frontage/pkg/engine/model"
	"frontage/samplegame/internal/samplegame"
	"github.com/google/uuid"
)

func TestSampleGameSnapshotIncludesNewCardsAndStatuses(t *testing.T) {
	g := samplegame.New(1)
	player := g.Board.Players()[0].(*model.LocalPlayer)
	player.Hand = nil
	for _, key := range []string{"poison", "barrier"} {
		for i, instance := range player.MainDeck {
			if string(instance.LocalizeTag()) == key {
				player.Hand = append(player.Hand, instance)
				player.MainDeck = append(player.MainDeck[:i], player.MainDeck[i+1:]...)
				break
			}
		}
	}
	for side, point := range []pkg.Point{{X: 1, Y: 3}, {X: 1, Y: 1}} {
		unit := model.NewBasePiece(uuid.New(), g.Board.Players()[side], point, 7, 1, 2, nil, nil)
		unit.SetLocalizeTag("guardian")
		g.Board.SetPiece(point, unit)
	}
	for _, text := range []string{"play 1 B2", "play 1 B4"} {
		command, err := samplegame.ParseCommand(text)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.Apply(command); err != nil {
			t.Fatal(err)
		}
	}
	encoded, err := json.Marshal(sampleGameSnapshot(g))
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Catalogue []struct {
			Key         string
			MoveRange   int    `json:"move_range"`
			OnSummon    string `json:"on_summon"`
			SummonValue int    `json:"summon_value"`
		}
		Pieces []struct {
			X, Y, Shield int
			PoisonTurns  int `json:"poison_turns"`
		}
	}
	if err := json.Unmarshal(encoded, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Catalogue) != 25 {
		t.Fatalf("client received %d card types, want 25", len(state.Catalogue))
	}
	foundDefinitions := make(map[string]bool)
	for _, def := range state.Catalogue {
		foundDefinitions[def.Key] = true
		if def.Key == "scout" && def.MoveRange != 2 || def.Key == "cleric" && (def.OnSummon != "heal" || def.SummonValue != 3) ||
			def.Key == "sage" && (def.OnSummon != "draw" || def.SummonValue != 1) {
			t.Fatalf("missing summon or movement metadata: %+v", def)
		}
	}
	if !foundDefinitions["scout"] || !foundDefinitions["cleric"] || !foundDefinitions["sage"] || !foundDefinitions["poison"] || !foundDefinitions["barrier"] || !foundDefinitions["architect"] || len(foundDefinitions) != 25 {
		t.Fatal("catalogue is missing new cards or has duplicate keys")
	}
	foundPoison, foundShield := false, false
	for _, piece := range state.Pieces {
		foundPoison = foundPoison || piece.X == 1 && piece.Y == 1
		foundShield = foundShield || piece.X == 1 && piece.Y == 3
		if piece.X == 1 && piece.Y == 1 && piece.PoisonTurns != 2 || piece.X == 1 && piece.Y == 3 && piece.Shield != 3 {
			t.Fatalf("client received incorrect status: %+v", piece)
		}
	}
	if !foundPoison || !foundShield {
		t.Fatal("snapshot omitted the affected units")
	}
}
