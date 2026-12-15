package maingame

import (
	"fmt"
	"slices"

	"frontage/internal/event"
	"frontage/pkg"
	"frontage/pkg/engine/impl/action/piece_action"
	"frontage/pkg/engine/impl/action/player_action"
	"frontage/pkg/engine/logic"
	"frontage/pkg/engine/model"
)

type cardEffectTarget string

const (
	selectedAllyPiece cardEffectTarget = "selected_ally_piece"
	selectedAllyUnit  cardEffectTarget = "selected_ally_unit"
	selectedEnemy     cardEffectTarget = "selected_enemy_piece"
	destination       cardEffectTarget = "destination"
	castingUnit       cardEffectTarget = "casting_unit"
	castingPlayer     cardEffectTarget = "casting_player"
	ownCore           cardEffectTarget = "own_core"
)

type cardEffect struct {
	Effect skillEffect      `json:"effect"`
	Target cardEffectTarget `json:"target"`
	Amount int              `json:"amount"`
}

func (d CardDefinition) hasEffect(effect skillEffect) bool {
	return slices.ContainsFunc(d.effects, func(step cardEffect) bool { return step.Effect == effect })
}

func (b *battle) cardEffectPiece(target cardEffectTarget, c Command) model.Piece {
	switch target {
	case selectedAllyPiece, selectedAllyUnit, selectedEnemy:
		return b.piece(c.Points[len(c.Points)-1])
	case castingUnit:
		return b.piece(c.Points[0])
	case ownCore:
		piece, _ := b.board.GetPiece(b.leaders[b.side()])
		return piece
	default:
		return nil
	}
}

func (b *battle) validateCompositeCard(def CardDefinition, c Command) error {
	side := b.side()
	for _, step := range def.effects {
		switch step.Target {
		case selectedAllyPiece, selectedAllyUnit, selectedEnemy:
			piece := b.cardEffectPiece(step.Target, c)
			if piece == nil {
				return fmt.Errorf("効果の対象となる駒を指定してください")
			}
			enemy := b.owner(piece) != side
			if enemy != (step.Target == selectedEnemy) || step.Target == selectedAllyUnit && b.isLeader(piece) {
				return fmt.Errorf("効果に合った陣営の駒を指定してください")
			}
		case destination:
			if err := b.validateTeleport(c.Points[0], c.Points[len(c.Points)-1]); err != nil {
				return err
			}
		}
	}
	return nil
}

type cardEffectAction struct {
	logic.BaseAction[logic.SystemNoticeState, event.BaseEffectContext]
	children []*logic.EffectEvent
}

var (
	_ logic.EffectAction      = cardEffectAction{}
	_ logic.MultiEffectAction = cardEffectAction{}
)

func (cardEffectAction) Tag() logic.EffectActionTag     { return "maingame.card.resolve_effects" }
func (a cardEffectAction) LocalizeTag() pkg.LocalizeTag { return pkg.LocalizeTag(a.Tag()) }

func (cardEffectAction) Act(logic.ActionState, logic.EffectAction, logic.EffectContext) (logic.EffectContext, logic.Summary) {
	context := event.NewBaseEffectContext()
	return &context, nil
}

func (cardEffectAction) Solve(board *model.Board, _ logic.ActionState, _ logic.EffectContext) (*model.Board, logic.Summary) {
	return board, nil
}

func (a cardEffectAction) SubEffects(logic.ActionState) []*logic.EffectEvent {
	return a.children
}

func (b *battle) playCompositeCard(def CardDefinition, c Command) error {
	player := b.player(b.side())
	drawsLeft := min(handLimit-len(player.Hand), len(player.MainDeck))
	children := make([]*logic.EffectEvent, 0, len(def.effects))
	for _, step := range def.effects {
		if step.Effect == drawCards {
			for range min(step.Amount, drawsLeft) {
				children = append(children, logic.NewEffectEvent(player_action.DrawMainDeckAction{},
					player_action.NewDrawActionState(player)))
				drawsLeft--
			}
			continue
		}
		child, err := b.bindCardEffect(step, c)
		if err != nil {
			return err
		}
		children = append(children, child)
	}
	if err := b.effect(cardEffectAction{children: children}, &logic.SystemNoticeState{}); err != nil {
		return err
	}
	if def.hasEffect(dealDamage) {
		return b.removeDead(c.Points[len(c.Points)-1])
	}
	return nil
}

// Bind unit effects by ID so later steps still find a unit that has just moved.
func (b *battle) bindCardEffect(step cardEffect, c Command) (*logic.EffectEvent, error) {
	if step.Effect == movePiece {
		action, state := b.moveEffect(c.Points[0], c.Points[len(c.Points)-1], 0)
		if state == nil {
			return nil, fmt.Errorf("転移の対象を取得できません")
		}
		return logic.NewEffectEvent(action, state), nil
	}
	piece := b.cardEffectPiece(step.Target, c)
	if piece == nil {
		return nil, fmt.Errorf("効果の対象となる駒が見つかりません")
	}
	var action logic.EffectAction
	value := step.Amount
	switch step.Effect {
	case healPiece:
		action = piece_action.PieceHealAction{}
	case dealDamage:
		action = piece_action.PieceHPDecreaseAction{}
		value = b.effectDamage(piece, value)
	case increaseATK:
		action = piece_action.PieceATKIncreaseAction{}
	case refreshUnit:
		action = piece_action.PieceRefreshAction{}
	default:
		return nil, fmt.Errorf("未対応のカード効果 %s", step.Effect)
	}
	state := action.MakeState(b.board, pieceEffectArgs(piece, value))
	if state == nil {
		return nil, fmt.Errorf("効果 %s の対象を取得できません", step.Effect)
	}
	return logic.NewEffectEvent(action, state), nil
}
