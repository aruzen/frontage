package samplegame

import (
	"fmt"
	"io"

	"frontage/pkg"
	"frontage/pkg/engine/model"
)

func (g *Game) Render(out io.Writer) {
	fmt.Fprintf(out, "\n=== 手番 %d: %s ===\n", g.Board.Turn()+1, SideName(g.Side()))
	fmt.Fprintf(out, "あなた: コア %d/%d  マナ %d/%d  手札 %d  山札 %d\n", g.CoreHealth(0), CoreHP, g.Mana(0), g.MaxMana(0), len(g.Hand(0)), g.DeckCount(0))
	fmt.Fprintf(out, "NPC   : コア %d/%d  マナ %d/%d  手札 %d  山札 %d\n\n", g.CoreHealth(1), CoreHP, g.Mana(1), g.MaxMana(1), len(g.Hand(1)), g.DeckCount(1))
	fmt.Fprintf(out, "コアのシールド: あなた %d / NPC %d\n", g.Shield(g.CoreIDs[0]), g.Shield(g.CoreIDs[1]))
	fmt.Fprintln(out, "        A      B      C      D      E")
	for y := 0; y < Size; y++ {
		fmt.Fprintf(out, "  %d  ", y+1)
		for x := 0; x < Size; x++ {
			label := "."
			if target, ok := g.targetAt(pkg.Point{X: x, Y: y}); ok {
				icon := "#"
				if target.piece != nil {
					icon = "C"
					if def, known := DefinitionFor(target.piece.LocalizeTag()); known {
						icon = def.Icon
					}
				}
				owner := "n"
				if target.side == 0 {
					owner = "p"
				}
				label = fmt.Sprintf("%s%s%02d", owner, icon, target.hp)
			}
			fmt.Fprintf(out, "[%5s]", label)
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintln(out, "  p=あなた / n=NPC / C=コア S=前衛兵 A=射手 G=守護者 R=斥候 P=司祭 M=賢者 B=建築家 #=防壁 / 数字=HP")
	for side := 0; side < 2; side++ {
		for _, piece := range g.pieces(side) {
			if isCore(piece) {
				continue
			}
			state := "行動済"
			if piece.UsedActionCost() < piece.MaxActionCost() {
				state = "行動可"
			}
			if g.Frozen(piece.Id()) {
				state = "凍結"
			}
			if turns := g.PoisonTurns(piece.Id()); turns > 0 {
				state += fmt.Sprintf("・毒%d手番", turns)
			}
			if shield := g.Shield(piece.Id()); shield > 0 {
				state += fmt.Sprintf("・シールド%d", shield)
			}
			fmt.Fprintf(out, "  %s %sの%s HP%d/%d 攻撃%d [%s]\n", PointName(piece.Position()), SideName(side), PieceName(piece), piece.HP(), MaxHP(piece), piece.ATK(), state)
			for _, skill := range SkillDefinitions(piece.Skills()) {
				status := "使用不可"
				if g.SkillAvailable(piece.Position(), skill.Key) {
					status = "使用可"
				}
				fmt.Fprintf(out, "    スキル「%s」 マナ%d [%s]: skill %s %s\n", skill.Name, skill.Cost, status, PointName(piece.Position()), skill.Key)
			}
		}
	}
	for _, structure := range g.Structures() {
		fmt.Fprintf(out, "  %s %sの%s HP%d/%d シールド%d\n", PointName(structure.Position), SideName(structure.Side), structure.Definition.Name, structure.HP, structure.Definition.HP, g.Shield(structure.ID))
	}
	fmt.Fprintln(out, "\nあなたの手札:")
	for i, instance := range g.Hand(0) {
		def, _ := DefinitionFor(instance.LocalizeTag())
		fmt.Fprintf(out, "  %d. [%d] %s — %s\n", i+1, instance.PlayCost()[model.AETHER], def.Name, def.Description)
	}
	if len(g.Hand(0)) == 0 {
		fmt.Fprintln(out, "  （手札なし）")
	}
}

func RenderCatalogue(out io.Writer) {
	fmt.Fprintf(out, "\nカード一覧（%d種類・各%d枚・計%d枚）:\n", len(definitions), CopiesPerCard, CopiesPerCard*len(definitions))
	for _, def := range definitions {
		fmt.Fprintf(out, "  [%d] %s: %s\n", def.Cost, def.Name, def.Description)
	}
}

func (g *Game) RenderResult(out io.Writer) {
	result := "中断"
	if g.Winner == 2 {
		result = "引き分け"
	} else if g.Winner >= 0 {
		result = SideName(g.Winner) + "の勝利"
	}
	fmt.Fprintf(out, "\n結果: %s / 手番%d / コア %d:%d\n", result, g.Board.Turn()+1, g.CoreHealth(0), g.CoreHealth(1))
	fmt.Fprintf(out, "効果解決 %d回 / 攻撃 %d回 / 移動 %d回 / 撃破 %d体 / 使用カード %d種類\n", g.Stats.Effects, g.Stats.Attacks, g.Stats.Moves, g.Stats.Deaths, len(g.Stats.CardsPlayed))
	fmt.Fprintf(out, "スキル %d回 / 建設 %d棟 / 建物破壊 %d棟\n", g.Stats.Skills, g.Stats.StructuresBuilt, g.Stats.StructuresDestroyed)
	for _, def := range definitions {
		if n := g.Stats.CardsPlayed[def.Key]; n > 0 {
			fmt.Fprintf(out, "  %s ×%d\n", def.Name, n)
		}
	}
}
