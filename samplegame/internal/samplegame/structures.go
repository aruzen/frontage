package samplegame

import (
	"fmt"

	"frontage/pkg"
	"frontage/pkg/engine/logic"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

const BarricadeHP = 6

type StructureDefinition struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	HP          int    `json:"hp"`
}

func StructureCatalogue() []StructureDefinition {
	return []StructureDefinition{{Key: "barricade", Name: "防壁", Description: "移動・召喚先をふさぐ建物。攻撃や魔法で破壊できる", Icon: "#", HP: BarricadeHP}}
}

// Stored by value: Board.Copy can safely share immutable structure values.
type sampleStructure struct {
	id, owner uuid.UUID
	hp        int
}

func (s sampleStructure) ID() uuid.UUID { return s.id }

var _ model.Structure = sampleStructure{}

type StructureView struct {
	ID         uuid.UUID
	Position   pkg.Point
	Side, HP   int
	Definition StructureDefinition
}

func (g *Game) Structures() []StructureView {
	result := make([]StructureView, 0)
	for _, target := range g.targets(-1) {
		if target.piece == nil {
			result = append(result, StructureView{ID: target.id, Position: target.point, Side: target.side, HP: target.hp, Definition: StructureCatalogue()[0]})
		}
	}
	return result
}

// boardTarget describes either layer of the board for combat and spell targeting.
type boardTarget struct {
	id        uuid.UUID
	point     pkg.Point
	side      int
	hp, maxHP int
	name      string
	piece     model.Piece // Nil for a structure.
}

func (g *Game) occupied(point pkg.Point) bool {
	return inBounds(point) && (g.at(point) != nil || g.Board.Structures()[point.X][point.Y] != nil)
}

func (g *Game) targetAt(point pkg.Point) (boardTarget, bool) {
	if !inBounds(point) {
		return boardTarget{}, false
	}
	if piece := g.at(point); piece != nil {
		return boardTarget{id: piece.Id(), point: point, side: g.owner(piece), hp: piece.HP(), maxHP: MaxHP(piece), name: PieceName(piece), piece: piece}, true
	}
	if structure, ok := g.Board.Structures()[point.X][point.Y].(sampleStructure); ok {
		side := -1
		for i, player := range g.Board.Players() {
			if player.ID() == structure.owner {
				side = i
			}
		}
		return boardTarget{id: structure.id, point: point, side: side, hp: structure.hp, maxHP: BarricadeHP, name: "防壁"}, true
	}
	return boardTarget{}, false
}

func (g *Game) targets(side int) []boardTarget {
	var result []boardTarget
	for y := 0; y < Size; y++ {
		for x := 0; x < Size; x++ {
			if target, ok := g.targetAt(pkg.Point{X: x, Y: y}); ok && (side < 0 || target.side == side) {
				result = append(result, target)
			}
		}
	}
	return result
}

func (g *Game) targetByID(id uuid.UUID) (boardTarget, bool) {
	for _, target := range g.targets(-1) {
		if target.id == id {
			return target, true
		}
	}
	return boardTarget{}, false
}

func (g *Game) changeStructureHP(target boardTarget, delta int) error {
	if delta == 0 {
		return nil
	}
	if err := g.perform(structureHPAction{}, map[string]interface{}{"structure_id": target.id.String(), "value": delta}); err != nil {
		return err
	}
	if target.hp+delta <= 0 {
		g.clearStatus(target.id)
		g.Stats.StructuresDestroyed++
		g.Events = append(g.Events, fmt.Sprintf("%sの%s（%s）が破壊された", SideName(target.side), target.name, PointName(target.point)))
	}
	return nil
}

type structureHPState struct {
	ID    uuid.UUID
	Value int
}

func (s *structureHPState) ToMap() map[string]interface{} {
	return map[string]interface{}{"structure_id": s.ID.String(), "value": s.Value}
}
func (s *structureHPState) FromMap(_ *model.Board, input map[string]interface{}) error {
	var err error
	if s.ID, err = pkg.ToUUID(input["structure_id"]); err != nil {
		return err
	}
	s.Value, err = pkg.ToInt(input["value"])
	return err
}

// The value context has the same serialization as the existing sample action.
type structureHPAction struct {
	logic.BaseAction[structureHPState, actionCostContext]
}

func (structureHPAction) Tag() logic.EffectActionTag     { return "sample/structure_hp" }
func (a structureHPAction) LocalizeTag() pkg.LocalizeTag { return pkg.LocalizeTag(a.Tag()) }
func (structureHPAction) Act(state logic.ActionState, _ logic.EffectAction, _ logic.EffectContext) (logic.EffectContext, logic.Summary) {
	if s, ok := state.(*structureHPState); ok {
		return &actionCostContext{Value: s.Value}, nil
	}
	return nil, nil
}
func (a structureHPAction) Solve(board *model.Board, state logic.ActionState, context logic.EffectContext) (*model.Board, logic.Summary) {
	s, c, ok := a.CastStateContext(state, context)
	if !ok || board == nil {
		return nil, nil
	}
	structure, exists := board.GetStructure(s.ID)
	current, known := structure.(sampleStructure)
	if !exists || !known {
		return nil, nil
	}
	next := board.Next()
	current.hp = min(BarricadeHP, current.hp+c.Value)
	if current.hp <= 0 {
		for x, column := range next.Structures() {
			for y, entry := range column {
				if entry != nil && entry.ID() == s.ID {
					next.RemoveStructure(pkg.Point{X: x, Y: y})
				}
			}
		}
	} else {
		next.UpdateStructure(current)
	}
	return next, logic.Summary{"structure_id": s.ID.String(), "value": c.Value}
}
