package maingame

import (
	"frontage/pkg"
	"frontage/pkg/engine/impl/card"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

const (
	initialSupply = 3
	maxSupply     = 10
	carrySupply   = 5
	incomeTurns   = 4
	buildLimit    = 2
	turnLimit     = 40
	openingHand   = 5
	handLimit     = 8
	buildCost     = 1
	wallHP        = 6
	leaderHP      = 12
	bossHP        = 8
	ctfGateRange  = 2
)

type cardKind string

const (
	unitCard     cardKind = "unit"
	landCard     cardKind = "land"
	damageCard   cardKind = "damage"
	healCard     cardKind = "heal"
	teleportCard cardKind = "teleport"
)

type CardDefinition struct {
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	Kind  cardKind `json:"kind"`
	Cost  int      `json:"cost"`
	HP    int      `json:"hp,omitempty"`
	ATK   int      `json:"attack,omitempty"`
	Range int      `json:"range,omitempty"`
	Value int      `json:"value,omitempty"`
}

var cardDefinitions = map[string]CardDefinition{
	"field":     {Key: "field", Name: "耕作地", Kind: landCard, Value: 1},
	"quarry":    {Key: "quarry", Name: "採石場", Kind: landCard, Cost: 1, Value: 2},
	"guard":     {Key: "guard", Name: "衛兵", Kind: unitCard, Cost: 1, HP: 4, ATK: 2, Range: 1},
	"archer":    {Key: "archer", Name: "射手", Kind: unitCard, Cost: 2, HP: 3, ATK: 2, Range: 2},
	"architect": {Key: "architect", Name: "建築家", Kind: unitCard, Cost: 2, HP: 3, ATK: 1, Range: 1},
	"knight":    {Key: "knight", Name: "騎士", Kind: unitCard, Cost: 3, HP: 6, ATK: 3, Range: 1},
	"bolt":      {Key: "bolt", Name: "雷撃", Kind: damageCard, Cost: 2, Value: 3},
	"meteor":    {Key: "meteor", Name: "流星", Kind: damageCard, Cost: 3, Value: 5},
	"repair":    {Key: "repair", Name: "修復", Kind: healCard, Cost: 1, Value: 3},
	"gate":      {Key: "gate", Name: "転移門", Kind: teleportCard, Cost: 1},
}

var starterDeck = []string{"field", "field", "guard", "guard", "archer", "archer", "architect", "architect", "bolt", "bolt", "repair", "gate"}
var rewardPool = []string{"quarry", "knight", "meteor", "archer", "architect", "repair", "gate"}

type constructionSkill struct{}

func (constructionSkill) Tag() model.SkillTag { return "build" }

func makeCard(key string) model.Card {
	def := cardDefinitions[key]
	base := model.NewBaseCard(pkg.LocalizeTag(key), model.Materials{model.AETHER: def.Cost})
	if def.Kind != unitCard {
		return base
	}
	var skills []model.Skill
	if key == "architect" {
		skills = []model.Skill{constructionSkill{}}
	}
	return card.NewBasePiece(base, def.HP, 0, def.ATK, offsets(1), offsets(def.Range), skills...)
}

func addBattleUnit(b *battle, side int, key string, point pkg.Point) {
	def := cardDefinitions[key]
	var skills []model.Skill
	if key == "architect" {
		skills = []model.Skill{constructionSkill{}}
	}
	piece := model.NewBasePiece(uuid.New(), b.player(side), point, def.HP, 0, def.ATK, offsets(1), offsets(def.Range), skills...)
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
