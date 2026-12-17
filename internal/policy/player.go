package policy

import (
	"fmt"
	"math/rand/v2"

	"frontage/internal/maingame"
)

// TurnLimit ends a computer's turn if a model keeps acting without ending it.
// The released models were never cut off in training, so this is only a guard
// against an endless turn.
const TurnLimit = 64

// Player plays one side of a duel or CTF with a released model: it chooses the
// leader (the network does not) and every battle command, ending the turn after
// TurnLimit commands.
type Player struct {
	net    *Net
	side   int // 0 or 1
	leader int // 1-based leader number; 0 picks one at random
	random *rand.Rand
	turn   int
	acts   int
}

// NewPlayer returns a computer for side (0 or 1). A zero leader is chosen at
// random from seed, so the same seed picks the same leader.
func NewPlayer(net *Net, side, leader int, seed int64) *Player {
	return &Player{
		net: net, side: side, leader: leader,
		random: rand.New(rand.NewPCG(uint64(seed), 0x5eed_a1)),
	}
}

// Net returns the model the player uses.
func (p *Player) Net() *Net { return p.net }

// Move is a command the player chose. Value is the network's estimate of the
// outcome for the player, from -1 to 1, and zero for a leader choice or a turn
// ended by TurnLimit.
type Move struct {
	Command string
	Value   float32
}

// Next returns the player's command when the pending decision is its own, and
// false when another side decides or the game has no decision for it.
func (p *Player) Next(game *maingame.Game) (string, bool, error) {
	move, ok, err := p.Decide(game)
	return move.Command, ok, err
}

// Decide is Next with the network's value. Each battle command it returns
// counts toward TurnLimit, so apply the command before asking again.
func (p *Player) Decide(game *maingame.Game) (Move, bool, error) {
	state := game.Snapshot()
	switch state.Phase {
	case maingame.LeaderSelectPhase:
		if state.SelectSide == nil || *state.SelectSide != p.side {
			return Move{}, false, nil
		}
		leader := p.leader
		if leader == 0 {
			leader = p.random.IntN(len(state.LeaderChoices)) + 1
		}
		return Move{Command: fmt.Sprintf("leader %d", leader)}, true, nil
	case maingame.BattlePhase:
		if game.ActiveSide() != p.side {
			return Move{}, false, nil
		}
		if state.Battle.Turn != p.turn {
			p.turn, p.acts = state.Battle.Turn, 0
		}
		p.acts++
		if p.acts > TurnLimit {
			return Move{Command: "end"}, true, nil
		}
		d, err := p.net.Decide(game)
		if err != nil {
			return Move{}, false, err
		}
		return Move{Command: d.Legal[d.Best].String(), Value: d.Value}, true, nil
	}
	return Move{}, false, nil
}

// DecidingSide reports the side whose decision is pending in a leader
// selection or a battle, or -1 when neither is.
func DecidingSide(game *maingame.Game) int {
	if side := game.ActiveSide(); side >= 0 {
		return side
	}
	if state := game.Snapshot(); state.Phase == maingame.LeaderSelectPhase && state.SelectSide != nil {
		return *state.SelectSide
	}
	return -1
}
