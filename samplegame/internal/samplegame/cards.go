package samplegame

import (
	"frontage/pkg"
	"frontage/pkg/engine/impl/card"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

type Effect string

const (
	Summon    Effect = "summon"
	Damage    Effect = "damage"
	Heal      Effect = "heal"
	Buff      Effect = "buff"
	Storm     Effect = "storm"
	Draw      Effect = "draw"
	Drain     Effect = "drain"
	Haste     Effect = "haste"
	Freeze    Effect = "freeze"
	Blink     Effect = "blink"
	Poison    Effect = "poison"
	Shield    Effect = "shield"
	Weaken    Effect = "weaken"
	Chain     Effect = "chain"
	Recall    Effect = "recall"
	Sacrifice Effect = "sacrifice"
	Blizzard  Effect = "blizzard"
	Renewal   Effect = "renewal"
	Recharge  Effect = "recharge"
)

const CopiesPerCard = 2

type Definition struct {
	Key, Name, Description string
	Effect                 Effect
	Cost, Targets          int
	HP, ATK, Range         int
	Icon                   string
	MoveRange              int // Zero uses the normal movement range of one.
	OnSummon               Effect
	SummonValue            int
	Skills                 []model.Skill
}

func (d Definition) Movement() int { return max(1, d.MoveRange) }

var definitions = []Definition{
	{Key: "soldier", Name: "前衛兵", Description: "HP4/攻撃2。自陣の空きマスに召喚", Effect: Summon, Cost: 1, Targets: 1, HP: 4, ATK: 2, Range: 1, Icon: "S"},
	{Key: "archer", Name: "森の射手", Description: "HP3/攻撃2/射程2。自陣の空きマスに召喚", Effect: Summon, Cost: 2, Targets: 1, HP: 3, ATK: 2, Range: 2, Icon: "A"},
	{Key: "guardian", Name: "石の守護者", Description: "HP7/攻撃2。自陣の空きマスに召喚", Effect: Summon, Cost: 3, Targets: 1, HP: 7, ATK: 2, Range: 1, Icon: "G"},
	{Key: "fireball", Name: "火球", Description: "敵1体（コア・建物可）に4ダメージ", Effect: Damage, Cost: 2, Targets: 1},
	{Key: "heal", Name: "癒やしの泉", Description: "味方1体（コア・建物可）を4回復。初期HPが上限", Effect: Heal, Cost: 1, Targets: 1},
	{Key: "rally", Name: "鼓舞", Description: "味方ユニット1体の攻撃力を2上げる", Effect: Buff, Cost: 1, Targets: 1},
	{Key: "storm", Name: "火炎嵐", Description: "敵全体（コア・建物を含む）に2ダメージ。対象指定なし", Effect: Storm, Cost: 4},
	{Key: "insight", Name: "叡智", Description: "カードを2枚引く（手札上限8）。対象指定なし", Effect: Draw, Cost: 1},
	{Key: "drain", Name: "吸魂", Description: "敵1体（コア・建物可）に3ダメージ、自分のコアを3回復", Effect: Drain, Cost: 3, Targets: 1},
	{Key: "haste", Name: "疾風", Description: "味方ユニット1体を再行動可能にし、凍結も解除", Effect: Haste, Cost: 1, Targets: 1},
	{Key: "freeze", Name: "氷結", Description: "敵ユニット1体を次の手番に行動不能にする", Effect: Freeze, Cost: 1, Targets: 1},
	{Key: "blink", Name: "転移", Description: "味方ユニットを空きマスへ転移。対象: 移動元 移動先", Effect: Blink, Cost: 1, Targets: 2},
	{Key: "scout", Name: "風走りの斥候", Description: "HP2/攻撃1。距離2以内の空きマスへ移動できる（途中の駒は飛び越える）", Effect: Summon, Cost: 1, Targets: 1, HP: 2, ATK: 1, Range: 1, MoveRange: 2, Icon: "R"},
	{Key: "cleric", Name: "暁の司祭", Description: "HP4/攻撃1。召喚時に自分のコアを3回復", Effect: Summon, Cost: 3, Targets: 1, HP: 4, ATK: 1, Range: 1, OnSummon: Heal, SummonValue: 3, Icon: "P"},
	{Key: "sage", Name: "星読みの賢者", Description: "HP3/攻撃2。召喚時にカードを1枚引く", Effect: Summon, Cost: 3, Targets: 1, HP: 3, ATK: 2, Range: 1, OnSummon: Draw, SummonValue: 1, Icon: "M"},
	{Key: "poison", Name: "毒矢", Description: "敵ユニットを毒にする。所有者の次の2手番の開始時に各2ダメージ。重複不可", Effect: Poison, Cost: 1, Targets: 1},
	{Key: "barrier", Name: "守護結界", Description: "味方1体（コア・建物可）に合計3ダメージ分のシールド。重ねず3まで補充", Effect: Shield, Cost: 1, Targets: 1},
	{Key: "weaken", Name: "衰弱", Description: "敵ユニットの攻撃力を2下げる（最低0）", Effect: Weaken, Cost: 1, Targets: 1},
	{Key: "chain_lightning", Name: "連鎖雷", Description: "敵1体（コア・建物可）に3ダメージ、隣接する上下左右の敵に各1ダメージ", Effect: Chain, Cost: 3, Targets: 1},
	{Key: "recall", Name: "送還", Description: "敵ユニットを初期状態の同名カードとして手札へ戻す。敵の手札が満杯なら不可", Effect: Recall, Cost: 2, Targets: 1},
	{Key: "sacrifice", Name: "生贄の儀", Description: "味方ユニットを破壊し、自分のコアを4回復して1枚引く。シールドを無視", Effect: Sacrifice, Cost: 1, Targets: 1},
	{Key: "blizzard", Name: "氷雪", Description: "敵ユニット全体を次の手番に行動不能にする。既に凍結した駒には延長なし", Effect: Blizzard, Cost: 3},
	{Key: "renewal", Name: "浄化の風", Description: "味方全体（コア・建物を含む）を2回復し、毒を解除", Effect: Renewal, Cost: 2},
	{Key: "recharge", Name: "魔力循環", Description: "1枚引き、現在のマナを2回復（最大マナまで）", Effect: Recharge, Cost: 1},
	{Key: "architect", Name: "建築家", Description: "HP3/攻撃1。スキル「建設」（マナ1・行動消費）で自身をHP6の防壁に変える", Effect: Summon, Cost: 2, Targets: 1, HP: 3, ATK: 1, Range: 1, Icon: "B", Skills: []model.Skill{buildSkill{}}},
}

func Catalogue() []Definition {
	result := make([]Definition, len(definitions))
	for i, def := range definitions {
		result[i] = copyDefinition(def)
	}
	return result
}

func copyDefinition(def Definition) Definition {
	def.Skills = append([]model.Skill(nil), def.Skills...)
	return def
}

func DefinitionFor(key pkg.LocalizeTag) (Definition, bool) {
	for _, def := range definitions {
		if def.Key == string(key) {
			return copyDefinition(def), true
		}
	}
	return Definition{}, false
}

func newCard(def Definition) model.Card {
	base := model.NewBaseCard(pkg.LocalizeTag(def.Key), model.Materials{model.AETHER: def.Cost})
	if def.Effect == Summon {
		return card.NewBasePiece(base, def.HP, 1, def.ATK, offsets(def.Movement()), offsets(def.Range), def.Skills...)
	}
	return &spellCard{BaseCard: *base}
}

type spellCard struct{ model.BaseCard }

func (*spellCard) Type() model.CardType { return model.CARD_TYPE_MAGIC }
func (c *spellCard) CardCopy() model.MutableCard {
	return &spellCard{BaseCard: *c.BaseCard.CardCopy().(*model.BaseCard)}
}
func (c *spellCard) CardMirror(id uuid.UUID) model.MutableCard {
	return &spellCard{BaseCard: *c.BaseCard.CardMirror(id).(*model.BaseCard)}
}

func offsets(distance int) []pkg.Point {
	var result []pkg.Point
	for y := -distance; y <= distance; y++ {
		for x := -distance; x <= distance; x++ {
			if d := abs(x) + abs(y); d > 0 && d <= distance {
				result = append(result, pkg.Point{X: x, Y: y})
			}
		}
	}
	return result
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
