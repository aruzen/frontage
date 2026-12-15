package maingame

import (
	"fmt"

	"frontage/pkg"
	"frontage/pkg/engine/impl/action/piece_action"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

type skillTiming string

const (
	onActivate     skillTiming = "active"
	beforeMove     skillTiming = "before_move"
	onTurnStart    skillTiming = "turn_start"
	onLandIncome   skillTiming = "land_income"
	onAllyDeath    skillTiming = "ally_death"
	beforeAttack   skillTiming = "before_attack"
	onAttackDamage skillTiming = "before_attack_damage"
	onEffectDamage skillTiming = "before_effect_damage"
)

type skillTarget string

const (
	selfTarget      skillTarget = "self"
	playerTarget    skillTarget = "player"
	allyPiece       skillTarget = "ally_piece"
	allyUnit        skillTarget = "ally_unit"
	enemyTarget     skillTarget = "enemy_piece_or_wall"
	ownedLand       skillTarget = "owned_land"
	vacantOwnedLand skillTarget = "vacant_owned_land"
)

type skillEffect string

const (
	restrictMove skillEffect = "restrict_move"
	dealDamage   skillEffect = "damage"
	healPiece    skillEffect = "heal"
	movePiece    skillEffect = "move"
	refreshUnit  skillEffect = "refresh"
	drawCards    skillEffect = "draw"
	increaseATK  skillEffect = "increase_attack"
	modifyHit    skillEffect = "modify_damage"
	gainIncome   skillEffect = "gain_material"
	buildWall    skillEffect = "build_wall"
)

type skillCondition string

const (
	injured       skillCondition = "injured"
	actionSpent   skillCondition = "action_spent"
	atBaseATK     skillCondition = "at_base_attack"
	canDraw       skillCondition = "can_draw"
	distinctLands skillCondition = "distinct_lands"
	canBuild      skillCondition = "can_build"
)

// A definition is attached to each holder and shared by board copies as a value.
type skillDefinition struct {
	ID           model.SkillTag `json:"id"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Timing       skillTiming    `json:"timing"`
	Target       skillTarget    `json:"target"`
	MinRange     int            `json:"min_range"`
	MaxRange     int            `json:"max_range"`
	Effect       skillEffect    `json:"effect"`
	Amount       int            `json:"amount"`
	Condition    skillCondition `json:"condition,omitempty"`
	Threshold    int            `json:"threshold,omitempty"`
	material     model.Material
	costMaterial model.Material
	costAmount   int
}

func (s skillDefinition) Tag() model.SkillTag { return s.ID }

func (s skillDefinition) needsPoint() bool { return s.Target != selfTarget && s.Target != playerTarget }

func (s skillDefinition) inRange(from, to pkg.Point) bool {
	dist := distance(from, to)
	return dist >= s.MinRange && (s.MaxRange < 0 || dist <= s.MaxRange)
}

func (s skillDefinition) cost() model.Materials {
	if s.costAmount == 0 {
		return nil
	}
	return model.Materials{s.costMaterial: s.costAmount}
}

func skillAt(raw model.Skill, timing skillTiming) (skillDefinition, bool) {
	skill, ok := raw.(skillDefinition)
	return skill, ok && skill.Timing == timing
}

func activeSkill(actor model.Piece, tag string) (skillDefinition, bool) {
	for _, raw := range actor.Skills() {
		if skill, ok := skillAt(raw, onActivate); ok && string(skill.ID) == tag {
			return skill, true
		}
	}
	return skillDefinition{}, false
}

func (b *battle) validateSkill(c Command, actor model.Piece) error {
	skill, ok := activeSkill(actor, c.Skill)
	if !ok {
		return fmt.Errorf("このユニットは指定した発動スキルを使えません")
	}
	want := 1
	if skill.needsPoint() {
		want++
	}
	if len(c.Points) != want {
		return fmt.Errorf("このスキルには座標が%d個必要です", want)
	}
	side := b.owner(actor)
	if cost := skill.cost(); cost != nil && !b.player(side).Materials().CanPay(cost, b.rules.MaterialPayment) {
		return fmt.Errorf("スキルの発動に必要な資材が足りません")
	}
	if !b.skillMatches(skill, actor, c.Points[want-1]) {
		return fmt.Errorf("%sの対象、射程、発動条件を確認してください", skill.Name)
	}
	return nil
}

func (b *battle) skillMatches(skill skillDefinition, holder model.Piece, to pkg.Point) bool {
	from := holder.Position()
	if !skill.inRange(from, to) || !b.sameLane(from, to) {
		return false
	}
	side := b.owner(holder)
	if !b.matchesTarget(skill.Target, holder, to) {
		return false
	}
	switch skill.Condition {
	case injured:
		p := b.piece(to)
		return p != nil && p.HP() < p.MaxHP()
	case actionSpent:
		p := b.piece(to)
		return p != nil && p.UsedActionCost() >= p.MaxActionCost()
	case atBaseATK:
		p := b.piece(to)
		return p != nil && p.ATK() == p.BaseATK()
	case canDraw:
		player := b.player(side)
		return len(player.Hand) < handLimit && len(player.MainDeck) > 0
	case distinctLands:
		return b.countLandTypes(side) >= skill.Threshold
	case canBuild:
		return b.built[side] < buildLimit && b.board.Structures()[to.X][to.Y] == nil && !b.isCastle(to)
	case "":
		return true
	default:
		return false
	}
}

func (b *battle) matchesTarget(target skillTarget, holder model.Piece, to pkg.Point) bool {
	side := b.owner(holder)
	switch target {
	case selfTarget, playerTarget:
		return to == holder.Position()
	case allyPiece, allyUnit:
		p := b.piece(to)
		return p != nil && b.owner(p) == side && (target == allyPiece || !b.isLeader(p))
	case enemyTarget:
		return b.targetSide(to) == 1-side
	case ownedLand:
		return b.ownsPlot(side, to)
	case vacantOwnedLand:
		return b.ownsPlot(side, to) && b.vacant(to)
	default:
		return false
	}
}

func (b *battle) countLandTypes(side int) int {
	types := make(map[model.Material]struct{})
	for _, tile := range b.lands {
		if tile.Side == side {
			types[tile.Material] = struct{}{}
		}
	}
	return len(types)
}

func (b *battle) validateMoveSkills(actor model.Piece, to pkg.Point) error {
	for _, raw := range actor.Skills() {
		if skill, ok := skillAt(raw, beforeMove); ok && skill.Effect == restrictMove &&
			!b.skillMatches(skill, actor, to) {
			return fmt.Errorf("%sの移動条件を満たしていません", skill.Name)
		}
	}
	return nil
}

func (b *battle) useSkill(c Command) error {
	actor := b.piece(c.Points[0]).(model.MutablePiece)
	skill, _ := activeSkill(actor, c.Skill)
	if cost := skill.cost(); cost != nil {
		if err := b.pay(b.owner(actor), cost); err != nil {
			return err
		}
	}
	actor.SetUsedActionCost(actor.UsedActionCost() + 1)
	return b.applySkillEffect(skill, actor, c.Points[len(c.Points)-1])
}

func (b *battle) applySkillEffect(skill skillDefinition, holder model.Piece, to pkg.Point) error {
	side := b.owner(holder)
	switch skill.Effect {
	case dealDamage:
		return b.changeHP(to, -skill.Amount)
	case healPiece:
		return b.changeHP(to, skill.Amount)
	case movePiece:
		return b.move(holder.Position(), to, 0)
	case refreshUnit:
		return b.perform(piece_action.PieceRefreshAction{}, pieceEffectArgs(b.piece(to), 0))
	case drawCards:
		return b.drawCards(side, skill.Amount)
	case increaseATK:
		return b.perform(piece_action.PieceATKIncreaseAction{}, pieceEffectArgs(b.piece(to), skill.Amount))
	case gainIncome:
		player := b.player(side)
		materials := player.Materials()
		materials[skill.material] = min(maxSupply, materials[skill.material]+skill.Amount)
		player.SetMaterials(materials)
	case buildWall:
		b.board.RemovePiece(to)
		b.board.SetStructure(to, wall{id: uuid.New(), side: side, hp: skill.Amount})
		b.built[side]++
	default:
		return fmt.Errorf("未対応のスキル効果 %s", skill.Effect)
	}
	return nil
}

func (b *battle) triggerSkills(timing skillTiming, side int) error {
	var holders []uuid.UUID
	for y := range b.size() {
		for x := range b.size() {
			point := pkg.Point{X: x, Y: y}
			holder := b.piece(point)
			if holder == nil || b.owner(holder) != side {
				continue
			}
			for _, raw := range holder.Skills() {
				if _, ok := skillAt(raw, timing); ok {
					holders = append(holders, holder.Id())
					break
				}
			}
		}
	}
	for _, id := range holders {
		holder, alive := b.board.GetPiece(id)
		if !alive {
			continue
		}
		for _, raw := range holder.Skills() {
			skill, ok := skillAt(raw, timing)
			if !ok {
				continue
			}
			holder, alive = b.board.GetPiece(id)
			if !alive {
				break
			}
			if err := b.applyTriggeredSkill(skill, holder); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *battle) applyTriggeredSkill(skill skillDefinition, holder model.Piece) error {
	if !skill.needsPoint() {
		if point := holder.Position(); b.skillMatches(skill, holder, point) {
			return b.applySkillEffect(skill, holder, point)
		}
		return nil
	}
	for y := range b.size() {
		for x := range b.size() {
			point := pkg.Point{X: x, Y: y}
			if b.validPoint(point) && b.skillMatches(skill, holder, point) {
				if err := b.applySkillEffect(skill, holder, point); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (b *battle) damageModifier(timing skillTiming, point pkg.Point, side int) int {
	total := 0
	for _, column := range b.board.Entities() {
		for _, holder := range column {
			if holder == nil || b.owner(holder) != side {
				continue
			}
			for _, raw := range holder.Skills() {
				if skill, ok := skillAt(raw, timing); ok && skill.Effect == modifyHit && b.skillMatches(skill, holder, point) {
					total += skill.Amount
				}
			}
		}
	}
	return total
}
