package samplegame

import (
	"fmt"

	"frontage/pkg"
	"frontage/pkg/engine/impl/action/card_action"
	"frontage/pkg/engine/impl/action/piece_action"
	"frontage/pkg/engine/impl/card"
	"frontage/pkg/engine/model"
)

func (g *Game) validate(command Command) error {
	if g.Over() {
		return fmt.Errorf("対戦は終了しています")
	}
	if command.Kind == "end" && len(command.Targets) == 0 {
		return nil
	}
	if g.turnActions >= 32 {
		return fmt.Errorf("この手番の操作上限です。endしてください")
	}
	for _, p := range command.Targets {
		if !inBounds(p) {
			return fmt.Errorf("盤面の外です")
		}
	}
	switch command.Kind {
	case "skill":
		return g.validateSkill(command)
	case "play":
		hand := g.player(g.Side()).Hand
		if command.Card < 0 || command.Card >= len(hand) {
			return fmt.Errorf("その手札番号はありません")
		}
		instance := hand[command.Card]
		def, ok := DefinitionFor(instance.LocalizeTag())
		if !ok {
			return fmt.Errorf("未対応のカードです")
		}
		if len(command.Targets) != def.Targets {
			return fmt.Errorf("%sの対象は%d個です", def.Name, def.Targets)
		}
		if instance.PlayCost()[model.AETHER] > g.Mana(g.Side()) {
			return fmt.Errorf("マナが足りません")
		}
		if def.Effect == Summon {
			p := command.Targets[0]
			if g.occupied(p) {
				return fmt.Errorf("召喚先は空きマスを指定してください")
			}
			if (g.Side() == 0 && p.Y < Size-2) || (g.Side() == 1 && p.Y > 1) {
				return fmt.Errorf("召喚できるのは自陣の2列です")
			}
			if len(g.pieces(g.Side()))-1 >= UnitLimit {
				return fmt.Errorf("ユニット上限は%d体です", UnitLimit)
			}
			return nil
		}
		if def.Targets == 0 {
			if def.Effect == Blizzard || def.Effect == Renewal {
				targetSide := g.Side()
				if def.Effect == Blizzard {
					targetSide = 1 - targetSide
				}
				for _, target := range g.targets(targetSide) {
					if def.Effect == Blizzard && target.piece != nil && !isCore(target.piece) && !g.Frozen(target.id) ||
						def.Effect == Renewal && (target.hp < target.maxHP || g.PoisonTurns(target.id) > 0) {
						return nil
					}
				}
				return fmt.Errorf("効果のある対象がいません")
			}
			return nil
		}
		target, exists := g.targetAt(command.Targets[0])
		if !exists {
			return fmt.Errorf("対象のマスに駒・Structureがありません")
		}
		switch def.Effect {
		case Damage, Drain, Freeze, Poison, Weaken, Chain, Recall:
			if target.side != 1-g.Side() {
				return fmt.Errorf("敵の駒を指定してください")
			}
		case Heal, Buff, Haste, Blink, Shield, Sacrifice:
			if target.side != g.Side() {
				return fmt.Errorf("自分の駒を指定してください")
			}
		}
		if (target.piece == nil || isCore(target.piece)) && def.Effect != Damage && def.Effect != Drain && def.Effect != Heal && def.Effect != Shield && def.Effect != Chain {
			return fmt.Errorf("コア・Structureは対象にできません")
		}
		switch def.Effect {
		case Heal:
			if target.hp >= target.maxHP {
				return fmt.Errorf("対象のHPは満タンです")
			}
		case Haste:
			if target.piece.UsedActionCost() == 0 && !g.Frozen(target.id) {
				return fmt.Errorf("対象はすでに行動可能です")
			}
		case Freeze:
			if g.Frozen(target.id) {
				return fmt.Errorf("対象はすでに凍結しています")
			}
		case Poison:
			if g.PoisonTurns(target.id) > 0 {
				return fmt.Errorf("対象はすでに毒になっています")
			}
		case Shield:
			if g.Shield(target.id) >= 3 {
				return fmt.Errorf("対象のシールドは満タンです")
			}
		case Weaken:
			if target.piece.ATK() <= 0 {
				return fmt.Errorf("対象の攻撃力はすでに0です")
			}
		case Recall:
			if len(g.Hand(target.side)) >= HandLimit {
				return fmt.Errorf("相手の手札が満杯です")
			}
		case Blink:
			if g.occupied(command.Targets[1]) {
				return fmt.Errorf("転移先は空きマスを指定してください")
			}
		}
		return nil
	case "move", "attack":
		if len(command.Targets) != 2 {
			return fmt.Errorf("移動元と対象を指定してください")
		}
		from, to := command.Targets[0], command.Targets[1]
		actor := g.at(from)
		if actor == nil || g.owner(actor) != g.Side() || isCore(actor) {
			return fmt.Errorf("自分のユニットを指定してください")
		}
		if actor.UsedActionCost() >= actor.MaxActionCost() || g.Frozen(actor.Id()) {
			return fmt.Errorf("そのユニットは行動できません")
		}
		offsets := actor.LegalMoves()
		if command.Kind == "move" {
			if g.occupied(to) {
				return fmt.Errorf("移動先が埋まっています")
			}
		} else {
			target, exists := g.targetAt(to)
			if !exists || target.side != 1-g.Side() {
				return fmt.Errorf("敵の駒を攻撃してください")
			}
			offsets = actor.AttackRanges()
		}
		for _, delta := range offsets {
			if from.X+delta.X == to.X && from.Y+delta.Y == to.Y {
				return nil
			}
		}
		return fmt.Errorf("移動・攻撃の範囲外です")
	}
	return fmt.Errorf("不明な操作です")
}

func (g *Game) play(command Command) error {
	side := g.Side()
	instance := g.player(side).Hand[command.Card]
	def, _ := DefinitionFor(instance.LocalizeTag())
	g.Board = g.Board.Next()
	player := g.player(side)
	player.SetMaterials(model.Materials{model.AETHER: g.Mana(side) - instance.PlayCost()[model.AETHER]})
	if def.Effect == Summon {
		current, _ := player.Hand.FindById(instance.Id())
		state := card_action.NewPieceSummonActionState(player, model.DECK_TYPE_HAND, current.(card.Piece), command.Targets[0])
		if err := g.resolve(card_action.PieceSummonAction{}, &state); err != nil {
			return err
		}
	} else {
		if !player.Hand.RemoveById(instance.Id()) {
			return fmt.Errorf("手札が見つかりません")
		}
	}
	g.player(side).Graveyard = append(g.player(side).Graveyard, instance.CardCopy())
	g.Stats.CardsPlayed[def.Key]++
	g.Events = append(g.Events, fmt.Sprintf("%sが「%s」を使用（マナ%d）", SideName(side), def.Name, def.Cost))
	var target boardTarget
	if len(command.Targets) > 0 {
		target, _ = g.targetAt(command.Targets[0])
	}
	switch def.Effect {
	case Summon:
		g.Events = append(g.Events, def.Name+"を"+PointName(command.Targets[0])+"に召喚（次の手番から行動）")
		switch def.OnSummon {
		case Heal:
			g.Events = append(g.Events, fmt.Sprintf("召喚効果で自分のコアを%d回復", min(def.SummonValue, CoreHP-g.CoreHealth(side))))
			return g.heal(g.CoreIDs[side], def.SummonValue)
		case Draw:
			return g.draw(side, def.SummonValue)
		}
	case Damage:
		g.Events = append(g.Events, fmt.Sprintf("%sの%sに4ダメージ", PointName(command.Targets[0]), target.name))
		return g.changeHP(target.id, -4)
	case Heal:
		g.Events = append(g.Events, fmt.Sprintf("%sの%sを%d回復", PointName(command.Targets[0]), target.name, min(4, target.maxHP-target.hp)))
		return g.heal(target.id, 4)
	case Buff:
		g.Events = append(g.Events, PointName(command.Targets[0])+"の"+target.name+"の攻撃力+2")
		return g.perform(piece_action.PieceATKIncreaseAction{}, map[string]interface{}{"piece_id": target.id.String(), "value": 2})
	case Storm:
		g.Events = append(g.Events, "敵全体に2ダメージ")
		for _, enemy := range g.targets(1 - side) {
			if err := g.changeHP(enemy.id, -2); err != nil {
				return err
			}
		}
	case Draw:
		return g.draw(side, 2)
	case Drain:
		g.Events = append(g.Events, fmt.Sprintf("%sの%sに3ダメージ、コアを%d回復", PointName(command.Targets[0]), target.name, min(3, CoreHP-g.CoreHealth(side))))
		if err := g.changeHP(target.id, -3); err != nil {
			return err
		}
		return g.heal(g.CoreIDs[side], 3)
	case Haste:
		g.Events = append(g.Events, PointName(command.Targets[0])+"の"+target.name+"が再行動可能になった")
		delete(g.frozen, target.id)
		return g.setActionCost(target.id, 0)
	case Freeze:
		g.Events = append(g.Events, PointName(command.Targets[0])+"の"+target.name+"は次の手番に行動不能")
		g.frozen[target.id] = 1
		return g.setActionCost(target.id, target.piece.MaxActionCost())
	case Blink:
		return g.move(command.Targets[0], command.Targets[1], 0)
	case Poison:
		g.poisoned[target.id] = 2
		g.Events = append(g.Events, PointName(target.point)+"の"+target.name+"が毒になった（2手番）")
	case Shield:
		g.shields[target.id] = 3
		g.Events = append(g.Events, PointName(target.point)+"の"+target.name+"にシールド3")
	case Weaken:
		value := min(2, target.piece.ATK())
		g.Events = append(g.Events, fmt.Sprintf("%sの攻撃力-%d", PointName(target.point), value))
		return g.perform(piece_action.PieceATKDecreaseAction{}, map[string]interface{}{"piece_id": target.id.String(), "value": value})
	case Chain:
		g.Events = append(g.Events, "対象に3ダメージ、隣接する敵に各1ダメージ")
		if err := g.changeHP(target.id, -3); err != nil {
			return err
		}
		for _, enemy := range g.targets(1 - side) {
			if abs(enemy.point.X-target.point.X)+abs(enemy.point.Y-target.point.Y) == 1 {
				if err := g.changeHP(enemy.id, -1); err != nil {
					return err
				}
			}
		}
	case Recall:
		state := piece_action.NewPieceDeathActionState(target.piece)
		if err := g.resolve(recallEffect{}, &state); err != nil {
			return err
		}
		g.clearStatus(target.id)
		g.Events = append(g.Events, target.name+"を初期状態のカードとして相手の手札に戻した")
	case Sacrifice:
		if err := g.destroy(target.piece); err != nil {
			return err
		}
		if err := g.heal(g.CoreIDs[side], 4); err != nil {
			return err
		}
		return g.draw(side, 1)
	case Blizzard:
		for _, enemy := range g.pieces(1 - side) {
			if isCore(enemy) || g.Frozen(enemy.Id()) {
				continue
			}
			g.frozen[enemy.Id()] = 1
			if err := g.setActionCost(enemy.Id(), enemy.MaxActionCost()); err != nil {
				return err
			}
		}
		g.Events = append(g.Events, "敵ユニット全体が次の手番に行動不能")
	case Renewal:
		for _, ally := range g.targets(side) {
			delete(g.poisoned, ally.id)
			if err := g.heal(ally.id, 2); err != nil {
				return err
			}
		}
		g.Events = append(g.Events, "味方全体を2回復し、毒を解除した")
	case Recharge:
		mana := g.Mana(side)
		g.player(side).SetMaterials(model.Materials{model.AETHER: min(g.MaxMana(side), mana+2)})
		g.Events = append(g.Events, fmt.Sprintf("マナを%d回復", g.Mana(side)-mana))
		return g.draw(side, 1)
	}
	return nil
}

func (g *Game) move(from, to pkg.Point, cost int) error {
	piece := g.at(from)
	err := g.perform(piece_action.PieceMoveAction{}, map[string]interface{}{
		"piece_id": piece.Id().String(), "from": pkg.PointToMap(from), "to": pkg.PointToMap(to), "action_cost": cost,
	})
	if err != nil {
		return err
	}
	g.Stats.Moves++
	g.Events = append(g.Events, fmt.Sprintf("%sの%sが %s → %s", SideName(g.owner(piece)), PieceName(piece), PointName(from), PointName(to)))
	return nil
}

func (g *Game) attack(from, to pkg.Point) error {
	actor := g.at(from)
	target, _ := g.targetAt(to)
	damage := g.absorbDamage(target.id, actor.ATK())
	var err error
	if target.piece != nil {
		err = g.perform(piece_action.PieceAttackAction{}, map[string]interface{}{
			"piece_id": actor.Id().String(), "point": pkg.PointToMap(to), "value": damage, "action_cost": 1,
		})
	} else {
		err = g.changeStructureHP(target, -damage)
		if err == nil {
			err = g.setActionCost(actor.Id(), actor.UsedActionCost()+1)
		}
	}
	if err != nil {
		return err
	}
	g.Stats.Attacks++
	g.Events = append(g.Events, fmt.Sprintf("%sの%sが%sの%sへ%dダメージ（%s → %s）", SideName(g.owner(actor)), PieceName(actor), SideName(target.side), target.name, damage, PointName(from), PointName(to)))
	return nil
}
