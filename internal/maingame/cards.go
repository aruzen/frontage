package maingame

import (
	"strings"

	"frontage/pkg"
	"frontage/pkg/engine/impl/card"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

const (
	initialSupply = 3
	maxSupply     = 10
	carrySupply   = 5
	buildLimit    = 2
	turnLimit     = 40
	openingHand   = 5
	secondHand    = 1 // extra opening cards for the side that moves second in CTF and duels
	handLimit     = 8
	buildCost     = 1
	wallHP        = 6
	leaderHP      = 12
	bossHP        = 8
	ctfGateRange  = 2
)

type cardAbilities uint8

const canConstruct cardAbilities = 1 << iota

var construction = skillDefinition{
	ID: "build", Name: "建設", Description: "建築家が消え、同じマスに防壁を建てる。",
	Timing: onActivate, Target: selfTarget, Effect: buildWall, Amount: wallHP, Condition: canBuild,
	costMaterial: model.GEO, costAmount: buildCost,
}

type cardKind string

const (
	unitCard      cardKind = "unit"
	landCard      cardKind = "land"
	damageCard    cardKind = "damage"
	healCard      cardKind = "heal"
	teleportCard  cardKind = "teleport"
	refreshCard   cardKind = "refresh"
	drawSpell     cardKind = "draw"
	compositeCard cardKind = "composite"
)

type CardDefinition struct {
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	Kind  cardKind `json:"kind"`
	HP    int      `json:"hp,omitempty"`
	ATK   int      `json:"attack,omitempty"`
	Range int      `json:"range,omitempty"`
	Value int      `json:"value,omitempty"`

	materialCost model.Materials
	landTypes    []model.Material
	produces     model.Material
	abilities    cardAbilities
	unitSkills   []skillDefinition
	effects      []cardEffect
}

var materialLands = []struct {
	material model.Material
	name     string
}{
	{model.AETHER, "暁光の庭"},
	{model.PYRO, "火山帯"},
	{model.HYDRO, "水源地"},
	{model.AERO, "風の高原"},
	{model.NATURO, "原生林"},
	{model.GEO, "岩石台地"},
	{model.BLOOD, "緋色の湿原"},
	{model.PALEO, "古代遺跡"},
	{model.MELO, "未来観測所"},
	{model.ALLEGRO, "誓約の砦"},
	{model.FAITH, "聖域"},
	{model.PRIMA, "プリマの泉"},
}

func landKey(material model.Material) string {
	return "land_" + strings.ToLower(material.Name())
}

var cardDefinitions = makeCardDefinitions()

func makeCardDefinitions() map[string]CardDefinition {
	definitions := map[string]CardDefinition{
		"ember_treant": {Key: "ember_treant", Name: "焔樹の番人", Kind: unitCard, HP: 5, ATK: 3, Range: 1,
			materialCost: model.Materials{model.PYRO: 1, model.NATURO: 1}, landTypes: []model.Material{model.PYRO, model.NATURO}},
		"mist_gate": {Key: "mist_gate", Name: "霧渡り", Kind: teleportCard,
			materialCost: model.Materials{model.HYDRO: 1, model.AERO: 1}, landTypes: []model.Material{model.HYDRO, model.AERO}},
		"sanctuary_golem": {Key: "sanctuary_golem", Name: "聖岩の巨兵", Kind: unitCard, HP: 7, ATK: 3, Range: 1,
			materialCost: model.Materials{model.GEO: 1, model.FAITH: 1}, landTypes: []model.Material{model.GEO, model.FAITH}},
		"blood_oath": {Key: "blood_oath", Name: "血盟の一撃", Kind: damageCard, Value: 5,
			materialCost: model.Materials{model.BLOOD: 1, model.ALLEGRO: 1}, landTypes: []model.Material{model.BLOOD, model.ALLEGRO}},
		"time_mender": {Key: "time_mender", Name: "時の修復", Kind: healCard, Value: 5,
			materialCost: model.Materials{model.PALEO: 1, model.MELO: 1}, landTypes: []model.Material{model.PALEO, model.MELO}},
		"prima_beacon": {Key: "prima_beacon", Name: "原光の標", Kind: damageCard, Value: 4,
			materialCost: model.Materials{model.PRIMA: 1, model.AETHER: 1}, landTypes: []model.Material{model.PRIMA, model.AETHER}},
		"triune_guard": {Key: "triune_guard", Name: "三領の守護者", Kind: unitCard, HP: 7, ATK: 4, Range: 1,
			materialCost: model.Materials{model.AETHER: 1, model.PYRO: 1, model.NATURO: 1}, landTypes: []model.Material{model.AETHER, model.PYRO, model.NATURO}},
	}
	for _, site := range materialLands {
		key := landKey(site.material)
		definitions[key] = CardDefinition{Key: key, Name: site.name, Kind: landCard, Value: 1, produces: site.material}
	}
	for material, cards := range factionCards {
		for _, entry := range cards {
			def := entry.CardDefinition
			def.materialCost = model.Materials{material: entry.price}
			definitions[def.Key] = def
		}
	}
	return definitions
}

var terrainCards = []string{"ember_treant", "mist_gate", "sanctuary_golem", "blood_oath", "time_mender", "prima_beacon", "triune_guard"}

func (d CardDefinition) skills() []model.Skill {
	var skills []model.Skill
	for _, skill := range d.unitSkills {
		skills = append(skills, skill)
	}
	if d.abilities&canConstruct != 0 {
		skills = append(skills, construction)
	}
	return skills
}

// cardCatalog holds the cards generated for one battle. Lookups fall back to
// the implemented cards, so a nil catalog resolves only implemented cards.
type cardCatalog map[string]CardDefinition

func (c cardCatalog) find(key string) (CardDefinition, bool) {
	if def, ok := c[key]; ok {
		return def, true
	}
	def, ok := cardDefinitions[key]
	return def, ok
}

func (c cardCatalog) of(instance pkg.Localized) (CardDefinition, bool) {
	return c.find(string(instance.LocalizeTag()))
}

func (c cardCatalog) isUnit(instance model.Card) bool {
	def, _ := c.of(instance)
	return def.Kind == unitCard
}

func newCard(def CardDefinition) model.Card {
	base := model.NewBaseCard(pkg.LocalizeTag(def.Key), def.materialCost)
	if def.Kind != unitCard {
		return base
	}
	return card.NewBasePiece(base, def.HP, 0, def.ATK, offsets(1), offsets(def.Range), def.skills()...)
}

func makeCard(key string) model.Card { return newCard(cardDefinitions[key]) }

func addBattleUnit(b *battle, side int, key string, point pkg.Point) {
	def, _ := b.catalog.find(key)
	piece := model.NewBasePiece(uuid.New(), b.player(side), point, def.HP, 0, def.ATK, offsets(1), offsets(def.Range), def.skills()...)
	piece.SetLocalizeTag(pkg.LocalizeTag(key))
	b.board.SetPiece(point, piece)
}

func offsets(distance int) []pkg.Point {
	var result []pkg.Point
	for y := -distance; y <= distance; y++ {
		for x := -distance; x <= distance; x++ {
			d := abs(x) + abs(y)
			if d > 0 && d <= distance {
				result = append(result, pkg.Point{X: x, Y: y})
			}
		}
	}
	return result
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
