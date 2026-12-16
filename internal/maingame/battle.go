package maingame

import (
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"slices"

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
	duel      objective = "duel"
	assault   objective = "assault"
)

const ongoing, draw = -1, 2

type land struct {
	Side     int
	Income   int
	Material model.Material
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
	primary    [2]model.Material
	leaders    [2]uuid.UUID
	ownTurns   [2]int
	built      [2]int
	endedTurns int
	winner     int
	catalog    cardCatalog
	castleOnly bool
}

func newBattle(size int, goal objective, decks [2][]string, random *rand.Rand, rules Rules, factions [2]leaderDefinition, catalog cardCatalog) *battle {
	register.Init()
	var players [2]model.Player
	var primary [2]model.Material
	for side, keys := range decks {
		primary[side] = factions[side].material
		if primary[side] == nil {
			primary[side] = model.AETHER
		}
		cards := make(model.Cards, len(keys))
		for i, key := range keys {
			def, _ := catalog.find(key)
			cards[i] = newCard(def)
		}
		random.Shuffle(len(cards), func(i, j int) { cards[i], cards[j] = cards[j], cards[i] })
		handSize := openingHand
		if side == 1 && (goal == flag || goal == duel) {
			handSize += secondHand
		}
		opening := len(cards) - min(handSize, len(cards))
		if factions[side].material != nil && !slices.ContainsFunc(cards[opening:], catalog.isUnit) {
			if unit := slices.IndexFunc(cards[:opening], catalog.isUnit); unit >= 0 {
				cards[opening], cards[unit] = cards[unit], cards[opening]
			}
		}
		player := model.NewLocalPlayer(uuid.New(), cards, nil)
		player.SetMaterials(model.Materials{primary[side]: initialSupply})
		for range min(handSize, len(cards)) {
			last := len(player.MainDeck) - 1
			player.Hand = append(player.Hand, player.MainDeck[last])
			player.MainDeck = player.MainDeck[:last]
		}
		players[side] = player
	}
	b := &battle{
		board: model.NewBoard(model.NewBoardInfo(pkg.Size{Width: size, Height: size}, model.GENERATION_STRATEGY_CHAIN), players),
		goal:  goal, lands: make(map[pkg.Point]land), winner: ongoing, primary: primary,
		rules: rules, catalog: catalog,
	}
	for side, y := range []int{size - 1, 0} {
		if factions[side].material != nil {
			b.placeLeader(side, factions[side])
			continue
		}
		b.lands[pkg.Point{X: 0, Y: y}] = land{Side: side, Income: 1, Material: model.AETHER}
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
func (b *battle) supply(side int) int { return b.player(side).Materials()[b.primary[side]] }
func (b *battle) setSupply(side, amount int) {
	player := b.player(side)
	materials := player.Materials()
	materials[b.primary[side]] = min(maxSupply, amount)
	player.SetMaterials(materials)
}

func (b *battle) pay(side int, cost model.Materials) error {
	player := b.player(side)
	remaining, ok := player.Materials().Pay(cost, b.rules.MaterialPayment)
	if !ok {
		return errors.New("資材が足りません")
	}
	player.SetMaterials(remaining)
	return nil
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
		if err := b.useSkill(c); err != nil {
			return err
		}
	case "end":
		b.endedTurns++
		if target := b.castle(side); (b.goal == flag || side == 0) && b.isCastle(target) {
			occupant := b.piece(target)
			if occupant != nil && b.owner(occupant) == side && !b.isLeader(occupant) {
				b.winner = side
			}
		}
		if b.winner == ongoing && b.endedTurns == turnLimit {
			b.winner = 1
			if b.goal == flag || b.goal == duel {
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
		player := b.player(side)
		materials := player.Materials()
		for _, tile := range b.lands {
			if tile.Side == side {
				materials[tile.Material] = min(maxSupply, materials[tile.Material]+tile.Income)
			}
		}
		player.SetMaterials(materials)
		if err := b.triggerSkills(onLandIncome, side); err != nil {
			return err
		}
	}
	if err := b.triggerSkills(onTurnStart, side); err != nil {
		return err
	}
	for _, column := range b.board.Entities() {
		for _, p := range column {
			if p != nil && b.owner(p) == side {
				p.(model.MutablePiece).SetUsedActionCost(0)
			}
		}
	}
	if b.ownTurns[side] > 1 {
		return b.drawCards(side, 1)
	}
	return nil
}

func (b *battle) drawCards(side, amount int) error {
	player := b.player(side)
	for range min(amount, handLimit-len(player.Hand), len(player.MainDeck)) {
		if err := b.effect(player_action.DrawMainDeckAction{}, player_action.NewDrawActionState(player)); err != nil {
			return err
		}
		player = b.player(side)
	}
	return nil
}

func (b *battle) checkOutcome() {
	if b.winner != ongoing {
		return
	}
	if b.goal == assault || b.castleOnly {
		return
	}
	if b.goal == duel {
		_, alive0 := b.board.GetPiece(b.leaders[0])
		_, alive1 := b.board.GetPiece(b.leaders[1])
		switch {
		case !alive0 && !alive1:
			b.winner = draw
		case !alive0:
			b.winner = 1
		case !alive1:
			b.winner = 0
		}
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
	case boss, flag:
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
	def, _ := b.catalog.of(instance)
	if err := b.pay(side, instance.PlayCost()); err != nil {
		return err
	}
	if def.Kind == drawSpell {
		player.Hand.RemoveById(instance.Id())
		player.Graveyard = append(player.Graveyard, instance.CardCopy())
		return b.drawCards(side, def.Value)
	}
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
		b.lands[target] = land{Side: side, Income: def.Value, Material: def.produces}
		b.built[side]++
	case damageCard:
		return b.changeHP(target, -def.Value)
	case healCard:
		return b.changeHP(target, def.Value)
	case compositeCard:
		return b.playCompositeCard(def, c)
	case teleportCard:
		return b.move(c.Points[0], target, 0)
	case refreshCard:
		return b.perform(piece_action.PieceRefreshAction{}, pieceEffectArgs(b.piece(target), 0))
	}
	return nil
}

func (b *battle) move(from, to pkg.Point, cost int) error {
	if err := b.validateMoveSkills(b.piece(from), to); err != nil {
		return err
	}
	action, state := b.moveEffect(from, to, cost)
	return b.effect(action, state)
}

func (b *battle) moveEffect(from, to pkg.Point, cost int) (piece_action.PieceMoveAction, logic.ActionState) {
	action := piece_action.PieceMoveAction{}
	return action, action.MakeState(b.board, map[string]interface{}{
		"piece_id": b.piece(from).Id().String(), "from": pkg.PointToMap(from), "to": pkg.PointToMap(to), "action_cost": cost,
	})
}

func pieceEffectArgs(piece model.Piece, amount int) map[string]interface{} {
	return map[string]interface{}{"piece_id": piece.Id().String(), "value": amount}
}

func (b *battle) effectDamage(piece model.Piece, amount int) int {
	return max(0, amount+b.damageModifier(onEffectDamage, piece.Position(), b.owner(piece)))
}

func (b *battle) attack(from, to pkg.Point) error {
	actor := b.piece(from)
	damage := max(0, actor.ATK()+b.damageModifier(beforeAttack, from, b.owner(actor)))
	if target := b.piece(to); target != nil {
		damage = max(0, damage+b.damageModifier(onAttackDamage, to, b.owner(target)))
		if err := b.perform(piece_action.PieceAttackAction{}, map[string]interface{}{
			"piece_id": actor.Id().String(), "point": pkg.PointToMap(to), "value": damage, "action_cost": 1,
		}); err != nil {
			return err
		}
		return b.removeDead(to)
	}
	actor.(model.MutablePiece).SetUsedActionCost(actor.UsedActionCost() + 1)
	return b.changeHP(to, -damage)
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
	var action logic.EffectAction = piece_action.PieceHealAction{}
	value := delta
	if delta < 0 {
		action = piece_action.PieceHPDecreaseAction{}
		value = b.effectDamage(p, -delta)
	}
	if err := b.perform(action, pieceEffectArgs(p, value)); err != nil {
		return err
	}
	return b.removeDead(point)
}

func (b *battle) isLeader(p model.Piece) bool {
	return p.Id() == b.leaders[0] || p.Id() == b.leaders[1]
}

func (b *battle) removeDead(point pkg.Point) error {
	if p := b.piece(point); p != nil && p.HP() <= 0 {
		owner := b.owner(p)
		state := piece_action.NewPieceDeathActionState(p)
		if err := b.effect(piece_action.PieceDeathAction{}, &state); err != nil {
			return err
		}
		return b.triggerSkills(onAllyDeath, owner)
	}
	return nil
}
