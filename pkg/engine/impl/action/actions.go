package action

import (
	"fmt"
	"frontage/pkg/engine/logic"
	"sync"
)

var (
	CARD_PIECE_HP_INCREASE_ACTION  logic.EffectActionTag = "cardaction.piece.hp_increase"
	CARD_PIECE_HP_DECREASE_ACTION  logic.EffectActionTag = "cardaction.piece.hp_decrease"
	CARD_PIECE_HP_FIX_ACTION       logic.EffectActionTag = "cardaction.piece.hp_fix"
	CARD_PIECE_MP_INCREASE_ACTION  logic.EffectActionTag = "cardaction.piece.mp_increase"
	CARD_PIECE_MP_DECREASE_ACTION  logic.EffectActionTag = "cardaction.piece.mp_decrease"
	CARD_PIECE_MP_FIX_ACTION       logic.EffectActionTag = "cardaction.piece.mp_fix"
	CARD_PIECE_ATK_INCREASE_ACTION logic.EffectActionTag = "cardaction.piece.atk_increase"
	CARD_PIECE_ATK_DECREASE_ACTION logic.EffectActionTag = "cardaction.piece.atk_decrease"
	CARD_PIECE_ATK_FIX_ACTION      logic.EffectActionTag = "cardaction.piece.atk_fix"
	CARD_PIECE_SUMMON_ACTION       logic.EffectActionTag = "cardaction.piece.summon"
	ENTITY_SUMMON_ACTION           logic.EffectActionTag = "pieceaction.piece.summon"
	ENTITY_MOVE_ACTION             logic.EffectActionTag = "pieceaction.piece.move"
	ENTITY_ATTACK_ACTION           logic.EffectActionTag = "pieceaction.piece.attack"
	ENTITY_INVASION_ACTION         logic.EffectActionTag = "pieceaction.piece.invasion"
	ENTITY_HP_INCREASE_ACTION      logic.EffectActionTag = "pieceaction.piece.hp_increase"
	ENTITY_HEAL_ACTION             logic.EffectActionTag = "pieceaction.piece.heal"
	ENTITY_HP_DECREASE_ACTION      logic.EffectActionTag = "pieceaction.piece.hp_decrease"
	ENTITY_HP_FIX_ACTION           logic.EffectActionTag = "pieceaction.piece.hp_fix"
	ENTITY_MP_INCREASE_ACTION      logic.EffectActionTag = "pieceaction.piece.mp_increase"
	ENTITY_MP_DECREASE_ACTION      logic.EffectActionTag = "pieceaction.piece.mp_decrease"
	ENTITY_MP_FIX_ACTION           logic.EffectActionTag = "pieceaction.piece.mp_fix"
	ENTITY_ATK_INCREASE_ACTION     logic.EffectActionTag = "pieceaction.piece.atk_increase"
	ENTITY_ATK_DECREASE_ACTION     logic.EffectActionTag = "pieceaction.piece.atk_decrease"
	ENTITY_ATK_FIX_ACTION          logic.EffectActionTag = "pieceaction.piece.atk_fix"
	ENTITY_REFRESH_ACTION          logic.EffectActionTag = "pieceaction.piece.refresh"
	PIECE_DEATH_ACTION             logic.EffectActionTag = "pieceaction.piece.death"
	PIECE_DEATH_BY_BURN_ACTION     logic.EffectActionTag = "pieceaction.piece.death_by_burn"
	PIECE_DEATH_BY_ATTACK_ACTION   logic.EffectActionTag = "pieceaction.piece.death_by_attack"
	PIECE_DEATH_BY_INVASION_ACTION logic.EffectActionTag = "pieceaction.piece.death_by_invasion"
	PLAYER_DRAW_MAIN_DECK_ACTION   logic.EffectActionTag = "playeraction.deck.draw_main"
	PLAYER_DRAW_SUB_DECK_ACTION    logic.EffectActionTag = "playeraction.deck.draw_sub"
)

var (
	CANCEL_MODIFY_ACTION logic.ModifyActionTag = "system.cancel"
)

var (
	GAME_START_ACTION  logic.EffectActionTag = logic.GAME_START_ACTION_TAG
	GAME_FINISH_ACTION logic.EffectActionTag = logic.GAME_FINISH_ACTION_TAG
	TURN_START_ACTION  logic.EffectActionTag = logic.TURN_START_ACTION_TAG
	TURN_END_ACTION    logic.EffectActionTag = logic.TURN_END_ACTION_TAG
	PLAYER_WIN_ACTION  logic.EffectActionTag = logic.PLAYER_WIN_ACTION_TAG
	PLAYER_LOSE_ACTION logic.EffectActionTag = logic.PLAYER_LOSE_ACTION_TAG
)

var (
	actionTableMu     sync.RWMutex
	effectActionTable map[logic.EffectActionTag]logic.EffectAction
	modifyActionTable map[logic.ModifyActionTag]logic.ModifyAction
)

func Register(tag logic.EffectActionTag, action logic.EffectAction) error {
	actionTableMu.Lock()
	defer actionTableMu.Unlock()
	if effectActionTable == nil {
		effectActionTable = make(map[logic.EffectActionTag]logic.EffectAction)
	}
	if _, ok := effectActionTable[tag]; ok {
		return fmt.Errorf("effect action tag %s is already registered", tag)
	}
	effectActionTable[tag] = action
	return nil
}

func RegisterModify(tag logic.ModifyActionTag, action logic.ModifyAction) error {
	actionTableMu.Lock()
	defer actionTableMu.Unlock()
	if modifyActionTable == nil {
		modifyActionTable = make(map[logic.ModifyActionTag]logic.ModifyAction)
	}
	if _, ok := modifyActionTable[tag]; ok {
		return fmt.Errorf("modify action tag %s is already registered", tag)
	}
	modifyActionTable[tag] = action
	return nil
}

func FindActionEffect(tag logic.EffectActionTag) logic.EffectAction {
	actionTableMu.RLock()
	defer actionTableMu.RUnlock()
	return effectActionTable[tag]
}

func FindActionModify(tag logic.ModifyActionTag) logic.ModifyAction {
	actionTableMu.RLock()
	defer actionTableMu.RUnlock()
	return modifyActionTable[tag]
}
