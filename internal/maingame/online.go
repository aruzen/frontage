package maingame

import (
	"fmt"
	"slices"
)

func (m Mode) IsVersus() bool { return m == Duel || m == Siege || m == CTF }

// ValidateMatchDeck checks card keys against the current game catalog.
func ValidateMatchDeck(deck []string) error {
	if len(deck) < 8 || len(deck) > 40 {
		return fmt.Errorf("デッキは8～40枚にしてください")
	}
	for _, key := range deck {
		if _, found := cardDefinitions[key]; !found {
			return fmt.Errorf("未登録のカード %q", key)
		}
	}
	return nil
}

// StarterDeck returns an editable client-side deck for a leader number starting at 1.
func StarterDeck(leader int) ([]string, error) {
	if leader < 1 || leader > len(leaderDefinitions) {
		return nil, fmt.Errorf("リーダー番号は1～%dです", len(leaderDefinitions))
	}
	return startingDeck(leaderDefinitions[leader-1].material), nil
}

func NewOnlineMatch(mode Mode, seed int64, decks [2][]string) (*Game, error) {
	if !mode.IsVersus() {
		return nil, fmt.Errorf("未対応の対戦モード %q", mode)
	}
	game, err := New(mode, seed)
	if err != nil {
		return nil, err
	}
	game.online = true
	for side, deck := range decks {
		if err := ValidateMatchDeck(deck); err != nil {
			return nil, fmt.Errorf("P%d: %w", side+1, err)
		}
		game.submittedDecks[side] = slices.Clone(deck)
	}
	return game, nil
}

func (g *Game) onlineTurn(side int) bool {
	if !g.online {
		return false
	}
	switch g.phase {
	case LeaderSelectPhase:
		return g.selectSide == side
	case BattlePhase:
		return g.battle.side() == side
	default:
		return false
	}
}

// OnlineState exposes the recipient's hand and hides the shuffle seed.
func (g *Game) OnlineState(side int) State {
	state := g.snapshot(side, g.onlineTurn(side))
	state.Seed = 0
	return state
}

func (g *Game) ApplyOnline(side int, text string) error {
	if !g.onlineTurn(side) {
		return fmt.Errorf("現在はあなたの操作順ではありません")
	}
	command, err := ParseCommand(text)
	if err != nil {
		return err
	}
	return g.Apply(command)
}
