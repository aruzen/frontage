package main

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"path/filepath"

	"frontage/internal/maingame"
	"frontage/internal/policy"
)

// computerTurnLimit ends the computer's turn if a model keeps acting without
// ending it. The released models were never cut off in training, so this is
// only a guard against an endless turn.
const computerTurnLimit = 64

// computer plays one side of a local match with a released model.
type computer struct {
	net    *policy.Net
	path   string
	side   int // 0 or 1
	leader int // 1-based leader number; 0 picks one at random
	random *rand.Rand
	turn   int
	acts   int
}

func defaultModelPath(mode maingame.Mode) string {
	return filepath.Join("rl", "models", string(mode)+".safetensors")
}

func newComputer(mode maingame.Mode, path string, side, leader int, seed int64) (*computer, error) {
	if mode == maingame.Story {
		return nil, fmt.Errorf("-ai は duel と ctf で使えます（ストーリーには専用のNPCがいます）")
	}
	if side != 1 && side != 2 {
		return nil, fmt.Errorf("-ai-side は1か2にしてください")
	}
	if path == "" {
		path = defaultModelPath(mode)
	}
	net, err := policy.Load(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("モデル %s が見つかりません。リポジトリ直下で実行するか、-ai-model で指定してください", path)
	}
	if err != nil {
		return nil, fmt.Errorf("モデル %s を読み込めません: %w", path, err)
	}
	if net.Mode != mode {
		return nil, fmt.Errorf("モデル %s は %s 用で、%s では使えません", path, net.Mode, mode)
	}
	return &computer{
		net: net, path: path, side: side - 1, leader: leader,
		random: rand.New(rand.NewPCG(uint64(seed), 0x5eed_a1)),
	}, nil
}

// next returns the computer's command when the pending decision is its own.
func (c *computer) next(game *maingame.Game) (string, bool, error) {
	state := game.Snapshot()
	switch state.Phase {
	case maingame.LeaderSelectPhase:
		if state.SelectSide == nil || *state.SelectSide != c.side {
			return "", false, nil
		}
		leader := c.leader
		if leader == 0 {
			leader = c.random.IntN(len(state.LeaderChoices)) + 1
		}
		return fmt.Sprintf("leader %d", leader), true, nil
	case maingame.BattlePhase:
		if game.ActiveSide() != c.side {
			return "", false, nil
		}
		if state.Battle.Turn != c.turn {
			c.turn, c.acts = state.Battle.Turn, 0
		}
		c.acts++
		if c.acts > computerTurnLimit {
			return "end", true, nil
		}
		command, err := c.net.Choose(game)
		if err != nil {
			return "", false, err
		}
		return command.String(), true, nil
	}
	return "", false, nil
}
