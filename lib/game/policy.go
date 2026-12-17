package main

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"sync"

	"frontage/internal/policy"
)

// Trained policy networks (rl/models/<name>.safetensors) for computer players.
var policies = struct {
	sync.Mutex
	last uint64
	list map[uint64]*policy.Net
}{list: make(map[uint64]*policy.Net)}

// FrontageLoadPolicy loads a released model, such as rl/models/duel.safetensors,
// and returns a policy handle, or zero when the file cannot be read or was
// trained on another observation layout. One handle can serve many games at once.
//
//export FrontageLoadPolicy
func FrontageLoadPolicy(path *C.char) C.uint64_t {
	if path == nil {
		return 0
	}
	net, err := policy.Load(C.GoString(path))
	if err != nil {
		return 0
	}
	policies.Lock()
	defer policies.Unlock()
	policies.last++
	policies.list[policies.last] = net
	return C.uint64_t(policies.last)
}

type suggestion struct {
	OK      bool   `json:"ok"`
	Command string `json:"command,omitempty"`
	// Value estimates the outcome for the side to act, from -1 to 1. It leaves
	// out the potential the network was trained with, so compare it only
	// between positions of the same game.
	Value float32 `json:"value"`
	Error string  `json:"error,omitempty"`
}

// FrontageSuggestCommand asks a policy for the side whose decision is pending,
// in a leader selection or a battle, and returns allocated UTF-8 JSON:
// {"ok":true,"command":"move ...","value":0.3}, or ok=false and an error. The
// leader is picked at random from the game's seed, as the CLI's -ai does; the
// network does not choose leaders. After policy.TurnLimit commands in one turn
// the suggestion is "end". Send the command with FrontageApplyGameCommand; the
// game does not change here. The policy must be one of the game's mode.
//
//export FrontageSuggestCommand
func FrontageSuggestCommand(gameID, policyID C.uint64_t) *C.char {
	result := suggest(uint64(gameID), uint64(policyID))
	data, err := json.Marshal(result)
	if err != nil {
		return C.CString(`{"ok":false,"error":"response encoding failed"}`)
	}
	return C.CString(string(data))
}

func suggest(gameID, policyID uint64) suggestion {
	policies.Lock()
	net := policies.list[policyID]
	policies.Unlock()
	if net == nil {
		return suggestion{Error: "無効なモデルハンドルです"}
	}
	handle := findGame(gameID)
	if handle == nil {
		return suggestion{Error: "無効なゲームハンドルです"}
	}
	handle.mu.Lock()
	defer handle.mu.Unlock()
	if handle.game == nil {
		return suggestion{Error: "無効なゲームハンドルです"}
	}
	state := handle.game.Snapshot()
	if state.Mode != net.Mode {
		return suggestion{Error: "モデルは" + string(net.Mode) + "用で、ゲームは" + string(state.Mode) + "です"}
	}
	side := policy.DecidingSide(handle.game)
	if side < 0 {
		return suggestion{Error: "リーダー選択か戦闘の判断を待っていません"}
	}
	player := handle.players[side]
	if player == nil || player.Net() != net {
		player = policy.NewPlayer(net, side, 0, state.Seed)
		handle.players[side] = player
	}
	move, ok, err := player.Decide(handle.game)
	if err != nil {
		return suggestion{Error: err.Error()}
	}
	if !ok {
		return suggestion{Error: "リーダー選択か戦闘の判断を待っていません"}
	}
	return suggestion{OK: true, Command: move.Command, Value: move.Value}
}

// FrontageFreePolicy releases a policy handle. Zero indicates success, -1 an invalid handle.
//
//export FrontageFreePolicy
func FrontageFreePolicy(id C.uint64_t) C.int {
	policies.Lock()
	defer policies.Unlock()
	if policies.list[uint64(id)] == nil {
		return -1
	}
	delete(policies.list, uint64(id))
	return 0
}
