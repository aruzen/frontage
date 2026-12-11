package maingame

import (
	"fmt"
	"math/rand"
	"slices"

	"frontage/pkg"
)

type Mode string

const (
	Story Mode = "story"
	CTF   Mode = "ctf"
)

type Phase string

const (
	BattlePhase   Phase = "battle"
	RewardPhase   Phase = "reward"
	BranchPhase   Phase = "branch"
	MerchantPhase Phase = "merchant"
	WonPhase      Phase = "won"
	LostPhase     Phase = "lost"
	EndedPhase    Phase = "ended"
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
}

type Game struct {
	mode   Mode
	rules  Rules
	seed   int64
	stage  int
	phase  Phase
	battle *battle
	deck   []string
	gold   int
	offers []string
}

func New(mode Mode, seed int64) (*Game, error) {
	return NewWithRules(mode, seed, Rules{IncomeTurnLimit: 0})
}

func NewWithRules(mode Mode, seed int64, rules Rules) (*Game, error) {
	if rules.IncomeTurnLimit < 0 {
		return nil, fmt.Errorf("土地収入の手番上限は0以上にしてください")
	}
	g := &Game{mode: mode, rules: rules, seed: seed, deck: slices.Clone(starterDeck)}
	switch mode {
	case Story:
		if err := g.beginStage(false); err != nil {
			return nil, err
		}
	case CTF:
		g.battle = newBattle(7, flag, [2][]string{starterDeck, starterDeck}, g.stream(0), rules)
		for side, row := range []int{5, 1} {
			for _, column := range []int{0, 6} {
				addBattleUnit(g.battle, side, "guard", pkg.Point{X: column, Y: row})
			}
		}
		g.phase = BattlePhase
		if err := g.battle.startTurn(); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("未対応のモード %q", mode)
	}
	return g, nil
}

func (g *Game) stream(offset int64) *rand.Rand {
	return rand.New(rand.NewSource(g.seed + 7919*int64(g.stage) + offset))
}

func (g *Game) beginStage(prayer bool) error {
	spec := stages[g.stage]
	random := g.stream(0)
	enemies := []string{"guard", "field", "repair"}
	if spec.goal != eliminate {
		enemies = append(enemies, "archer", "bolt")
	}
	b := newBattle(spec.size, spec.goal, [2][]string{g.deck, enemies}, random, g.rules)
	if old := g.battle; old != nil {
		b.setSupply(0, min(carrySupply, old.supply(0)))
		if prayer {
			b.setSupply(0, b.supply(0)+2)
		}
		b.carryTerritory(old)
	}
	x := []int{0, spec.size - 1}[random.Intn(2)]
	addBattleUnit(b, 1, "archer", pkg.Point{X: x, Y: 0})
	if spec.goal != eliminate {
		addBattleUnit(b, 1, "guard", pkg.Point{X: spec.size - 1 - x, Y: 1})
	}
	if err := b.startTurn(); err != nil {
		return err
	}
	g.battle, g.phase, g.offers = b, BattlePhase, nil
	return nil
}

func (b *battle) carryTerritory(old *battle) {
	// Replace the default player-side land with the original home territory.
	delete(b.lands, pkg.Point{X: 0, Y: b.size() - 1})
	offset := b.size() - old.size()
	translate := func(p pkg.Point) pkg.Point {
		return pkg.Point{X: p.X + offset/2, Y: p.Y + offset}
	}
	for p, tile := range old.lands {
		if tile.Side == 0 && old.home(p, 0) {
			b.lands[translate(p)] = tile
		}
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

func (g *Game) makeOffers(offset int64) []string {
	pool := slices.Clone(rewardPool)
	g.stream(offset).Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	return pool[:3]
}

func (g *Game) LegalCommands() []Command {
	commands := make([]Command, 0)
	switch g.phase {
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
			g.phase, g.offers = MerchantPhase, g.makeOffers(2)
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
	if g.mode == CTF {
		if g.battle.winner != ongoing {
			g.phase = EndedPhase
		}
		return
	}
	switch g.battle.winner {
	case 0:
		g.gold++
		g.phase, g.offers = RewardPhase, g.makeOffers(1)
	case 1:
		g.phase = LostPhase
	}
}
