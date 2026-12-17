package maingame

import (
	"slices"

	"frontage/pkg"
	"frontage/pkg/engine/model"
)

type PieceView struct {
	Key          string      `json:"key"`
	Name         string      `json:"name"`
	Side         int         `json:"side"`
	HP           int         `json:"hp"`
	MaxHP        int         `json:"max_hp"`
	Attack       int         `json:"attack"`
	BaseAttack   int         `json:"base_attack"`
	Ready        bool        `json:"ready"`
	Skills       []string    `json:"skills,omitempty"`
	SkillDetails []SkillView `json:"skill_details,omitempty"`
}

type SkillView struct {
	skillDefinition
	Material string         `json:"material,omitempty"`
	Cost     map[string]int `json:"material_cost,omitempty"`
}

func (s skillDefinition) view() SkillView {
	view := SkillView{skillDefinition: s, Cost: materialAmounts(s.cost())}
	if s.material != nil {
		view.Material = s.material.Name()
	}
	return view
}

func skillDetails(skills []model.Skill) []SkillView {
	var details []SkillView
	for _, raw := range skills {
		if def, ok := raw.(skillDefinition); ok {
			details = append(details, def.view())
		}
	}
	return details
}

type WallView struct {
	Side int `json:"side"`
	HP   int `json:"hp"`
}

type LandView struct {
	Side     int    `json:"side"`
	Income   int    `json:"income"`
	Material string `json:"material"`
}

type CellView struct {
	Position string     `json:"position"`
	Blocked  bool       `json:"blocked"`
	Castle   bool       `json:"castle"`
	Land     *LandView  `json:"land,omitempty"`
	Piece    *PieceView `json:"piece,omitempty"`
	Wall     *WallView  `json:"wall,omitempty"`
}

type PlayerView struct {
	Supply          int            `json:"supply"`
	PrimaryMaterial string         `json:"primary_material"`
	Materials       map[string]int `json:"materials"`
	HandCount       int            `json:"hand_count"`
	DeckCount       int            `json:"deck_count"`
}

type CardView struct {
	CardDefinition
	Cost          int            `json:"cost"`
	MaterialCost  map[string]int `json:"material_cost,omitempty"`
	RequiredLands []string       `json:"required_lands,omitempty"`
	Produces      string         `json:"produces,omitempty"`
	SkillDetails  []SkillView    `json:"skill_details,omitempty"`
	Effects       []cardEffect   `json:"effects,omitempty"`
}

func materialAmounts(materials model.Materials) map[string]int {
	amounts := make(map[string]int, len(materials))
	for material, amount := range materials {
		if amount > 0 {
			amounts[material.Name()] = amount
		}
	}
	return amounts
}

func cardView(def CardDefinition, cost model.Materials) CardView {
	view := CardView{CardDefinition: def, MaterialCost: materialAmounts(cost), SkillDetails: skillDetails(def.skills()), Effects: slices.Clone(def.effects)}
	for _, amount := range view.MaterialCost {
		view.Cost += amount
	}
	for _, material := range def.landTypes {
		view.RequiredLands = append(view.RequiredLands, material.Name())
	}
	if def.produces != nil {
		view.Produces = def.produces.Name()
	}
	return view
}

type BattleView struct {
	Objective  string        `json:"objective"`
	Size       int           `json:"size"`
	Turn       int           `json:"turn"`
	ActiveSide int           `json:"active_side"`
	HandSide   int           `json:"hand_side"`
	Winner     int           `json:"winner"`
	Players    [2]PlayerView `json:"players"`
	Cells      []CellView    `json:"cells"`
	Hand       []CardView    `json:"hand"`
}

type LeaderView struct {
	Key          pkg.LocalizeTag `json:"key"`
	Name         string          `json:"name"`
	Material     string          `json:"material"`
	Skill        string          `json:"skill"`
	SkillName    string          `json:"skill_name"`
	Description  string          `json:"description"`
	Active       bool            `json:"active"`
	Target       bool            `json:"target"`
	SkillDetails []SkillView     `json:"skill_details"`
	StarterCards []CardView      `json:"starter_cards,omitempty"`
}

func (d leaderDefinition) view() LeaderView {
	active := d.skill.Timing == onActivate
	return LeaderView{
		Key: d.key(), Name: d.name, Material: d.material.Name(), Skill: string(d.skill.ID),
		SkillName: d.skill.Name, Description: d.skill.Description, Active: active, Target: active && d.skill.needsPoint(),
		SkillDetails: []SkillView{landbound.view(), d.skill.view()},
	}
}

type State struct {
	Mode          Mode           `json:"mode"`
	Seed          int64          `json:"seed"`
	Phase         Phase          `json:"phase"`
	Stage         int            `json:"stage,omitempty"`
	Gold          int            `json:"gold"`
	Deck          []CardView     `json:"deck,omitempty"`
	Choices       []CardView     `json:"choices"`
	Legal         []string       `json:"legal"`
	SelectSide    *int           `json:"select_side,omitempty"`
	LeaderChoices []LeaderView   `json:"leader_choices,omitempty"`
	Leaders       [2]*LeaderView `json:"leaders"`
	Battle        *BattleView    `json:"battle"`
}

func (g *Game) Snapshot() State {
	handSide := 0
	if g.battle != nil && g.mode != Story {
		handSide = g.battle.side()
	}
	return g.snapshot(handSide, true)
}

// StateFor is Snapshot with side's hand, so a player sitting with a computer
// opponent never sees the computer's cards.
func (g *Game) StateFor(side int) State {
	return g.snapshot(side, true)
}

func (g *Game) snapshot(handSide int, includeLegal bool) State {
	s := State{
		Mode: g.mode, Seed: g.seed, Phase: g.phase, Gold: g.gold,
		Choices: make([]CardView, 0, len(g.offers)), Legal: make([]string, 0),
	}
	if g.mode == Story {
		s.Stage = g.stage + 1
		s.Deck = make([]CardView, 0, len(g.deck))
		for _, key := range g.deck {
			def := cardDefinitions[key]
			s.Deck = append(s.Deck, cardView(def, def.materialCost))
		}
	}
	for _, key := range g.offers {
		def := cardDefinitions[key]
		s.Choices = append(s.Choices, cardView(def, def.materialCost))
	}
	if includeLegal {
		for _, c := range g.LegalCommands() {
			s.Legal = append(s.Legal, c.String())
		}
	}
	for side, def := range g.leaders {
		if def.material != nil {
			view := def.view()
			s.Leaders[side] = &view
		}
	}
	if g.phase == LeaderSelectPhase {
		side := g.selectSide
		s.SelectSide = &side
		s.LeaderChoices = make([]LeaderView, 0, len(leaderDefinitions))
		for _, def := range leaderDefinitions {
			choice := def.view()
			for _, entry := range factionCards[def.material] {
				card := cardDefinitions[entry.Key]
				choice.StarterCards = append(choice.StarterCards, cardView(card, card.materialCost))
			}
			s.LeaderChoices = append(s.LeaderChoices, choice)
		}
	}
	if g.battle != nil {
		view := g.battle.viewFor(handSide)
		s.Battle = &view
	}
	return s
}

func (b *battle) view() BattleView {
	if b.goal == flag {
		return b.viewFor(b.side())
	}
	return b.viewFor(0)
}

func (b *battle) viewFor(handSide int) BattleView {
	view := BattleView{
		Objective: string(b.goal), Size: b.size(), Turn: b.board.Turn() + 1, ActiveSide: b.side(),
		Winner: b.winner, HandSide: handSide, Cells: make([]CellView, 0, b.size()*b.size()), Hand: make([]CardView, 0),
	}
	for side := range view.Players {
		p := b.player(side)
		materials := p.Materials()
		view.Players[side] = PlayerView{
			Supply: materials[model.AETHER], PrimaryMaterial: b.primary[side].Name(), Materials: materialAmounts(materials),
			HandCount: len(p.Hand), DeckCount: len(p.MainDeck),
		}
	}
	for _, instance := range b.player(view.HandSide).Hand {
		def, _ := b.catalog.of(instance)
		view.Hand = append(view.Hand, cardView(def, instance.PlayCost()))
	}
	for y := range b.size() {
		for x := range b.size() {
			p := pkg.Point{X: x, Y: y}
			cell := CellView{Position: PointName(p), Blocked: !b.validPoint(p), Castle: b.isCastle(p)}
			if tile, ok := b.lands[p]; ok {
				cell.Land = &LandView{Side: tile.Side, Income: tile.Income, Material: tile.Material.Name()}
			}
			if w, ok := b.wall(p); ok {
				cell.Wall = &WallView{Side: w.side, HP: w.hp}
			}
			if unit := b.piece(p); unit != nil {
				key := string(unit.LocalizeTag())
				def, _ := b.catalog.find(key)
				name := def.Name
				if def, ok := leadersByKey[unit.LocalizeTag()]; ok {
					name = def.name
				} else if key == "leader" {
					name = "リーダー"
				} else if key == "boss" {
					name = "敵将"
				}
				cell.Piece = &PieceView{
					Key: key, Name: name, Side: b.owner(unit), HP: unit.HP(), MaxHP: unit.MaxHP(),
					Attack: unit.ATK(), BaseAttack: unit.BaseATK(), Ready: unit.UsedActionCost() < unit.MaxActionCost(),
				}
				skills := unit.Skills()
				for _, skill := range skills {
					cell.Piece.Skills = append(cell.Piece.Skills, string(skill.Tag()))
				}
				cell.Piece.SkillDetails = skillDetails(skills)
			}
			view.Cells = append(view.Cells, cell)
		}
	}
	return view
}
