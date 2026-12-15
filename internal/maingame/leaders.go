package maingame

import (
	"strings"

	"frontage/pkg"
	"frontage/pkg/engine/model"
	"github.com/google/uuid"
)

var (
	landbound = skillDefinition{
		ID: "landbound", Name: "領地の守護", Description: "自分が所有する土地だけを移動先にできる。",
		Timing: beforeMove, Target: ownedLand, MaxRange: -1, Effect: restrictMove,
	}
	sanctuary = skillDefinition{
		ID: "sanctuary", Name: "光の庇護", Description: "自身が受けるスキル・カードのダメージを1軽減する。",
		Timing: onEffectDamage, Target: selfTarget, Effect: modifyHit, Amount: -1,
	}
	flare = skillDefinition{
		ID: "flare", Name: "火柱", Description: "2マス以内の敵1体または敵の防壁に2ダメージ。",
		Timing: onActivate, Target: enemyTarget, MaxRange: 2, Effect: dealDamage, Amount: 2,
	}
	mend = skillDefinition{
		ID: "mend", Name: "癒やしの潮", Description: "2マス以内の味方1体のHPを3回復する。自身も選べる。",
		Timing: onActivate, Target: allyPiece, MaxRange: 2, Effect: healPiece, Amount: 3, Condition: injured,
	}
	windstep = skillDefinition{
		ID: "windstep", Name: "風渡り", Description: "2マス先にある自分の空き土地へ跳ぶ。",
		Timing: onActivate, Target: vacantOwnedLand, MinRange: 2, MaxRange: 2, Effect: movePiece,
	}
	regrowth = skillDefinition{
		ID: "regrowth", Name: "芽吹き", Description: "自分の手番開始時、自身のHPを1回復する。",
		Timing: onTurnStart, Target: selfTarget, Effect: healPiece, Amount: 1, Condition: injured,
	}
	stoneSkin = skillDefinition{
		ID: "stone_skin", Name: "岩肌", Description: "自身が受ける通常攻撃のダメージを1軽減する。",
		Timing: onAttackDamage, Target: selfTarget, Effect: modifyHit, Amount: -1,
	}
	bloodPrice = skillDefinition{
		ID: "blood_price", Name: "血の契約", Description: "味方ユニットが倒れるたび、自身のHPを1回復する。",
		Timing: onAllyDeath, Target: selfTarget, Effect: healPiece, Amount: 1, Condition: injured,
	}
	rewind = skillDefinition{
		ID: "rewind", Name: "時戻し", Description: "2マス以内の行動済みの味方ユニット1体を再行動可能にする。",
		Timing: onActivate, Target: allyUnit, MaxRange: 2, Effect: refreshUnit, Condition: actionSpent,
	}
	foresight = skillDefinition{
		ID: "foresight", Name: "予見", Description: "山札からカードを1枚引く。",
		Timing: onActivate, Target: playerTarget, Effect: drawCards, Amount: 1, Condition: canDraw,
	}
	oath = skillDefinition{
		ID: "oath", Name: "隣り合う誓い", Description: "縦横に隣接する味方の通常攻撃のダメージを1増やす。",
		Timing: beforeAttack, Target: allyUnit, MinRange: 1, MaxRange: 1, Effect: modifyHit, Amount: 1,
	}
	bless = skillDefinition{
		ID: "bless", Name: "祝福", Description: "2マス以内の味方ユニットの攻撃力を戦闘終了まで1上げる。各ユニットに1回。",
		Timing: onActivate, Target: allyUnit, MaxRange: 2, Effect: increaseATK, Amount: 1, Condition: atBaseATK,
	}
	transmute = skillDefinition{
		ID: "transmute", Name: "原素変換", Description: "異なる種類の土地を2種類以上所有していると、土地収入と同時にPRIMAを1得る。",
		Timing: onLandIncome, Target: playerTarget, Effect: gainIncome, Amount: 1, material: model.PRIMA,
		Condition: distinctLands, Threshold: 2,
	}
)

type leaderDefinition struct {
	material model.Material
	name     string
	skill    skillDefinition
}

var leaderDefinitions = []leaderDefinition{
	{model.AETHER, "光冠のレイ", sanctuary},
	{model.PYRO, "焔将イグナ", flare},
	{model.HYDRO, "潮導師ネリア", mend},
	{model.AERO, "風巡りのシルフ", windstep},
	{model.NATURO, "森守のエルダ", regrowth},
	{model.GEO, "岩王グラン", stoneSkin},
	{model.BLOOD, "緋の公爵ヴェル", bloodPrice},
	{model.PALEO, "遺跡守オルド", rewind},
	{model.MELO, "星読みミラ", foresight},
	{model.ALLEGRO, "誓騎士ロラン", oath},
	{model.FAITH, "聖導師セラ", bless},
	{model.PRIMA, "原光のプリム", transmute},
}

func (d leaderDefinition) key() pkg.LocalizeTag {
	return pkg.LocalizeTag("leader_" + strings.ToLower(d.material.Name()))
}

var leadersByKey = func() map[pkg.LocalizeTag]leaderDefinition {
	definitions := make(map[pkg.LocalizeTag]leaderDefinition, len(leaderDefinitions))
	for _, def := range leaderDefinitions {
		definitions[def.key()] = def
	}
	return definitions
}()

func (b *battle) leaderStart(side int) pkg.Point {
	x, y := b.size()/2, (b.size()-1)*(1-side)
	if b.goal == flag {
		x = []int{1, b.size() - 2}[side]
	}
	return pkg.Point{X: x, Y: y}
}

func (b *battle) placeLeader(side int, def leaderDefinition) {
	point := b.leaderStart(side)
	p := model.NewBasePiece(uuid.New(), b.player(side), point, leaderHP, 0, 0, offsets(1), nil, landbound, def.skill)
	p.SetLocalizeTag(def.key())
	b.leaders[side] = p.Id()
	b.board.SetPiece(point, p)
	b.lands[point] = land{Side: side, Income: 1, Material: def.material}
}

func (b *battle) ownsPlot(side int, point pkg.Point) bool {
	tile, ok := b.lands[point]
	return ok && tile.Side == side
}

func distance(from, to pkg.Point) int { return abs(from.X-to.X) + abs(from.Y-to.Y) }
