package maingame

import (
	"fmt"

	"frontage/pkg"
	"frontage/pkg/engine/model"
)

func (b *battle) validate(c Command) error {
	if b.winner != ongoing {
		return fmt.Errorf("戦闘は終了しています")
	}
	for _, p := range c.Points {
		if !b.validPoint(p) {
			return fmt.Errorf("%s は使用できないマスです", PointName(p))
		}
	}
	side := b.side()
	switch c.Kind {
	case "end":
		if len(c.Points) == 0 {
			return nil
		}
	case "play":
		return b.validateCard(c)
	case "move", "attack", "skill":
		if len(c.Points) == 0 || len(c.Points) > 2 || c.Kind != "skill" && len(c.Points) != 2 {
			break
		}
		from := c.Points[0]
		p := b.piece(from)
		if p == nil || b.owner(p) != side || p.UsedActionCost() >= p.MaxActionCost() {
			return fmt.Errorf("行動できる味方ユニットを指定してください")
		}
		if c.Kind == "skill" {
			return b.validateSkill(c, p)
		}
		to := c.Points[1]
		if !b.sameLane(from, to) {
			return fmt.Errorf("戦線をまたぐことはできません")
		}
		ranges := p.LegalMoves()
		if c.Kind == "attack" {
			ranges = p.AttackRanges()
			if b.targetSide(to) != 1-side {
				return fmt.Errorf("敵の駒か建物を指定してください")
			}
		} else {
			if err := b.validateMoveSkills(p, to); err != nil {
				return err
			}
			if !b.vacant(to) {
				return fmt.Errorf("移動先が埋まっています")
			}
		}
		for _, offset := range ranges {
			if from.X+offset.X == to.X && from.Y+offset.Y == to.Y {
				return nil
			}
		}
		return fmt.Errorf("移動または攻撃の範囲外です")
	}
	return fmt.Errorf("戦闘中に使える操作と座標を指定してください")
}

func (b *battle) isCastle(p pkg.Point) bool {
	return (b.goal == siege || b.goal == flag) && (p == b.castle(0) || p == b.castle(1))
}

func (b *battle) sameLane(a, c pkg.Point) bool {
	return b.goal != flag || (a.X < b.size()/2) == (c.X < b.size()/2)
}

func (b *battle) targetSide(point pkg.Point) int {
	if p := b.piece(point); p != nil {
		return b.owner(p)
	}
	if w, ok := b.wall(point); ok {
		return w.side
	}
	return -1
}

func (b *battle) missingLand(side int, def CardDefinition) model.Material {
	for _, required := range def.landTypes {
		found := false
		for _, tile := range b.lands {
			if tile.Side == side && tile.Material == required {
				found = true
				break
			}
		}
		if !found {
			return required
		}
	}
	return nil
}

func (b *battle) validateCard(c Command) error {
	side := b.side()
	hand := b.player(side).Hand
	if c.Index < 0 || c.Index >= len(hand) {
		return fmt.Errorf("手札にその番号のカードはありません")
	}
	instance := hand[c.Index]
	def, ok := cardDefinitions[string(instance.LocalizeTag())]
	if !ok {
		return fmt.Errorf("使用できるカードではありません")
	}
	if missing := b.missingLand(side, def); missing != nil {
		return fmt.Errorf("%s の土地が必要です", missing.Name())
	}
	if !b.player(side).Materials().CanPay(instance.PlayCost(), b.rules.MaterialPayment) {
		return fmt.Errorf("カードの使用に必要な資材が足りません")
	}
	if def.Kind == drawSpell {
		if len(c.Points) != 0 || len(b.player(side).MainDeck) == 0 {
			return fmt.Errorf("座標は不要です。カードを引くには山札が必要です")
		}
		return nil
	}
	needsSource := b.cardNeedsSource(def)
	want := 1
	if needsSource {
		want = 2
	}
	if len(c.Points) != want {
		return fmt.Errorf("このカードには座標が%d個必要です", want)
	}
	target := c.Points[want-1]
	if needsSource {
		from := c.Points[0]
		piece := b.piece(from)
		if piece == nil || b.owner(piece) != side || b.isLeader(piece) || !b.sameLane(from, target) {
			return fmt.Errorf("発動元には同じ戦線の味方ユニットを指定してください")
		}
	}
	switch def.Kind {
	case unitCard:
		if !b.home(target, side) || !b.vacant(target) || b.isCastle(target) {
			return fmt.Errorf("自陣の空きマスに召喚してください")
		}
	case landCard:
		_, hasLand := b.lands[target]
		if !b.home(target, side) || hasLand || b.board.Structures()[target.X][target.Y] != nil || b.isCastle(target) || b.built[side] >= buildLimit {
			return fmt.Errorf("土地を置ける自陣のマスか、残りの建設枠を確認してください")
		}
	case damageCard:
		if b.targetSide(target) != 1-side {
			return fmt.Errorf("敵の駒か建物を指定してください")
		}
	case healCard:
		if b.targetSide(target) != side {
			return fmt.Errorf("味方の駒か建物を指定してください")
		}
		if p := b.piece(target); p != nil && p.HP() >= p.MaxHP() {
			return fmt.Errorf("対象のHPは満タンです")
		}
		if w, ok := b.wall(target); ok && w.hp >= wallHP {
			return fmt.Errorf("対象のHPは満タンです")
		}
	case teleportCard:
		return b.validateTeleport(c.Points[0], target)
	case compositeCard:
		return b.validateCompositeCard(def, c)
	case refreshCard:
		p := b.piece(target)
		if p == nil || b.owner(p) != side || b.isLeader(p) || p.UsedActionCost() < p.MaxActionCost() {
			return fmt.Errorf("行動済みの味方ユニットを指定してください")
		}
	}
	return nil
}

func (b *battle) validateTeleport(from, to pkg.Point) error {
	if !b.vacant(to) {
		return fmt.Errorf("転移先が埋まっています")
	}
	if b.goal == flag && distance(from, to) > ctfGateRange {
		return fmt.Errorf("CTFの転移先は%dマス以内です", ctfGateRange)
	}
	return b.validateMoveSkills(b.piece(from), to)
}

func (b *battle) cardNeedsSource(def CardDefinition) bool {
	switch def.Kind {
	case teleportCard:
		return true
	case compositeCard:
		return b.goal == flag || def.hasEffect(movePiece)
	default:
		return b.goal == flag && (def.Kind == damageCard || def.Kind == healCard || def.Kind == refreshCard)
	}
}

func (b *battle) legal() []Command {
	result := make([]Command, 0)
	if b.winner != ongoing {
		return result
	}
	add := func(c Command) {
		if b.validate(c) == nil {
			result = append(result, c)
		}
	}
	var cells, allies, actors []pkg.Point
	for y := range b.size() {
		for x := range b.size() {
			p := pkg.Point{X: x, Y: y}
			if b.validPoint(p) {
				cells = append(cells, p)
				if piece := b.piece(p); piece != nil && b.owner(piece) == b.side() {
					actors = append(actors, p)
					if !b.isLeader(piece) {
						allies = append(allies, p)
					}
				}
			}
		}
	}
	player := b.player(b.side())
	materials := player.Materials()
	for index, instance := range player.Hand {
		def := cardDefinitions[string(instance.LocalizeTag())]
		if b.missingLand(b.side(), def) != nil || !materials.CanPay(instance.PlayCost(), b.rules.MaterialPayment) {
			continue
		}
		if def.Kind == drawSpell {
			add(Command{Kind: "play", Index: index})
			continue
		}
		for _, to := range cells {
			if b.cardNeedsSource(def) {
				for _, from := range allies {
					add(Command{Kind: "play", Index: index, Points: []pkg.Point{from, to}})
				}
			} else {
				add(Command{Kind: "play", Index: index, Points: []pkg.Point{to}})
			}
		}
	}
	for _, from := range actors {
		p := b.piece(from)
		if p.UsedActionCost() >= p.MaxActionCost() {
			continue
		}
		for _, raw := range p.Skills() {
			skill, ok := skillAt(raw, onActivate)
			if !ok {
				continue
			}
			tag := string(skill.ID)
			if skill.needsPoint() {
				for _, to := range cells {
					if skill.inRange(from, to) {
						add(Command{Kind: "skill", Skill: tag, Points: []pkg.Point{from, to}})
					}
				}
			} else {
				add(Command{Kind: "skill", Skill: tag, Points: []pkg.Point{from}})
			}
		}
		for _, move := range p.LegalMoves() {
			to := pkg.Point{X: from.X + move.X, Y: from.Y + move.Y}
			add(Command{Kind: "move", Points: []pkg.Point{from, to}})
		}
		for _, attack := range p.AttackRanges() {
			to := pkg.Point{X: from.X + attack.X, Y: from.Y + attack.Y}
			add(Command{Kind: "attack", Points: []pkg.Point{from, to}})
		}
	}
	return append(result, Command{Kind: "end"})
}
