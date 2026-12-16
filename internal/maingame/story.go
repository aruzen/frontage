package maingame

import (
	"fmt"
	"math/rand"
	"slices"

	"frontage/pkg"
	"frontage/pkg/engine/model"
)

type Mode string

const (
	Story Mode = "story"
	CTF   Mode = "ctf"
	Duel  Mode = "duel"
	Siege Mode = "siege"
)

type Phase string

const (
	LeaderSelectPhase Phase = "leader_select"
	BattlePhase       Phase = "battle"
	RewardPhase       Phase = "reward"
	BranchPhase       Phase = "branch"
	MerchantPhase     Phase = "merchant"
	WonPhase          Phase = "won"
	LostPhase         Phase = "lost"
	EndedPhase        Phase = "ended"
)

type stage struct {
	size int
	goal objective
}

var stages = [...]stage{{3, eliminate}, {5, siege}, {7, boss}}

// Rules configures a new game. The zero value uses the default rules.
type Rules struct {
	// IncomeTurnLimit counts each player's own turns per battle. Zero is unlimited.
	IncomeTurnLimit int
	MaterialPayment model.MaterialPaymentRules
	// CardGeneration deals both CTF decks from seeded training cards. Nil uses the starter decks.
	CardGeneration *CardGeneration
}

type Game struct {
	mode           Mode
	rules          Rules
	seed           int64
	stage          int
	phase          Phase
	battle         *battle
	leaders        [2]leaderDefinition
	selectSide     int
	deck           []string
	gold           int
	offers         []string
	submittedDecks [2][]string
	online         bool
}

func New(mode Mode, seed int64) (*Game, error) {
	return NewWithRules(mode, seed, Rules{IncomeTurnLimit: 0})
}

func NewWithRules(mode Mode, seed int64, rules Rules) (*Game, error) {
	if rules.IncomeTurnLimit < 0 {
		return nil, fmt.Errorf("土地収入の手番上限は0以上にしてください")
	}
	if config := rules.CardGeneration; config != nil {
		if mode == Story {
			return nil, fmt.Errorf("生成カードは対戦モードでのみ使用できます")
		}
		if err := config.validate(); err != nil {
			return nil, err
		}
		copied := *config
		rules.CardGeneration = &copied
	}
	switch mode {
	case Story, CTF, Duel, Siege:
		return &Game{mode: mode, rules: rules, seed: seed, phase: LeaderSelectPhase}, nil
	default:
		return nil, fmt.Errorf("未対応のモード %q", mode)
	}
}

func (g *Game) chooseLeader(index int) error {
	g.leaders[g.selectSide] = leaderDefinitions[index]
	if g.mode == Story {
		g.deck = startingDeck(g.leaders[0].material)
		return g.beginStage(false)
	}
	if g.selectSide == 0 {
		g.selectSide = 1
		return nil
	}
	colors := [2]model.Material{g.leaders[0].material, g.leaders[1].material}
	decks := [2][]string{startingDeck(colors[0]), startingDeck(colors[1])}
	if g.submittedDecks[0] != nil {
		decks = g.submittedDecks
	}
	var catalog cardCatalog
	if config := g.rules.CardGeneration; config != nil {
		decks, catalog = generateDecks(g.stream(3), *config, colors)
	}
	size, goal := 7, flag
	switch g.mode {
	case Duel:
		goal = duel
	case Siege:
		size, goal = 5, assault
	}
	g.battle = newBattle(size, goal, decks, g.stream(0), g.rules, g.leaders, catalog)
	g.battle.castleOnly = g.mode == CTF && g.online
	g.submittedDecks = [2][]string{}
	for side, row := range []int{size - 2, 1} {
		for _, column := range []int{0, size - 1} {
			addBattleUnit(g.battle, side, factionCards[g.leaders[side].material][0].Key, pkg.Point{X: column, Y: row})
		}
	}
	g.phase = BattlePhase
	return g.battle.startTurn()
}

func (g *Game) stream(offset int64) *rand.Rand {
	return rand.New(rand.NewSource(g.seed + 7919*int64(g.stage) + offset))
}

func (g *Game) beginStage(prayer bool) error {
	spec := stages[g.stage]
	random := g.stream(0)
	enemies := []string{"aether_warden", landKey(model.AETHER), "aether_haven"}
	if spec.goal != eliminate {
		enemies = append(enemies, "aether_archon", "aether_radiance")
	}
	b := newBattle(spec.size, spec.goal, [2][]string{g.deck, enemies}, random, g.rules, g.leaders, nil)
	if old := g.battle; old != nil {
		carry := old.player(0).Materials()
		for material, amount := range carry {
			carry[material] = min(carrySupply, amount)
		}
		if prayer {
			carry[b.primary[0]] += 2
		}
		b.player(0).SetMaterials(carry)
		b.carryTerritory(old)
	}
	x := []int{0, spec.size - 1}[random.Intn(2)]
	addBattleUnit(b, 1, "aether_archon", pkg.Point{X: x, Y: 0})
	if spec.goal != eliminate {
		addBattleUnit(b, 1, "aether_warden", pkg.Point{X: spec.size - 1 - x, Y: 1})
	}
	if err := b.startTurn(); err != nil {
		return err
	}
	g.battle, g.phase, g.offers = b, BattlePhase, nil
	return nil
}

func (b *battle) carryTerritory(old *battle) {
	// Replace the default player-side land with the original home territory.
	delete(b.lands, b.leaderStart(0))
	offset := b.size() - old.size()
	translate := func(p pkg.Point) pkg.Point {
		return pkg.Point{X: p.X + offset/2, Y: p.Y + offset}
	}
	for p, tile := range old.lands {
		if tile.Side == 0 && old.home(p, 0) {
			b.lands[translate(p)] = tile
		}
	}
	if leader, alive := old.board.GetPiece(old.leaders[0]); alive {
		nextLeader, _ := b.board.GetPiece(b.leaders[0])
		b.board.SetPiece(translate(leader.Position()), nextLeader)
	}
	for y := range old.size() {
		for x := range old.size() {
			p := pkg.Point{X: x, Y: y}
			if w, ok := old.wall(p); ok && w.side == 0 && old.home(p, 0) {
				b.board.SetStructure(translate(p), w)
			}
		}
	}
}

func (g *Game) makeOffers(phase Phase) []string {
	cards := factionCards[g.leaders[0].material]
	pool := make([]string, 0, len(cards))
	for _, card := range cards {
		pool = append(pool, card.Key)
	}
	offset := int64(1)
	if phase == MerchantPhase {
		offset = 2
	}
	random := g.stream(offset)
	random.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	if phase == MerchantPhase {
		offers := pool
		for _, site := range materialLands {
			offers = append(offers, landKey(site.material))
		}
		return append(offers, terrainCards...)
	}
	available := make(map[model.Material]bool)
	for _, key := range g.deck {
		if material := cardDefinitions[key].produces; material != nil {
			available[material] = true
		}
	}
	for point, tile := range g.battle.lands {
		if tile.Side == 0 && g.battle.home(point, 0) {
			available[tile.Material] = true
		}
	}
	offers := pool[:2:2]
	var compatible []string
	for _, key := range terrainCards {
		if !slices.ContainsFunc(cardDefinitions[key].landTypes, func(material model.Material) bool {
			return !available[material]
		}) {
			compatible = append(compatible, key)
		}
	}
	if len(compatible) > 0 {
		offers = append(offers, compatible[random.Intn(len(compatible))])
	}
	var newLands []string
	for _, material := range model.EnumerateMaterial() {
		if !available[material] {
			newLands = append(newLands, landKey(material))
		}
	}
	if len(newLands) > 0 {
		offers = append(offers, newLands[random.Intn(len(newLands))])
	}
	return offers
}

func (g *Game) LegalCommands() []Command {
	commands := make([]Command, 0)
	switch g.phase {
	case LeaderSelectPhase:
		for i := range leaderDefinitions {
			commands = append(commands, Command{Kind: "leader", Index: i})
		}
	case BattlePhase:
		return g.battle.legal()
	case RewardPhase:
		for i := range g.offers {
			commands = append(commands, Command{Kind: "reward", Index: i})
		}
		commands = append(commands, Command{Kind: "skip"})
	case BranchPhase:
		commands = append(commands, Command{Kind: "merchant"}, Command{Kind: "pray"})
	case MerchantPhase:
		if g.gold > 0 {
			for i := range g.offers {
				commands = append(commands, Command{Kind: "buy", Index: i})
			}
			for i := range g.deck {
				commands = append(commands, Command{Kind: "remove", Index: i})
			}
		}
		commands = append(commands, Command{Kind: "leave"})
	}
	return commands
}

// Apply commits the player's action and any NPC response together.
func (g *Game) Apply(command Command) error {
	next := *g
	next.deck = slices.Clone(g.deck)
	if err := next.apply(command); err != nil {
		return err
	}
	*g = next
	return nil
}

func (g *Game) apply(command Command) error {
	if g.phase == BattlePhase {
		next, err := g.battle.trial(command)
		if err != nil {
			return err
		}
		g.battle = next
		if err := g.playNPC(); err != nil {
			return err
		}
		g.finishBattle()
		return nil
	}
	if !slices.ContainsFunc(g.LegalCommands(), func(c Command) bool {
		return c.Kind == command.Kind && c.Index == command.Index && len(command.Points) == 0
	}) {
		return fmt.Errorf("現在の段階ではその操作はできません")
	}
	switch g.phase {
	case LeaderSelectPhase:
		return g.chooseLeader(command.Index)
	case RewardPhase:
		if command.Kind == "reward" {
			g.deck = append(g.deck, g.offers[command.Index])
		}
		g.offers = nil
		g.phase = BranchPhase
		if g.stage == len(stages)-1 {
			g.phase = WonPhase
		}
	case BranchPhase:
		if command.Kind == "merchant" {
			g.phase, g.offers = MerchantPhase, g.makeOffers(MerchantPhase)
			return nil
		}
		g.stage++
		return g.beginStage(true)
	case MerchantPhase:
		switch command.Kind {
		case "buy":
			g.deck = append(g.deck, g.offers[command.Index])
		case "remove":
			g.deck = slices.Delete(g.deck, command.Index, command.Index+1)
		}
		if command.Kind != "leave" {
			g.gold--
		}
		g.stage++
		return g.beginStage(false)
	}
	return nil
}

func (g *Game) finishBattle() {
	if g.mode != Story {
		if g.battle.winner != ongoing {
			g.phase = EndedPhase
		}
		return
	}
	switch g.battle.winner {
	case 0:
		g.gold++
		g.phase, g.offers = RewardPhase, g.makeOffers(RewardPhase)
	case 1:
		g.phase = LostPhase
	}
}
