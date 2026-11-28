package main

import (
	"fmt"
	"frontage/pkg/engine/model"
	"frontage/samplegame/internal/samplegame"
)

func sampleGameSnapshot(g *samplegame.Game) map[string]any {
	players := make([]map[string]any, 2)
	for side := range players {
		players[side] = map[string]any{"hp": g.CoreHealth(side), "mana": g.Mana(side), "max_mana": g.MaxMana(side),
			"hand": len(g.Hand(side)), "deck": g.DeckCount(side)}
	}
	pieces := make([]map[string]any, 0)
	size := g.Board.Size()
	for y := 0; y < size.Height; y++ {
		for x := 0; x < size.Width; x++ {
			piece := g.Board.Entities()[x][y]
			if piece == nil {
				continue
			}
			owner := 1
			if piece.Owner().ID() == g.Board.Players()[0].ID() {
				owner = 0
			}
			def, known := samplegame.DefinitionFor(piece.LocalizeTag())
			icon := "C"
			if known {
				icon = def.Icon
			}
			moveRange := 0
			if known {
				moveRange = def.Movement()
			}
			skills := make([]map[string]any, 0)
			for _, skill := range samplegame.SkillDefinitions(piece.Skills()) {
				skills = append(skills, map[string]any{"key": skill.Key, "name": skill.Name, "description": skill.Description,
					"cost": skill.Cost, "targets": skill.Targets, "structure": skill.Structure, "available": g.SkillAvailable(piece.Position(), skill.Key)})
			}
			pieces = append(pieces, map[string]any{"id": piece.Id().String(), "key": string(piece.LocalizeTag()), "name": samplegame.PieceName(piece),
				"x": x, "y": y, "side": owner, "hp": piece.HP(), "max_hp": samplegame.MaxHP(piece), "atk": piece.ATK(), "range": def.Range,
				"ready": piece.UsedActionCost() < piece.MaxActionCost() && !g.Frozen(piece.Id()), "frozen": g.Frozen(piece.Id()), "icon": icon,
				"shield": g.Shield(piece.Id()), "poison_turns": g.PoisonTurns(piece.Id()), "move_range": moveRange, "skills": skills})
		}
	}
	hand := make([]map[string]any, 0)
	for _, instance := range g.Hand(0) {
		def, _ := samplegame.DefinitionFor(instance.LocalizeTag())
		entry := sampleCardDefinition(def)
		entry["id"] = instance.Id().String()
		entry["cost"] = instance.PlayCost()[model.AETHER]
		hand = append(hand, entry)
	}
	catalogue := make([]map[string]any, 0)
	for _, def := range samplegame.Catalogue() {
		catalogue = append(catalogue, sampleCardDefinition(def))
	}
	structures := make([]map[string]any, 0)
	for _, structure := range g.Structures() {
		structures = append(structures, map[string]any{"id": structure.ID.String(), "key": structure.Definition.Key, "name": structure.Definition.Name,
			"description": structure.Definition.Description, "icon": structure.Definition.Icon, "x": structure.Position.X, "y": structure.Position.Y,
			"side": structure.Side, "hp": structure.HP, "max_hp": structure.Definition.HP, "shield": g.Shield(structure.ID)})
	}
	legal := make([]map[string]any, 0)
	for _, command := range g.LegalCommands() {
		targets := make([]int, 0, len(command.Targets))
		for i, point := range command.Targets {
			if command.Kind == "skill" && i == 0 {
				continue
			}
			targets = append(targets, point.Y*size.Width+point.X)
		}
		entry := map[string]any{"command": command.String(), "kind": command.Kind, "card": command.Card, "targets": targets}
		if command.Kind == "skill" {
			entry["skill"] = command.Skill
			entry["source"] = command.Targets[0].Y*size.Width + command.Targets[0].X
		}
		legal = append(legal, entry)
	}
	hint := ""
	if !g.Over() {
		hint = g.BestCommand().String()
	}
	return map[string]any{"width": size.Width, "height": size.Height, "turn": g.Board.Turn() + 1, "side": g.Side(), "winner": g.Winner, "over": g.Over(),
		"players": players, "pieces": pieces, "structures": structures, "structure_catalogue": samplegame.StructureCatalogue(), "hand": hand, "catalogue": catalogue, "legal": legal, "hint": hint,
		"stats": map[string]any{"effects": g.Stats.Effects, "moves": g.Stats.Moves, "attacks": g.Stats.Attacks, "deaths": g.Stats.Deaths, "cards": g.Stats.CardsPlayed,
			"skills": g.Stats.Skills, "structures_built": g.Stats.StructuresBuilt, "structures_destroyed": g.Stats.StructuresDestroyed}}
}

func sampleCardDefinition(def samplegame.Definition) map[string]any {
	moveRange := 0
	if def.Effect == samplegame.Summon {
		moveRange = def.Movement()
	}
	return map[string]any{"key": def.Key, "name": def.Name, "description": def.Description,
		"effect": def.Effect, "cost": def.Cost, "targets": def.Targets, "hp": def.HP, "atk": def.ATK, "range": def.Range, "icon": def.Icon,
		"move_range": moveRange, "on_summon": def.OnSummon, "summon_value": def.SummonValue, "skills": samplegame.SkillDefinitions(def.Skills)}
}

func applySampleCommand(g *samplegame.Game, text string, cancelled func() bool) ([]string, error) {
	var messages []string
	perform := func(command samplegame.Command) error {
		if cancelled() {
			return fmt.Errorf("対戦処理を中断しました")
		}
		if err := g.Apply(command); err != nil {
			return err
		}
		messages = append(messages, g.Events...)
		return nil
	}
	if text == "state" {
		return nil, nil
	}
	if text == "auto" {
		for !g.Over() {
			if err := perform(g.BestCommand()); err != nil {
				return messages, err
			}
		}
		return messages, nil
	}
	var command samplegame.Command
	var err error
	if text == "step" {
		command = g.BestCommand()
	} else {
		command, err = samplegame.ParseCommand(text)
	}
	if err != nil {
		return nil, err
	}
	if err := perform(command); err != nil {
		return nil, err
	}
	for !g.Over() && g.Side() == 1 {
		if err := perform(g.BestCommand()); err != nil {
			return messages, err
		}
	}
	return messages, nil
}
