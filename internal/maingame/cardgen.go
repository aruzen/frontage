package maingame

import (
	"fmt"
	"math"
	"math/rand"
	"slices"

	"frontage/pkg/engine/model"
)

// CardGeneration configures seeded training decks. Generated cards carry
// opaque keys and exist only in the battle that dealt them, so a policy has to
// judge them by their stats, costs, and effects rather than by name.
type CardGeneration struct {
	// DeckSize is the number of cards in each deck. Zero uses the starter deck size.
	DeckSize int
	// ImplementedShare is the share of non-land slots filled with implemented cards of the deck's colors.
	ImplementedShare float64
	// OffCurveShare is the share of generated cards priced one or two away from the cost curve.
	OffCurveShare float64
	// UnstableDeckShare is the share of decks whose lands and card colors are drawn independently.
	UnstableDeckShare float64
}

// DefaultCardGeneration mixes in implemented cards to keep play grounded, and
// includes mispriced cards and unstable decks so a policy learns to tell them apart.
func DefaultCardGeneration() CardGeneration {
	return CardGeneration{ImplementedShare: 0.4, OffCurveShare: 0.3, UnstableDeckShare: 0.1}
}

const minGeneratedDeck, maxGeneratedDeck = 8, 40

func (c CardGeneration) validate() error {
	if c.DeckSize != 0 && (c.DeckSize < minGeneratedDeck || c.DeckSize > maxGeneratedDeck) {
		return fmt.Errorf("生成デッキは%d〜%d枚にしてください", minGeneratedDeck, maxGeneratedDeck)
	}
	for _, share := range []float64{c.ImplementedShare, c.OffCurveShare, c.UnstableDeckShare} {
		if !(share >= 0 && share <= 1) {
			return fmt.Errorf("生成カードの比率は0から1の範囲で指定してください")
		}
	}
	return nil
}

// The cost curve estimates a card's fair total material cost. The unit weights
// are a least-squares fit to the implemented faction units (largest error 0.51).
// The spell weights follow the implemented price tiers.
const (
	unitCostBase     = -1.63
	unitCostPerHP    = 0.37
	unitCostPerATK   = 0.64
	unitCostPerRange = 0.97 // per square of range beyond adjacent
	builderCost      = 1.5
	requiredLandCost = -0.25 // per required land type
	extraEffectCost  = 0.6   // per composite effect after the first
	maxGeneratedCost = 6
)

var spellEffects = map[cardKind]skillEffect{
	damageCard: dealDamage, healCard: healPiece, teleportCard: movePiece, refreshCard: refreshUnit, drawSpell: drawCards,
}

func curveCost(def CardDefinition) float64 {
	cost := requiredLandCost * float64(len(def.landTypes))
	switch def.Kind {
	case unitCard:
		cost += unitCostBase + unitCostPerHP*float64(def.HP) + unitCostPerATK*float64(def.ATK) +
			unitCostPerRange*float64(def.Range-1)
		if def.abilities&canConstruct != 0 {
			cost += builderCost
		}
	case compositeCard:
		for _, step := range def.effects {
			cost += effectCost(step.Effect, step.Amount)
		}
		cost += extraEffectCost * float64(max(0, len(def.effects)-1))
	default:
		cost += effectCost(spellEffects[def.Kind], def.Value)
	}
	return cost
}

func effectCost(effect skillEffect, amount int) float64 {
	value := float64(amount)
	switch effect {
	case dealDamage:
		return (value - 0.5) / 1.5
	case healPiece:
		return (value - 1) / 2
	case increaseATK:
		return 1.25 * value
	case drawCards:
		return value / 2
	case movePiece, refreshUnit:
		return 1
	}
	return 0
}

const (
	maxGeneratedHP     = 12
	maxGeneratedATK    = 8
	maxGeneratedDamage = 8
	maxGeneratedHeal   = 8
	maxGeneratedDraw   = 3
	splashChance       = 0.35 // a deck adds a second color
	dualChance         = 0.15 // a card in a two-color deck costs both colors
	terrainChance      = 0.5  // a two-color card also requires both lands
	builderChance      = 0.05
	zeroAttackChance   = 0.05
)

var (
	costWeights    = []int{5, 25, 25, 22, 12, 7, 4} // by target cost 0..maxGeneratedCost
	rangeWeights   = []int{0, 6, 3, 1}              // by range 0..3
	generatedKinds = []cardKind{unitCard, damageCard, healCard, compositeCard, teleportCard, refreshCard, drawSpell}
	kindWeights    = []int{50, 13, 10, 12, 5, 5, 5}
	kindNames      = map[cardKind]string{
		unitCard: "ユニット", damageCard: "攻撃魔法", healCard: "回復魔法", compositeCard: "複合魔法",
		teleportCard: "転移魔法", refreshCard: "再起魔法", drawSpell: "ドロー魔法",
	}
)

type effectOption struct {
	effect   skillEffect
	target   cardEffectTarget
	min, max int
}

// The first effect sets the card's target, so every follow-up accepts the same target.
var leadEffects = []effectOption{
	{dealDamage, selectedEnemy, 1, 6},
	{healPiece, selectedAllyPiece, 1, 6},
	{increaseATK, selectedAllyUnit, 1, 3},
	{refreshUnit, selectedAllyUnit, 0, 0},
	{movePiece, destination, 0, 0},
}

func followUpEffects(lead cardEffectTarget) []effectOption {
	options := []effectOption{{drawCards, castingPlayer, 1, 2}, {healPiece, ownCore, 1, 4}}
	switch lead {
	case selectedAllyPiece, selectedAllyUnit:
		options = append(options, effectOption{healPiece, selectedAllyUnit, 1, 4},
			effectOption{increaseATK, selectedAllyUnit, 1, 2}, effectOption{refreshUnit, selectedAllyUnit, 0, 0})
	case destination:
		options = append(options, effectOption{healPiece, castingUnit, 1, 4}, effectOption{increaseATK, castingUnit, 1, 2})
	}
	return options
}

type cardGenerator struct {
	random  *rand.Rand
	config  CardGeneration
	catalog cardCatalog
}

// generateDecks deals one deck per side for the given leader colors and returns the generated cards they use.
func generateDecks(random *rand.Rand, config CardGeneration, colors [2]model.Material) ([2][]string, cardCatalog) {
	g := cardGenerator{random: random, config: config, catalog: make(cardCatalog)}
	var decks [2][]string
	for side, color := range colors {
		decks[side] = g.deck(color)
	}
	return decks, g.catalog
}

func (g *cardGenerator) deck(primary model.Material) []string {
	size := g.config.DeckSize
	if size == 0 {
		size = len(startingDeck(primary))
	}
	all := model.EnumerateMaterial()
	var deck []string
	var palette func() []model.Material
	if g.random.Float64() < g.config.UnstableDeckShare {
		// Lands and card colors ignore each other, so many hands cannot be cast.
		for range g.random.Intn(3) {
			deck = append(deck, landKey(all[g.random.Intn(len(all))]))
		}
		palette = func() []model.Material { return []model.Material{all[g.random.Intn(len(all))]} }
	} else {
		colors := []model.Material{primary}
		if g.random.Float64() < splashChance {
			others := slices.DeleteFunc(model.EnumerateMaterial(), func(m model.Material) bool { return m == primary })
			colors = append(colors, others[g.random.Intn(len(others))])
		}
		lands := 1 + g.random.Intn(3)
		if len(colors) == 2 {
			lands = max(lands, 2)
		}
		for i := range lands {
			deck = append(deck, landKey(colors[i%len(colors)]))
		}
		palette = func() []model.Material { return g.cardColors(colors) }
	}
	slots := size - len(deck)
	minUnits, units := slots/3, 0
	for left := slots; left > 0; left-- {
		colors := palette()
		var key string
		switch {
		case left <= minUnits-units:
			key = g.card(unitCard, colors)
		case g.random.Float64() < g.config.ImplementedShare:
			set := factionCards[colors[g.random.Intn(len(colors))]]
			key = set[g.random.Intn(len(set))].Key
		default:
			key = g.card(generatedKinds[g.weighted(kindWeights)], colors)
		}
		if def, _ := g.catalog.find(key); def.Kind == unitCard {
			units++
		}
		deck = append(deck, key)
	}
	return deck
}

func (g *cardGenerator) cardColors(deck []model.Material) []model.Material {
	if len(deck) == 1 {
		return deck
	}
	switch roll := g.random.Float64(); {
	case roll < dualChance:
		return deck
	case roll < dualChance+(1-dualChance)/4:
		return deck[1:]
	default:
		return deck[:1]
	}
}

func (g *cardGenerator) card(kind cardKind, colors []model.Material) string {
	def := CardDefinition{Kind: kind}
	if len(colors) > 1 && g.random.Float64() < terrainChance {
		def.landTypes = slices.Clone(colors)
	}
	budget := float64(g.weighted(costWeights)) - requiredLandCost*float64(len(def.landTypes))
	switch kind {
	case unitCard:
		g.unit(&def, budget)
	case damageCard:
		def.Value = clampRound(1.5*budget+0.5, 1, maxGeneratedDamage)
	case healCard:
		def.Value = clampRound(2*budget+1, 1, maxGeneratedHeal)
	case drawSpell:
		def.Value = clampRound(2*budget, 1, maxGeneratedDraw)
	case compositeCard:
		def.effects = g.composite()
	}
	def.materialCost = splitCost(g.price(curveCost(def)), colors)
	id := len(g.catalog) + 1
	def.Key = fmt.Sprintf("gen_%03d", id)
	def.Name = fmt.Sprintf("試作%s%03d", kindNames[kind], id)
	g.catalog[def.Key] = def
	return def.Key
}

// unit spends the budget on range, attack, and then health. It shortens the
// range when the budget cannot pay for it.
func (g *cardGenerator) unit(def *CardDefinition, budget float64) {
	if g.random.Float64() < builderChance {
		def.abilities |= canConstruct
		budget -= builderCost
	}
	minATK := 1
	if g.random.Float64() < zeroAttackChance {
		minATK = 0
	}
	for def.Range = g.weighted(rangeWeights); ; def.Range-- {
		spare := budget - unitCostBase - unitCostPerRange*float64(def.Range-1)
		// Attack values whose leftover budget rounds to 1..maxGeneratedHP health.
		low := max(minATK, int(math.Ceil((spare-unitCostPerHP*(maxGeneratedHP+0.49))/unitCostPerATK)))
		high := min(maxGeneratedATK, int(math.Floor((spare-unitCostPerHP*0.5)/unitCostPerATK)))
		if low <= high || def.Range == 1 {
			def.ATK = max(0, high)
			if low <= high {
				def.ATK = low + g.random.Intn(high-low+1)
			}
			def.HP = clampRound((spare-unitCostPerATK*float64(def.ATK))/unitCostPerHP, 1, maxGeneratedHP)
			return
		}
	}
}

func (g *cardGenerator) composite() []cardEffect {
	lead := leadEffects[g.random.Intn(len(leadEffects))]
	steps := []cardEffect{g.roll(lead)}
	options := followUpEffects(lead.target)
	g.random.Shuffle(len(options), func(i, j int) { options[i], options[j] = options[j], options[i] })
	want := 2
	if g.random.Float64() < 0.3 {
		want = 3
	}
	for _, option := range options {
		if len(steps) == want {
			break
		}
		if !slices.ContainsFunc(steps, func(step cardEffect) bool { return step.Effect == option.effect }) {
			steps = append(steps, g.roll(option))
		}
	}
	// Lower the largest amount until the card fits within the cost range.
	for curveCost(CardDefinition{Kind: compositeCard, effects: steps}) > maxGeneratedCost+0.4 {
		largest := 0
		for i, step := range steps {
			if step.Amount > steps[largest].Amount {
				largest = i
			}
		}
		if steps[largest].Amount <= 1 {
			break
		}
		steps[largest].Amount--
	}
	return steps
}

func (g *cardGenerator) roll(option effectOption) cardEffect {
	return cardEffect{Effect: option.effect, Target: option.target, Amount: option.min + g.random.Intn(option.max-option.min+1)}
}

// price rounds the fair cost, then shifts an off-curve share by one or two.
func (g *cardGenerator) price(fair float64) int {
	cost := clampRound(fair, 0, maxGeneratedCost)
	if g.random.Float64() >= g.config.OffCurveShare {
		return cost
	}
	shift := 1 + g.random.Intn(2)
	if g.random.Intn(2) == 0 {
		shift = -shift
	}
	if cost+shift < 0 || cost+shift > maxGeneratedCost {
		shift = -shift
	}
	return cost + shift
}

func (g *cardGenerator) weighted(weights []int) int {
	total := 0
	for _, weight := range weights {
		total += weight
	}
	roll := g.random.Intn(total)
	for i, weight := range weights {
		if roll < weight {
			return i
		}
		roll -= weight
	}
	return len(weights) - 1
}

func clampRound(value float64, low, high int) int {
	return min(max(int(math.Round(value)), low), high)
}

func splitCost(cost int, colors []model.Material) model.Materials {
	if cost == 0 {
		return nil
	}
	materials := make(model.Materials, len(colors))
	for i := range cost {
		materials[colors[i%len(colors)]]++
	}
	return materials
}
