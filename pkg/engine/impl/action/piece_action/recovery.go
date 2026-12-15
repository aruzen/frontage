package piece_action

import (
	"frontage/internal/event"
	"frontage/pkg"
	"frontage/pkg/engine/impl/action"
	"frontage/pkg/engine/logic"
	"frontage/pkg/engine/model"
)

type PieceHealAction struct{ basePieceHPAction }

func (PieceHealAction) Tag() logic.EffectActionTag     { return action.ENTITY_HEAL_ACTION }
func (a PieceHealAction) LocalizeTag() pkg.LocalizeTag { return pkg.LocalizeTag(a.Tag()) }

func (a PieceHealAction) Solve(board *model.Board, state logic.ActionState, context logic.EffectContext) (*model.Board, logic.Summary) {
	s, c, ok := a.CastStateContext(state, context)
	if !ok {
		return board, nil
	}
	healed := 0
	next := updatePiece(board, s, func(piece model.MutablePiece) {
		healed = max(0, min(c.Value, piece.MaxHP()-piece.HP()))
		piece.SetHP(piece.HP() + healed)
	})
	return next, logic.Summary{"delta_hp": healed}
}

type PieceRefreshAction struct {
	logic.BaseAction[PieceOperateActionState, event.BaseEffectContext]
}

func (PieceRefreshAction) Tag() logic.EffectActionTag     { return action.ENTITY_REFRESH_ACTION }
func (a PieceRefreshAction) LocalizeTag() pkg.LocalizeTag { return pkg.LocalizeTag(a.Tag()) }

func (PieceRefreshAction) Act(logic.ActionState, logic.EffectAction, logic.EffectContext) (logic.EffectContext, logic.Summary) {
	context := event.NewBaseEffectContext()
	return &context, nil
}

func (a PieceRefreshAction) Solve(board *model.Board, state logic.ActionState, context logic.EffectContext) (*model.Board, logic.Summary) {
	s, _, ok := a.CastStateContext(state, context)
	if !ok {
		return board, nil
	}
	next := updatePiece(board, s, func(piece model.MutablePiece) { piece.SetUsedActionCost(0) })
	return next, logic.Summary{"used_action_cost": 0}
}
