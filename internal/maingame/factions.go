package maingame

import "frontage/pkg/engine/model"

type factionCard struct {
	CardDefinition
	price int
}

func (c factionCard) withAbility(ability cardAbilities) factionCard {
	c.abilities |= ability
	return c
}

func factionUnit(key, name string, cost, hp, attack, reach int) factionCard {
	return factionCard{CardDefinition: CardDefinition{Key: key, Name: name, Kind: unitCard, HP: hp, ATK: attack, Range: reach}, price: cost}
}

func factionSpell(key, name string, kind cardKind, cost, value int) factionCard {
	return factionCard{CardDefinition: CardDefinition{Key: key, Name: name, Kind: kind, Value: value}, price: cost}
}

func compositeSpell(key, name string, cost int, effects ...cardEffect) factionCard {
	return factionCard{CardDefinition: CardDefinition{Key: key, Name: name, Kind: compositeCard, effects: effects}, price: cost}
}

// Each set lists two units, two spells, and a one-copy composite spell.
var factionCards = map[model.Material][5]factionCard{
	model.AETHER: {
		factionUnit("aether_warden", "光紋の衛士", 1, 4, 2, 1),
		factionUnit("aether_archon", "暁光の弓聖", 2, 4, 2, 2),
		factionSpell("aether_radiance", "暁の光槍", damageCard, 2, 3),
		factionSpell("aether_haven", "光の繭", healCard, 1, 3),
		compositeSpell("aether_dawn_rite", "暁光の叙任", 2,
			cardEffect{increaseATK, selectedAllyUnit, 1}, cardEffect{healPiece, ownCore, 2}),
	},
	model.PYRO: {
		factionUnit("pyro_imp", "火走りの小鬼", 1, 3, 3, 1),
		factionUnit("pyro_drake", "溶岩竜", 3, 5, 4, 1),
		factionSpell("pyro_embers", "爆ぜる火種", damageCard, 1, 2),
		factionSpell("pyro_eruption", "大噴火", damageCard, 3, 5),
		compositeSpell("pyro_ash_script", "灰燼の火書", 3,
			cardEffect{dealDamage, selectedEnemy, 4}, cardEffect{drawCards, castingPlayer, 1}),
	},
	model.HYDRO: {
		factionUnit("hydro_sentinel", "潮盾の番兵", 1, 5, 1, 1),
		factionUnit("hydro_serpent", "深海の大蛇", 3, 6, 3, 2),
		factionSpell("hydro_spring", "癒やしの泉", healCard, 1, 3),
		factionSpell("hydro_riptide", "引き潮", teleportCard, 1, 0),
		compositeSpell("hydro_homeward_tide", "潮の帰港", 2,
			cardEffect{movePiece, destination, 0}, cardEffect{healPiece, castingUnit, 3}),
	},
	model.AERO: {
		factionUnit("aero_scout", "風切りの斥候", 2, 3, 2, 2),
		factionUnit("aero_roc", "嵐翼のロック", 3, 4, 3, 2),
		factionSpell("aero_updraft", "上昇気流", teleportCard, 1, 0),
		factionSpell("aero_gale", "烈風の刃", damageCard, 2, 3),
		compositeSpell("aero_wind_letter", "渡り風の便り", 2,
			cardEffect{movePiece, destination, 0}, cardEffect{drawCards, castingPlayer, 1}),
	},
	model.NATURO: {
		factionUnit("naturo_boar", "茂みの猛猪", 1, 5, 2, 1),
		factionUnit("naturo_treant", "老樹の巨人", 3, 7, 3, 1),
		factionSpell("naturo_sap", "若芽の樹液", healCard, 1, 3),
		factionSpell("naturo_thorns", "逆巻く茨", damageCard, 2, 3),
		compositeSpell("naturo_growth_ring", "年輪の祝福", 3,
			cardEffect{healPiece, selectedAllyUnit, 3}, cardEffect{increaseATK, selectedAllyUnit, 1}),
	},
	model.GEO: {
		factionUnit("geo_builder", "岩工の建築家", 2, 4, 1, 1).withAbility(canConstruct),
		factionUnit("geo_golem", "玄武岩の巨兵", 3, 8, 3, 1),
		factionSpell("geo_shard", "岩礫弾", damageCard, 1, 2),
		factionSpell("geo_mortar", "石組みの補修", healCard, 2, 5),
		compositeSpell("geo_basalt_forge", "玄岩の鍛え直し", 3,
			cardEffect{increaseATK, selectedAllyUnit, 2}, cardEffect{healPiece, selectedAllyUnit, 2}),
	},
	model.BLOOD: {
		factionUnit("blood_hound", "血嗅ぎの猟犬", 1, 3, 3, 1),
		factionUnit("blood_reaver", "緋刃の略奪者", 3, 5, 4, 1),
		factionSpell("blood_siphon", "血刃の呪い", damageCard, 2, 4),
		factionSpell("blood_frenzy", "血潮の狂騒", refreshCard, 1, 0),
		compositeSpell("blood_scarlet_hunt", "緋契の狩り", 3,
			cardEffect{dealDamage, selectedEnemy, 3}, cardEffect{healPiece, ownCore, 2}),
	},
	model.PALEO: {
		factionUnit("paleo_relic", "遺物の守人", 1, 5, 1, 1),
		factionUnit("paleo_mammoth", "化石のマンモス", 3, 7, 3, 1),
		factionSpell("paleo_reprise", "残響の再演", refreshCard, 1, 0),
		factionSpell("paleo_restore", "失われた姿", healCard, 2, 5),
		compositeSpell("paleo_relic_echo", "遺跡の再演", 2,
			cardEffect{refreshUnit, selectedAllyUnit, 0}, cardEffect{drawCards, castingPlayer, 1}),
	},
	model.MELO: {
		factionUnit("melo_observer", "星軌の観測手", 2, 3, 2, 2),
		factionUnit("melo_sentinel", "先刻の機兵", 3, 5, 3, 2),
		factionSpell("melo_forecast", "二つの未来", drawSpell, 1, 2),
		factionSpell("melo_shift", "時差跳躍", teleportCard, 1, 0),
		compositeSpell("melo_star_chart", "星図の再生", 3,
			cardEffect{healPiece, selectedAllyPiece, 2}, cardEffect{drawCards, castingPlayer, 2}),
	},
	model.ALLEGRO: {
		factionUnit("allegro_squire", "銀誓の従士", 1, 4, 2, 1),
		factionUnit("allegro_knight", "盟約の騎士", 3, 6, 3, 1),
		factionSpell("allegro_banner", "再起の軍旗", refreshCard, 1, 0),
		factionSpell("allegro_verdict", "誓約の一閃", damageCard, 2, 3),
		compositeSpell("allegro_rally_banner", "誓旗の決起", 3,
			cardEffect{increaseATK, selectedAllyUnit, 1}, cardEffect{refreshUnit, selectedAllyUnit, 0}),
	},
	model.FAITH: {
		factionUnit("faith_acolyte", "巡礼の侍祭", 1, 4, 2, 1),
		factionUnit("faith_herald", "聖鐘の使徒", 3, 5, 3, 2),
		factionSpell("faith_prayer", "再生の祈祷", healCard, 1, 4),
		factionSpell("faith_bell", "黎明の鐘", refreshCard, 1, 0),
		compositeSpell("faith_pilgrims_blessing", "巡礼者の加護", 3,
			cardEffect{healPiece, selectedAllyPiece, 4}, cardEffect{drawCards, castingPlayer, 1}),
	},
	model.PRIMA: {
		factionUnit("prima_shardling", "原素の小精", 1, 3, 2, 1),
		factionUnit("prima_chimera", "彩晶のキメラ", 3, 5, 3, 2),
		factionSpell("prima_refraction", "彩晶屈折", teleportCard, 1, 0),
		factionSpell("prima_burst", "原素の奔流", damageCard, 2, 3),
		compositeSpell("prima_prismatic_leap", "七彩の跳躍", 4,
			cardEffect{movePiece, destination, 0}, cardEffect{increaseATK, castingUnit, 1}, cardEffect{drawCards, castingPlayer, 1}),
	},
}

func startingDeck(material model.Material) []string {
	cards := factionCards[material]
	basic, elite, tactic, signature := cards[0].Key, cards[1].Key, cards[2].Key, cards[3].Key
	land := landKey(material)
	return []string{land, land, basic, basic, basic, basic, elite, elite, tactic, tactic, tactic, signature, signature, cards[4].Key}
}
