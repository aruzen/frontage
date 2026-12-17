package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"frontage/internal/maingame"
	"frontage/internal/policy"
)

// computer plays one side of a local match with a released model.
type computer struct {
	player *policy.Player
	path   string
	side   int // 0 or 1
	leader int // 1-based leader number; 0 picks one at random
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
		player: policy.NewPlayer(net, side-1, leader, seed),
		path:   path, side: side - 1, leader: leader,
	}, nil
}

// next returns the computer's command when the pending decision is its own.
func (c *computer) next(game *maingame.Game) (string, bool, error) {
	return c.player.Next(game)
}
