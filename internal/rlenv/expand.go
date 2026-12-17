package rlenv

import (
	"fmt"

	"frontage/internal/maingame"
)

// Children holds the positions one command away from each environment's
// current observation, K per environment, for a one-ply lookahead. Row i*K+j
// belongs to environment i's j-th candidate.
type Children struct {
	K       int
	Board   []float32 // Envs * K * BoardSize
	Global  []float32 // Envs * K * GlobalSize
	Hand    []float32 // Envs * K * HandSize
	Sides   []int32   // side to act in the child, -1 when the game ended or the row is unused
	Winners []int32   // -1 while the game goes on, 0 or 1 for the winner, 2 for a draw
}

// NewChildren allocates buffers for k candidates per environment.
func (v *Vector) NewChildren(k int) *Children {
	n := len(v.envs) * k
	return &Children{
		K: k, Board: make([]float32, n*BoardSize), Global: make([]float32, n*GlobalSize),
		Hand: make([]float32, n*HandSize), Sides: make([]int32, n), Winners: make([]int32, n),
	}
}

func (v *Vector) checkChildren(c *Children) error {
	n := len(v.envs) * c.K
	if c.K < 1 || len(c.Board) != n*BoardSize || len(c.Global) != n*GlobalSize || len(c.Hand) != n*HandSize ||
		len(c.Sides) != n || len(c.Winners) != n {
		return fmt.Errorf("children buffers do not match %d environments with %d candidates", len(v.envs), c.K)
	}
	return nil
}

// Expand tries choices[i*K+j], an index into environment i's current legal
// commands, on a copy of the game and observes the result from the side that
// acts next. A negative choice leaves the row unused (side and winner -1). The
// environments themselves do not change, and the built-in opponents do not
// move, so a child after "end" is the position the other side starts from.
func (v *Vector) Expand(choices []int32, c *Children) error {
	if err := v.checkChildren(c); err != nil {
		return err
	}
	if len(choices) != len(v.envs)*c.K {
		return fmt.Errorf("expected %d choices, got %d", len(v.envs)*c.K, len(choices))
	}
	return v.parallel(func(i int) error {
		e := v.envs[i]
		for j := range c.K {
			row := i*c.K + j
			c.Sides[row], c.Winners[row] = -1, -1
			choice := choices[row]
			if choice < 0 {
				continue
			}
			if int(choice) >= len(e.legal) {
				return fmt.Errorf("env %d: choice %d is not one of %d legal commands", i, choice, len(e.legal))
			}
			child := *e.game // Apply copies the battle before changing it
			if err := child.Apply(e.legal[choice]); err != nil {
				return fmt.Errorf("env %d: %w", i, err)
			}
			if winner := child.Winner(); winner >= 0 {
				c.Winners[row] = int32(winner)
				continue
			}
			side := child.ActiveSide()
			legal := child.LegalCommands()
			if side < 0 || len(legal) == 0 {
				return fmt.Errorf("env %d: no decision is pending after %v", i, e.legal[choice])
			}
			child.Observe(legal, c.Board[row*BoardSize:(row+1)*BoardSize], c.Global[row*GlobalSize:(row+1)*GlobalSize],
				c.Hand[row*HandSize:(row+1)*HandSize])
			c.Sides[row] = int32(side)
		}
		return nil
	})
}

// Fork returns a sandbox with K rows per environment: row i*K+j holds a copy of
// environment i's game after choices[i*K+j], one of its current legal commands
// (a negative choice leaves the row finished and empty). A sandbox has no
// built-in opponent and never deals a new game; Step accepts -1 to leave a row
// as it is, and a finished row reports Done with its winner and takes no more
// commands. b must have K times as many rows as this vector and receives the
// first observations.
func (v *Vector) Fork(choices []int32, k int, b *Batch) (*Vector, error) {
	if k < 1 || len(choices) != len(v.envs)*k {
		return nil, fmt.Errorf("expected %d choices for %d candidates, got %d", len(v.envs)*k, k, len(choices))
	}
	config := v.config
	config.Envs, config.Opponents, config.Record, config.Leaders, config.Starter = len(choices), nil, false, nil, nil
	s := &Vector{config: config, envs: make([]*env, len(choices)), sandbox: true}
	if err := s.checkBatch(b); err != nil {
		return nil, err
	}
	err := s.parallel(func(row int) error {
		source := v.envs[row/k]
		e := &env{mode: source.mode, rules: source.rules, finished: true}
		s.envs[row] = e
		b.Done[row], b.Winners[row], b.Lengths[row], b.Counts[row] = 1, -1, 0, 0
		choice := choices[row]
		if choice < 0 {
			return nil
		}
		if source.game == nil || int(choice) >= len(source.legal) {
			return fmt.Errorf("env %d: choice %d is not one of %d legal commands", row/k, choice, len(source.legal))
		}
		game := *source.game // Apply copies the battle before changing it
		e.game = &game
		return s.advance(row, source.legal[choice], b)
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

// advance applies a command to a sandbox row and observes the result.
func (s *Vector) advance(row int, command maingame.Command, b *Batch) error {
	e := s.envs[row]
	if err := e.game.Apply(command); err != nil {
		return fmt.Errorf("row %d: %w", row, err)
	}
	e.decisions++
	if winner := e.game.Winner(); winner >= 0 {
		e.finished = true
		b.Done[row], b.Winners[row], b.Lengths[row], b.Counts[row] = 1, int32(winner), int32(e.decisions), 0
		return nil
	}
	e.finished = false
	if err := e.refresh(s.config.MaxActions); err != nil {
		return err
	}
	b.Done[row], b.Winners[row], b.Lengths[row] = 0, -1, 0
	s.observe(row, b)
	return nil
}

func (s *Vector) stepSandbox(choices []int32, b *Batch) error {
	for row, e := range s.envs {
		if choice := int(choices[row]); choice >= 0 && (e.finished || choice >= len(e.legal)) {
			return fmt.Errorf("row %d: choice %d is not one of %d legal commands", row, choice, len(e.legal))
		}
	}
	return s.parallel(func(row int) error {
		if choices[row] < 0 {
			return nil
		}
		e := s.envs[row]
		return s.advance(row, e.legal[choices[row]], b)
	})
}
