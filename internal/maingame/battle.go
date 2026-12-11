package maingame

import (
	"errors"
	"fmt"
	"maps"
	"math/rand"

	"frontage/pkg"
	"frontage/pkg/engine/impl/action/card_action"
	"frontage/pkg/engine/impl/action/piece_action"
	"frontage/pkg/engine/impl/action/player_action"
	"frontage/pkg/engine/impl/action/register"
	"frontage/pkg/engine/impl/card"
	"frontage/pkg/engine/logic"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

type objective string

const (
	eliminate objective = "eliminate"
	siege     objective = "siege"
	boss      objective = "boss"
	flag      objective = "ctf"
)

const ongoing, draw = -1, 2

type land struct {
	Side   int `json:"side"`
	Income int `json:"income"`
}

// Walls are values because the board shares structure definitions across copies.
type wall struct {
	id   uuid.UUID
	side int
	hp   int
}

func (w wall) ID() uuid.UUID { return w.id }

type battle struct {
	board      *model.Board
	rules      Rules
	goal       objective
	lands      map[pkg.Point]land
	leaders    [2]uuid.UUID
	ownTurns   [2]int
	built      [2]int
	endedTurns int
	winner     int
}

func newBattle(size int, goal objective, decks [2][]string, random *rand.Rand, rules Rules) *battle {
	register.Init()
	var players [2]model.Player
	for side, keys := range decks {
		cards := make(model.Cards, len(keys))
		for i, key := range keys {
			cards[i] = makeCard(key)
		}
		random.Shuffle(len(cards), func(i, j int) { cards[i], cards[j] = cards[j], cards[i] })
		player := model.NewLocalPlayer(uuid.New(), cards, nil)
		player.SetMaterials(model.Materials{model.AETHER: initialSupply})
		for range min(openingHand, len(cards)) {
			last := len(player.MainDeck) - 1
			player.Hand = append(player.Hand, player.MainDeck[last])
			player.MainDeck = player.MainDeck[:last]
		}
		players[side] = player
	}
	b := &battle{
		board: model.NewBoard(model.NewBoardInfo(pkg.Size{Width: size, Height: size}, model.GENERATION_STRATEGY_CHAIN), players),
		goal:  goal, lands: make(map[pkg.Point]land), winner: ongoing,
		rules: rules,
	}
	for side, y := range []int{size - 1, 0} {
		b.lands[pkg.Point{X: 0, Y: y}] = land{Side: side, Income: 1}
		if goal == flag || side == 1 && goal == eliminate {
			continue
		}
		hp, key := leaderHP, pkg.LocalizeTag("leader")
		if side == 1 && goal == boss {
			hp, key = bossHP, "boss"
		}
		p := model.NewBasePiece(uuid.New(), players[side], pkg.Point{X: size / 2, Y: y}, hp, 0, 0, nil, nil)
		p.SetLocalizeTag(key)
		p.SetMaxActionCost(0)
		b.leaders[side] = p.Id()
		b.board.SetPiece(p.Position(), p)
	}
	return b
}

func (b *battle) size() int { return b.board.Size().Width }
func (b *battle) side() int { return b.board.Phase() }
func (b *battle) player(side int) *model.LocalPlayer {
	return b.board.Players()[side].(*model.LocalPlayer)
}
func (b *battle) supply(side int) int { return b.player(side).Materials()[model.AETHER] }
func (b *battle) setSupply(side, amount int) {
	b.player(side).SetMaterials(model.Materials{model.AETHER: min(maxSupply, amount)})
}
func (b *battle) validPoint(p pkg.Point) bool {
	return p.X >= 0 && p.Y >= 0 && p.X < b.size() && p.Y < b.size() && (b.goal != flag || p.X != b.size()/2)
}
func (b *battle) home(p pkg.Point, side int) bool {
	rows := b.size() / 2
	return side == 0 && p.Y >= b.size()-rows || side == 1 && p.Y < rows
}
func (b *battle) piece(p pkg.Point) model.Piece { return b.board.Entities()[p.X][p.Y] }
func (b *battle) wall(p pkg.Point) (wall, bool) {
	w, ok := b.board.Structures()[p.X][p.Y].(wall)
	return w, ok
}
func (b *battle) vacant(p pkg.Point) bool {
	return b.piece(p) == nil && b.board.Structures()[p.X][p.Y] == nil
}
func (b *battle) owner(p model.Piece) int {
	if p.Owner().ID() == b.player(0).ID() {
		return 0
	}
	return 1
}
func (b *battle) castle(side int) pkg.Point {
	if b.goal != flag {
		return pkg.Point{X: b.size() / 2, Y: b.size() / 2}
	}
	if side == 0 {
		return pkg.Point{X: 1, Y: 0}
	}
	return pkg.Point{X: 5, Y: b.size() - 1}
}

func (b *battle) trial(command Command) (*battle, error) {
	if err := b.validate(command); err != nil {
		return nil, err
	}
	next := *b
	next.board = b.board.Sandbox()
	next.lands = maps.Clone(b.lands)
	if err := next.execute(command); err != nil {
		return nil, err
	}
	return &next, nil
}

func (b *battle) execute(c Command) error {
	side := b.side()
	switch c.Kind {
	case "play":
		if err := b.play(c); err != nil {
			return err
		}
	case "move":
		if err := b.move(c.Points[0], c.Points[1], 1); err != nil {
			return err
		}
	case "attack":
		if err := b.attack(c.Points[0], c.Points[1]); err != nil {
			return err
		}
	case "skill":
		point := c.Points[0]
		b.setSupply(side, b.supply(side)-buildCost)
		b.board.RemovePiece(point)
		b.board.SetStructure(point, wall{id: uuid.New(), side: side, hp: wallHP})
		b.built[side]++
	case "end":
		b.endedTurns++
		if b.goal == siege || b.goal == flag {
			occupant := b.piece(b.castle(side))
			if occupant != nil && b.owner(occupant) == side && !isLeader(occupant) && (b.goal == flag || side == 0) {
				b.winner = side
			}
		}
		if b.winner == ongoing && b.endedTurns == turnLimit {
			b.winner = 1
			if b.goal == flag {
				b.winner = draw
			}
		}
		if b.winner == ongoing {
			b.board = b.board.AdvanceTurn()
			return b.startTurn()
		}
	}
	b.checkOutcome()
	return nil
}

func (b *battle) startTurn() error {
	side := b.side()
	b.ownTurns[side]++
	if limit := b.rules.IncomeTurnLimit; limit == 0 || b.ownTurns[side] <= limit {
		income := 0
		for _, tile := range b.lands {
			if tile.Side == side {
				income += tile.Income
			}
		}
		b.setSupply(side, b.supply(side)+income)
	}
	for _, column := range b.board.Entities() {
		for _, p := range column {
			if p != nil && b.owner(p) == side {
				p.(model.MutablePiece).SetUsedActionCost(0)
			}
		}
	}
	player := b.player(side)
	if b.ownTurns[side] > 1 && len(player.Hand) < handLimit && len(player.MainDeck) > 0 {
		return b.effect(player_action.DrawMainDeckAction{}, player_action.NewDrawActionState(player))
	}
	return nil
}

func (b *battle) checkOutcome() {
	if b.goal == flag {
		return
	}
	if _, alive := b.board.GetPiece(b.leaders[0]); !alive {
		b.winner = 1
		return
	}
	switch b.goal {
	case eliminate:
		for _, column := range b.board.Entities() {
			for _, piece := range column {
				if piece != nil && b.owner(piece) == 1 {
					return
				}
			}
		}
		b.winner = 0
	case boss:
		if _, alive := b.board.GetPiece(b.leaders[1]); !alive {
			b.winner = 0
		}
	}
}

func (b *battle) effect(action logic.EffectAction, state logic.ActionState) error {
	if state == nil {
		return errors.New("効果の対象を取得できません")
	}
	system := logic.NewEventSystem(b.board)
	system.Emit(logic.NewEffectEvent(action, state))
	system.Resolve()
	if system.Board == nil || len(system.AppliedEffects) == 0 {
		return fmt.Errorf("効果 %s を解決できません", action.Tag())
	}
	b.board = system.Board
	return nil
}

func (b *battle) perform(action logic.EffectAction, data map[string]interface{}) error {
	return b.effect(action, action.MakeState(b.board, data))
}

func (b *battle) play(c Command) error {
	side := b.side()
	player := b.player(side)
	instance := player.Hand[c.Index]
	def := cardDefinitions[string(instance.LocalizeTag())]
	b.setSupply(side, b.supply(side)-def.Cost)
	target := c.Points[len(c.Points)-1]
	if def.Kind == unitCard {
		state := card_action.NewPieceSummonActionState(player, model.DECK_TYPE_HAND, instance.(card.Piece), target)
		if err := b.effect(card_action.PieceSummonAction{}, &state); err != nil {
			return err
		}
	} else {
		player.Hand.RemoveById(instance.Id())
	}
	player = b.player(side)
	player.Graveyard = append(player.Graveyard, instance.CardCopy())
	switch def.Kind {
	case landCard:
		b.lands[target] = land{Side: side, Income: def.Value}
		b.built[side]++
	case damageCard:
		return b.changeHP(target, -def.Value)
	case healCard:
		return b.changeHP(target, def.Value)
	case teleportCard:
		return b.move(c.Points[0], target, 0)
	}
	return nil
}

func (b *battle) move(from, to pkg.Point, cost int) error {
	return b.perform(piece_action.PieceMoveAction{}, map[string]interface{}{
		"piece_id": b.piece(from).Id().String(), "from": pkg.PointToMap(from), "to": pkg.PointToMap(to), "action_cost": cost,
	})
}

func (b *battle) attack(from, to pkg.Point) error {
	actor := b.piece(from)
	if b.piece(to) != nil {
		if err := b.perform(piece_action.PieceAttackAction{}, map[string]interface{}{
			"piece_id": actor.Id().String(), "point": pkg.PointToMap(to), "value": actor.ATK(), "action_cost": 1,
		}); err != nil {
			return err
		}
		return b.removeDead(to)
	}
	actor.(model.MutablePiece).SetUsedActionCost(actor.UsedActionCost() + 1)
	return b.changeHP(to, -actor.ATK())
}

func (b *battle) changeHP(point pkg.Point, delta int) error {
	if w, ok := b.wall(point); ok {
		w.hp = min(wallHP, w.hp+delta)
		if w.hp <= 0 {
			b.board.RemoveStructure(point)
		} else {
			b.board.UpdateStructure(w)
		}
		return nil
	}
	p := b.piece(point)
	var action logic.EffectAction = piece_action.PieceHPIncreaseAction{}
	value := min(delta, maxHP(p)-p.HP())
	if delta < 0 {
		action = piece_action.PieceHPDecreaseAction{}
		value = -delta
	}
	if err := b.perform(action, map[string]interface{}{"piece_id": p.Id().String(), "value": value}); err != nil {
		return err
	}
	return b.removeDead(point)
}

func isLeader(p model.Piece) bool {
	return p.LocalizeTag() == "leader" || p.LocalizeTag() == "boss"
}

func maxHP(p model.Piece) int {
	switch p.LocalizeTag() {
	case "leader":
		return leaderHP
	case "boss":
		return bossHP
	}
	return cardDefinitions[string(p.LocalizeTag())].HP
}

func (b *battle) removeDead(point pkg.Point) error {
	if p := b.piece(point); p != nil && p.HP() <= 0 {
		state := piece_action.NewPieceDeathActionState(p)
		return b.effect(piece_action.PieceDeathAction{}, &state)
	}
	return nil
}
