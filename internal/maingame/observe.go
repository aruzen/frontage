package maingame

import (
	"slices"

	"frontage/pkg"
	"frontage/pkg/engine/model"
)

// Training observations describe the battle from the acting side. Cards,
// pieces, and skills appear only through their rules, never through keys or
// names, and materials are ordered relative to the two leaders' colors.
const (
	ObsWidth         = 7
	ObsCells         = ObsWidth * ObsWidth
	ObsBoardChannels = boardFeatures
	ObsGlobalSize    = globalFeatures
	ObsHandSlots     = handLimit
	ObsCardSize      = cardFeatures
	// Each encoded command holds the kind, hand slot, source cell, target cell,
	// and active skill slot. Unused fields are -1.
	ObsActionFields = 5
)

// Command kinds in the first encoded action field.
const (
	ActionPlay = iota
	ActionMove
	ActionAttack
	ActionSkill
	ActionEnd
)

var (
	obsTimings      = [...]skillTiming{onActivate, beforeMove, onTurnStart, onLandIncome, onAllyDeath, beforeAttack, onAttackDamage, onEffectDamage}
	obsTargets      = [...]skillTarget{selfTarget, playerTarget, allyPiece, allyUnit, enemyTarget, ownedLand, vacantOwnedLand}
	obsEffects      = [...]skillEffect{restrictMove, dealDamage, healPiece, movePiece, refreshUnit, drawCards, increaseATK, modifyHit, gainIncome, buildWall}
	obsConditions   = [...]skillCondition{injured, actionSpent, atBaseATK, canDraw, distinctLands, canBuild}
	cardStepEffects = [...]skillEffect{dealDamage, healPiece, movePiece, refreshUnit, drawCards, increaseATK}
	cardStepTargets = [...]cardEffectTarget{selectedAllyPiece, selectedAllyUnit, selectedEnemy, destination, castingUnit, castingPlayer, ownCore}
	// Single-effect spells are encoded as the composite step they behave like.
	spellTargets = map[cardKind]cardEffectTarget{
		damageCard: selectedEnemy, healCard: selectedAllyPiece, teleportCard: destination, refreshCard: selectedAllyUnit, drawSpell: castingPlayer,
	}
)

const (
	materialCount = 12
	// Timing, target, effect, and condition one-hots, then amount, minimum and
	// maximum range, unlimited range, threshold, and activation cost.
	skillFeatures = len(obsTimings) + len(obsTargets) + len(obsEffects) + len(obsConditions) + 6
)

const (
	cardPresent     = 0
	cardKindAt      = 1 // unit, land, spell
	cardCostAt      = 4 // total, then one amount per material slot
	cardLandsAt     = cardCostAt + 1 + materialCount
	cardMissingLand = cardLandsAt + materialCount
	cardAffordable  = cardMissingLand + 1
	cardPlayable    = cardAffordable + 1
	cardStatsAt     = cardPlayable + 1 // HP, attack, range
	cardSkillsAt    = cardStatsAt + 3
	cardProducesAt  = cardSkillsAt + skillFeatures
	cardIncome      = cardProducesAt + materialCount
	cardStepsAt     = cardIncome + 1
	cardStepCount   = cardStepsAt + len(cardStepEffects)*len(cardStepTargets)
	cardNeedsSource = cardStepCount + 1
	cardFeatures    = cardNeedsSource + 1
)

const (
	boardValid = iota
	boardHome
	boardGoal   // the castle this side must occupy
	boardDefend // the castle the opponent must occupy
	boardX
	boardY
	boardOwnLand
	boardOwnIncome
	boardEnemyLand
	boardEnemyIncome
	boardOwnColor
	boardEnemyColor
	boardOwnWall
	boardEnemyWall
	boardPieces // own piece block, then enemy piece block
)

const (
	piecePresent = iota
	pieceHP
	pieceMaxHP
	pieceATK
	pieceBonusATK
	pieceRange
	pieceMove
	pieceReady
	pieceLeader
	pieceSkillReady
	pieceTimingsAt
	pieceEffectsAt = pieceTimingsAt + len(obsTimings)
	pieceFeatures  = pieceEffectsAt + len(obsEffects)
)

const boardFeatures = boardPieces + 2*pieceFeatures

const (
	globalTurn = iota
	globalOwnTurns
	globalEnemyTurns
	globalIncomeLimited
	globalOwnIncomeLeft
	globalEnemyIncomeLeft
	globalMirror
	globalOwnLeaderHP
	globalEnemyLeaderHP
	globalOwnHand
	globalOwnDeck
	globalOwnGrave
	globalEnemyHand
	globalEnemyDeck
	globalEnemyGrave
	globalOwnBuilt
	globalEnemyBuilt
	globalOwnLandTypes
	globalEnemyLandTypes
	globalOwnMaterialsAt
	globalEnemyMaterialsAt    = globalOwnMaterialsAt + materialCount
	globalOwnIncomeAt         = globalEnemyMaterialsAt + materialCount
	globalEnemyIncomeAt       = globalOwnIncomeAt + materialCount
	globalOwnLeaderSkillsAt   = globalEnemyIncomeAt + materialCount
	globalEnemyLeaderSkillsAt = globalOwnLeaderSkillsAt + skillFeatures
	globalDeckAt              = globalEnemyLeaderSkillsAt + skillFeatures // mean features of the remaining deck
	globalFeatures            = globalDeckAt + cardFeatures
)

// ActiveSide reports the side whose battle decision is pending, or -1 outside a battle.
func (g *Game) ActiveSide() int {
	if g.phase != BattlePhase {
		return -1
	}
	return g.battle.side()
}

// Winner reports the winning side, 2 for a draw, or -1 while the battle continues.
func (g *Game) Winner() int {
	if g.battle == nil {
		return ongoing
	}
	return g.battle.winner
}

// Score is the heuristic evaluation used by the built-in opponent.
func (g *Game) Score(side int) float64 { return g.battle.score(side) }

// GreedyCommand returns the built-in one-ply opponent's choice for the active side.
func (g *Game) GreedyCommand() Command { return g.battle.bestCommand() }

// Observe writes the acting side's view of the current battle. legal must be the
// commands returned by LegalCommands for this state. The slices must hold
// ObsBoardChannels*ObsCells, ObsGlobalSize, and ObsHandSlots*ObsCardSize values.
func (g *Game) Observe(legal []Command, board, global, hand []float32) {
	g.battle.observe(legal, board, global, hand)
}

// EncodeCommand writes ObsActionFields values describing a battle command from
// the acting side's perspective.
func (g *Game) EncodeCommand(c Command, out []int32) { g.battle.encodeCommand(c, out) }

type materialSlots map[model.Material]int

func (b *battle) materialSlots(side int) materialSlots {
	order := make([]model.Material, 0, materialCount)
	order = append(order, b.primary[side])
	if b.primary[1-side] != b.primary[side] {
		order = append(order, b.primary[1-side])
	}
	for _, material := range model.EnumerateMaterial() {
		if !slices.Contains(order, material) {
			order = append(order, material)
		}
	}
	slots := make(materialSlots, len(order))
	for i, material := range order {
		slots[material] = i
	}
	return slots
}

// obsCell rotates the board half a turn for the second side, so each side sees
// its home rows at the bottom.
func (b *battle) obsCell(p pkg.Point, side int) int {
	if side == 1 {
		p = pkg.Point{X: b.size() - 1 - p.X, Y: b.size() - 1 - p.Y}
	}
	return p.Y*ObsWidth + p.X
}

func encodeSkill(out []float32, s skillDefinition) {
	at := 0
	oneHot := func(width, index int) {
		if index >= 0 {
			out[at+index]++
		}
		at += width
	}
	oneHot(len(obsTimings), slices.Index(obsTimings[:], s.Timing))
	oneHot(len(obsTargets), slices.Index(obsTargets[:], s.Target))
	oneHot(len(obsEffects), slices.Index(obsEffects[:], s.Effect))
	oneHot(len(obsConditions), slices.Index(obsConditions[:], s.Condition))
	out[at] += float32(s.Amount) / 6
	out[at+1] += float32(s.MinRange) / 3
	if s.MaxRange < 0 {
		out[at+3]++
	} else {
		out[at+2] += float32(s.MaxRange) / 3
	}
	out[at+4] += float32(s.Threshold) / 3
	out[at+5] += float32(s.costAmount) / 3
}

func (d CardDefinition) steps() []cardEffect {
	if d.Kind == compositeCard {
		return d.effects
	}
	if effect, ok := spellEffects[d.Kind]; ok {
		return []cardEffect{{Effect: effect, Target: spellTargets[d.Kind], Amount: d.Value}}
	}
	return nil
}

func (b *battle) encodeCard(out []float32, def CardDefinition, cost model.Materials, side int, slots materialSlots, playable bool) {
	out[cardPresent] = 1
	switch def.Kind {
	case unitCard:
		out[cardKindAt] = 1
	case landCard:
		out[cardKindAt+1] = 1
	default:
		out[cardKindAt+2] = 1
	}
	total := 0
	for material, amount := range cost {
		total += amount
		out[cardCostAt+1+slots[material]] += float32(amount) / 3
	}
	out[cardCostAt] = float32(total) / 6
	for _, material := range def.landTypes {
		out[cardLandsAt+slots[material]] = 1
	}
	if b.missingLand(side, def) != nil {
		out[cardMissingLand] = 1
	}
	if b.player(side).Materials().CanPay(cost, b.rules.MaterialPayment) {
		out[cardAffordable] = 1
	}
	if playable {
		out[cardPlayable] = 1
	}
	if def.Kind == unitCard {
		out[cardStatsAt] = float32(def.HP) / 12
		out[cardStatsAt+1] = float32(def.ATK) / 8
		out[cardStatsAt+2] = float32(def.Range) / 3
	}
	for _, raw := range def.skills() {
		if skill, ok := raw.(skillDefinition); ok {
			encodeSkill(out[cardSkillsAt:], skill)
		}
	}
	if def.produces != nil {
		out[cardProducesAt+slots[def.produces]] = 1
		out[cardIncome] = float32(def.Value) / 3
	}
	steps := def.steps()
	for _, step := range steps {
		effect, target := slices.Index(cardStepEffects[:], step.Effect), slices.Index(cardStepTargets[:], step.Target)
		if effect < 0 || target < 0 {
			continue
		}
		amount := float32(step.Amount) / 6
		if step.Effect == movePiece || step.Effect == refreshUnit {
			amount = 1
		}
		out[cardStepsAt+effect*len(cardStepTargets)+target] += amount
	}
	out[cardStepCount] = float32(len(steps)) / 3
	if b.cardNeedsSource(def) {
		out[cardNeedsSource] = 1
	}
}

func (b *battle) encodePiece(out func(channel int, value float32), piece model.Piece, skillReady bool) {
	out(piecePresent, 1)
	out(pieceHP, float32(piece.HP())/12)
	out(pieceMaxHP, float32(piece.MaxHP())/12)
	out(pieceATK, float32(piece.ATK())/8)
	out(pieceBonusATK, float32(piece.ATK()-piece.BaseATK())/4)
	reach := func(offsets []pkg.Point) float32 {
		longest := 0
		for _, offset := range offsets {
			longest = max(longest, abs(offset.X)+abs(offset.Y))
		}
		return float32(longest) / 3
	}
	out(pieceRange, reach(piece.AttackRanges()))
	out(pieceMove, reach(piece.LegalMoves()))
	if piece.UsedActionCost() < piece.MaxActionCost() {
		out(pieceReady, 1)
	}
	if b.isLeader(piece) {
		out(pieceLeader, 1)
	}
	if skillReady {
		out(pieceSkillReady, 1)
	}
	timings := make(map[int]float32)
	for _, raw := range piece.Skills() {
		skill, ok := raw.(skillDefinition)
		if !ok {
			continue
		}
		if i := slices.Index(obsTimings[:], skill.Timing); i >= 0 {
			timings[pieceTimingsAt+i]++
		}
		if i := slices.Index(obsEffects[:], skill.Effect); i >= 0 {
			timings[pieceEffectsAt+i]++
		}
	}
	for channel, value := range timings {
		out(channel, value)
	}
}

func (b *battle) observe(legal []Command, board, global, hand []float32) {
	clear(board)
	clear(global)
	clear(hand)
	side := b.side()
	slots := b.materialSlots(side)
	skillReady := make(map[pkg.Point]bool)
	playable := make(map[int]bool)
	for _, c := range legal {
		switch c.Kind {
		case "skill":
			skillReady[c.Points[0]] = true
		case "play":
			playable[c.Index] = true
		}
	}
	for y := range b.size() {
		for x := range b.size() {
			p := pkg.Point{X: x, Y: y}
			if !b.validPoint(p) {
				continue
			}
			cell := b.obsCell(p, side)
			set := func(channel int, value float32) { board[channel*ObsCells+cell] = value }
			set(boardValid, 1)
			if b.home(p, side) {
				set(boardHome, 1)
			}
			if b.isCastle(p) {
				if p == b.castle(side) {
					set(boardGoal, 1)
				} else {
					set(boardDefend, 1)
				}
			}
			set(boardX, float32(cell%ObsWidth)/(ObsWidth-1))
			set(boardY, float32(cell/ObsWidth)/(ObsWidth-1))
			if tile, ok := b.lands[p]; ok {
				channel := boardEnemyLand
				if tile.Side == side {
					channel = boardOwnLand
				}
				set(channel, 1)
				set(channel+1, float32(tile.Income)/3)
				if tile.Material == b.primary[side] {
					set(boardOwnColor, 1)
				}
				if tile.Material == b.primary[1-side] {
					set(boardEnemyColor, 1)
				}
			}
			if w, ok := b.wall(p); ok {
				channel := boardEnemyWall
				if w.side == side {
					channel = boardOwnWall
				}
				set(channel, float32(w.hp)/wallHP)
			}
			if piece := b.piece(p); piece != nil {
				base := boardPieces
				if b.owner(piece) != side {
					base += pieceFeatures
				}
				b.encodePiece(func(channel int, value float32) { set(base+channel, value) }, piece, skillReady[p])
			}
		}
	}

	global[globalTurn] = float32(b.endedTurns) / turnLimit
	global[globalOwnTurns] = float32(b.ownTurns[side]) / (turnLimit / 2)
	global[globalEnemyTurns] = float32(b.ownTurns[1-side]) / (turnLimit / 2)
	incomeLeft := func(owner int) float32 {
		if limit := b.rules.IncomeTurnLimit; limit > 0 {
			return float32(max(0, limit-b.ownTurns[owner])) / (turnLimit / 2)
		}
		return 1
	}
	if b.rules.IncomeTurnLimit > 0 {
		global[globalIncomeLimited] = 1
	}
	global[globalOwnIncomeLeft] = incomeLeft(side)
	global[globalEnemyIncomeLeft] = incomeLeft(1 - side)
	if b.primary[0] == b.primary[1] {
		global[globalMirror] = 1
	}
	for i, owner := range []int{side, 1 - side} {
		player := b.player(owner)
		at := []struct{ leaderHP, hand, deck, grave, built, landTypes, materials, income, skills int }{
			{globalOwnLeaderHP, globalOwnHand, globalOwnDeck, globalOwnGrave, globalOwnBuilt, globalOwnLandTypes, globalOwnMaterialsAt, globalOwnIncomeAt, globalOwnLeaderSkillsAt},
			{globalEnemyLeaderHP, globalEnemyHand, globalEnemyDeck, globalEnemyGrave, globalEnemyBuilt, globalEnemyLandTypes, globalEnemyMaterialsAt, globalEnemyIncomeAt, globalEnemyLeaderSkillsAt},
		}[i]
		if leader, alive := b.board.GetPiece(b.leaders[owner]); alive {
			global[at.leaderHP] = float32(leader.HP()) / leaderHP
			for _, raw := range leader.Skills() {
				if skill, ok := raw.(skillDefinition); ok {
					encodeSkill(global[at.skills:at.skills+skillFeatures], skill)
				}
			}
		}
		global[at.hand] = float32(len(player.Hand)) / handLimit
		global[at.deck] = float32(len(player.MainDeck)) / 20
		global[at.grave] = float32(len(player.Graveyard)) / 20
		global[at.built] = float32(b.built[owner]) / buildLimit
		global[at.landTypes] = float32(b.countLandTypes(owner)) / 4
		for material, amount := range player.Materials() {
			global[at.materials+slots[material]] = float32(amount) / maxSupply
		}
		for _, tile := range b.lands {
			if tile.Side == owner {
				global[at.income+slots[tile.Material]] += float32(tile.Income) / 3
			}
		}
	}

	player := b.player(side)
	if deck := player.MainDeck; len(deck) > 0 {
		summary := global[globalDeckAt : globalDeckAt+cardFeatures]
		card := make([]float32, cardFeatures)
		for _, instance := range deck {
			clear(card)
			def, _ := b.catalog.of(instance)
			b.encodeCard(card, def, instance.PlayCost(), side, slots, false)
			for i, value := range card {
				summary[i] += value / float32(len(deck))
			}
		}
	}
	for i, instance := range player.Hand {
		if i == ObsHandSlots {
			break
		}
		def, _ := b.catalog.of(instance)
		b.encodeCard(hand[i*cardFeatures:(i+1)*cardFeatures], def, instance.PlayCost(), side, slots, playable[i])
	}
}

func (b *battle) encodeCommand(c Command, out []int32) {
	side := b.side()
	cell := func(p pkg.Point) int32 { return int32(b.obsCell(p, side)) }
	out[0], out[1], out[2], out[3], out[4] = ActionEnd, -1, -1, -1, -1
	switch c.Kind {
	case "play":
		out[0], out[1] = ActionPlay, int32(c.Index)
		switch len(c.Points) {
		case 1:
			out[3] = cell(c.Points[0])
		case 2:
			out[2], out[3] = cell(c.Points[0]), cell(c.Points[1])
		}
	case "move", "attack":
		out[0] = ActionMove
		if c.Kind == "attack" {
			out[0] = ActionAttack
		}
		out[2], out[3] = cell(c.Points[0]), cell(c.Points[1])
	case "skill":
		out[0] = ActionSkill
		out[2], out[3] = cell(c.Points[0]), cell(c.Points[len(c.Points)-1])
		slot := int32(0)
		for _, raw := range b.piece(c.Points[0]).Skills() {
			if skill, ok := skillAt(raw, onActivate); ok {
				if string(skill.ID) == c.Skill {
					out[4] = slot
					break
				}
				slot++
			}
		}
	}
}
