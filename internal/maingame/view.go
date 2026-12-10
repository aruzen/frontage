package maingame

import "frontage/pkg"

type PieceView struct {
	Key    string   `json:"key"`
	Name   string   `json:"name"`
	Side   int      `json:"side"`
	HP     int      `json:"hp"`
	MaxHP  int      `json:"max_hp"`
	Attack int      `json:"attack"`
	Ready  bool     `json:"ready"`
	Skills []string `json:"skills,omitempty"`
}

type WallView struct {
	Side int `json:"side"`
	HP   int `json:"hp"`
}

type CellView struct {
	Position string     `json:"position"`
	Blocked  bool       `json:"blocked"`
	Castle   bool       `json:"castle"`
	Land     *land      `json:"land,omitempty"`
	Piece    *PieceView `json:"piece,omitempty"`
	Wall     *WallView  `json:"wall,omitempty"`
}

type PlayerView struct {
	Supply    int `json:"supply"`
	HandCount int `json:"hand_count"`
	DeckCount int `json:"deck_count"`
}

type BattleView struct {
	Objective  string           `json:"objective"`
	Size       int              `json:"size"`
	Turn       int              `json:"turn"`
	ActiveSide int              `json:"active_side"`
	HandSide   int              `json:"hand_side"`
	Winner     int              `json:"winner"`
	Players    [2]PlayerView    `json:"players"`
	Cells      []CellView       `json:"cells"`
	Hand       []CardDefinition `json:"hand"`
}

type State struct {
	Mode    Mode             `json:"mode"`
	Seed    int64            `json:"seed"`
	Phase   Phase            `json:"phase"`
	Stage   int              `json:"stage,omitempty"`
	Gold    int              `json:"gold"`
	Deck    []CardDefinition `json:"deck,omitempty"`
	Choices []CardDefinition `json:"choices"`
	Legal   []string         `json:"legal"`
	Battle  BattleView       `json:"battle"`
}

func (g *Game) Snapshot() State {
	s := State{
		Mode: g.mode, Seed: g.seed, Phase: g.phase, Gold: g.gold,
		Choices: make([]CardDefinition, 0, len(g.offers)), Legal: make([]string, 0),
	}
	if g.mode == Story {
		s.Stage = g.stage + 1
		s.Deck = make([]CardDefinition, 0, len(g.deck))
		for _, key := range g.deck {
			s.Deck = append(s.Deck, cardDefinitions[key])
		}
	}
	for _, key := range g.offers {
		s.Choices = append(s.Choices, cardDefinitions[key])
	}
	for _, c := range g.LegalCommands() {
		s.Legal = append(s.Legal, c.String())
	}
	s.Battle = g.battle.view()
	return s
}

func (b *battle) view() BattleView {
	view := BattleView{
		Objective: string(b.goal), Size: b.size(), Turn: b.board.Turn() + 1, ActiveSide: b.side(),
		Winner: b.winner, Cells: make([]CellView, 0, b.size()*b.size()), Hand: make([]CardDefinition, 0),
	}
	if b.goal == flag {
		view.HandSide = b.side()
	}
	for side := range view.Players {
		p := b.player(side)
		view.Players[side] = PlayerView{Supply: b.supply(side), HandCount: len(p.Hand), DeckCount: len(p.MainDeck)}
	}
	for _, instance := range b.player(view.HandSide).Hand {
		view.Hand = append(view.Hand, cardDefinitions[string(instance.LocalizeTag())])
	}
	for y := range b.size() {
		for x := range b.size() {
			p := pkg.Point{X: x, Y: y}
			cell := CellView{Position: PointName(p), Blocked: !b.validPoint(p), Castle: b.isCastle(p)}
			if tile, ok := b.lands[p]; ok {
				cell.Land = &tile
			}
			if w, ok := b.wall(p); ok {
				cell.Wall = &WallView{Side: w.side, HP: w.hp}
			}
			if unit := b.piece(p); unit != nil {
				key := string(unit.LocalizeTag())
				name := cardDefinitions[key].Name
				if key == "leader" {
					name = "リーダー"
				} else if key == "boss" {
					name = "敵将"
				}
				cell.Piece = &PieceView{
					Key: key, Name: name, Side: b.owner(unit), HP: unit.HP(), MaxHP: maxHP(unit),
					Attack: unit.ATK(), Ready: unit.UsedActionCost() < unit.MaxActionCost(),
				}
				for _, skill := range unit.Skills() {
					cell.Piece.Skills = append(cell.Piece.Skills, string(skill.Tag()))
				}
			}
			view.Cells = append(view.Cells, cell)
		}
	}
	return view
}
