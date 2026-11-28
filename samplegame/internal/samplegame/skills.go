package samplegame

import (
	"fmt"

	"frontage/pkg"
	"frontage/pkg/engine/impl/action/piece_action"
	"frontage/pkg/engine/logic"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

const BuildSkillTag model.SkillTag = "build"

type SkillDefinition struct {
	Key         model.SkillTag `json:"key"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Cost        int            `json:"cost"`
	Targets     int            `json:"targets"` // Excludes the source unit.
	Structure   string         `json:"structure"`
}

type pieceSkill interface {
	model.Skill
	Definition() SkillDefinition
	Action() logic.EffectAction
}

func SkillDefinitions(skills []model.Skill) []SkillDefinition {
	result := make([]SkillDefinition, 0, len(skills))
	for _, skill := range skills {
		if active, ok := skill.(pieceSkill); ok {
			result = append(result, active.Definition())
		}
	}
	return result
}

// Skill definitions contain no actor state and are safe to share across copies.
type buildSkill struct{}

func (buildSkill) Tag() model.SkillTag { return BuildSkillTag }
func (buildSkill) Definition() SkillDefinition {
	return SkillDefinition{Key: BuildSkillTag, Name: "建設", Description: "自身を消滅させ、同じマスにHP6の防壁を建てる。撃破には数えない", Cost: 1, Structure: "barricade"}
}
func (buildSkill) Action() logic.EffectAction { return buildAction{} }

func findPieceSkill(actor model.Piece, key string) (pieceSkill, bool) {
	for _, candidate := range actor.Skills() {
		if active, ok := candidate.(pieceSkill); ok && string(active.Tag()) == key {
			return active, true
		}
	}
	return nil, false
}

func (g *Game) validateSkill(command Command) error {
	if len(command.Targets) != 1 {
		return fmt.Errorf("skill 発動元 スキル名（例: skill B4 build）")
	}
	actor := g.at(command.Targets[0])
	if actor == nil || g.owner(actor) != g.Side() || isCore(actor) {
		return fmt.Errorf("自分のユニットを指定してください")
	}
	skill, ok := findPieceSkill(actor, command.Skill)
	if !ok {
		return fmt.Errorf("そのユニットは指定されたスキルを持っていません")
	}
	if actor.UsedActionCost() >= actor.MaxActionCost() || g.Frozen(actor.Id()) {
		return fmt.Errorf("そのユニットは行動できません")
	}
	if g.Mana(g.Side()) < skill.Definition().Cost {
		return fmt.Errorf("マナが足りません")
	}
	point := actor.Position()
	if g.Board.Structures()[point.X][point.Y] != nil {
		return fmt.Errorf("そのマスにはすでにStructureがあります")
	}
	return nil
}

func (g *Game) SkillAvailable(point pkg.Point, key model.SkillTag) bool {
	return g.validate(Command{Kind: "skill", Skill: string(key), Targets: []pkg.Point{point}}) == nil
}

func (g *Game) useSkill(command Command) error {
	actor := g.at(command.Targets[0])
	skill, _ := findPieceSkill(actor, command.Skill)
	def := skill.Definition()
	g.Board = g.Board.Next()
	g.player(g.Side()).SetMaterials(model.Materials{model.AETHER: g.Mana(g.Side()) - def.Cost})
	state := piece_action.NewPieceDeathActionState(actor)
	if err := g.resolve(skill.Action(), &state); err != nil {
		return err
	}
	g.clearStatus(actor.Id())
	g.Stats.Skills++
	g.Stats.StructuresBuilt++
	g.Events = append(g.Events, fmt.Sprintf("%sの%sがスキル「%s」を使用。%sに防壁を建て、建築家は消滅した", SideName(g.Side()), PieceName(actor), def.Name, PointName(actor.Position())))
	return nil
}

type buildAction struct {
	logic.BaseAction[piece_action.PieceDeathActionState, piece_action.PieceDeathActionContext]
}

func (buildAction) Tag() logic.EffectActionTag     { return "sample/build" }
func (a buildAction) LocalizeTag() pkg.LocalizeTag { return pkg.LocalizeTag(a.Tag()) }
func (buildAction) Act(_ logic.ActionState, _ logic.EffectAction, _ logic.EffectContext) (logic.EffectContext, logic.Summary) {
	return &piece_action.PieceDeathActionContext{}, nil
}
func (a buildAction) Solve(board *model.Board, state logic.ActionState, context logic.EffectContext) (*model.Board, logic.Summary) {
	s, _, ok := a.CastStateContext(state, context)
	if !ok || board == nil {
		return nil, nil
	}
	actor, exists := board.GetPiece(s.PieceID())
	if !exists || !actor.HaveSkill(BuildSkillTag) || actor.HP() <= 0 || actor.Owner() == nil || actor.Owner().ID() != board.ActivePlayer().ID() || actor.UsedActionCost() >= actor.MaxActionCost() {
		return nil, nil
	}
	point := actor.Position()
	if board.Structures()[point.X][point.Y] != nil {
		return nil, nil
	}
	next := board.Next()
	structure := sampleStructure{id: uuid.New(), owner: actor.Owner().ID(), hp: BarricadeHP}
	next.RemovePiece(point)
	next.SetStructure(point, structure)
	return next, logic.Summary{"piece_id": actor.Id().String(), "structure_id": structure.ID().String(), "point": pkg.PointToMap(point)}
}
