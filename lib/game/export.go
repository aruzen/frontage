package main

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"bytes"
	"encoding/json"
	"sync"
	"unsafe"

	"frontage/internal/maingame"
	"frontage/internal/policy"
)

type gameHandle struct {
	mu     sync.Mutex
	game   *maingame.Game
	replay *gameReplay
	// viewer is the side whose hand the responses show, plus one; zero shows
	// the side to act, as in a local match between two people.
	viewer  int
	players [2]*policy.Player // computers created by FrontageSuggestCommand
}

type gameReplay struct {
	data     bytes.Buffer
	recorder *maingame.ReplayRecorder
}

var games = struct {
	sync.Mutex
	last uint64
	list map[uint64]*gameHandle
}{list: make(map[uint64]*gameHandle)}

// FrontageGameAPIVersion returns the version of the command and JSON contract.
//
//export FrontageGameAPIVersion
func FrontageGameAPIVersion() C.int { return 2 }

// FrontageCreateGame accepts "story", "duel", "siege", or "ctf". Zero indicates invalid input.
//
//export FrontageCreateGame
func FrontageCreateGame(mode *C.char, seed C.int64_t) C.uint64_t {
	if mode == nil {
		return 0
	}
	game, err := maingame.New(maingame.Mode(C.GoString(mode)), int64(seed))
	if err != nil {
		return 0
	}
	games.Lock()
	defer games.Unlock()
	if games.last == ^uint64(0) {
		return 0
	}
	games.last++
	games.list[games.last] = &gameHandle{game: game}
	return C.uint64_t(games.last)
}

// FrontageGetGameState returns an allocated UTF-8 JSON response.
//
//export FrontageGetGameState
func FrontageGetGameState(id C.uint64_t) *C.char {
	return gameResponse(uint64(id), nil)
}

// FrontageApplyGameCommand accepts the same commands as the CLI.
//
//export FrontageApplyGameCommand
func FrontageApplyGameCommand(id C.uint64_t, command *C.char) *C.char {
	text := ""
	if command != nil {
		text = C.GoString(command)
	}
	return gameResponse(uint64(id), &text)
}

func findGame(id uint64) *gameHandle {
	games.Lock()
	defer games.Unlock()
	return games.list[id]
}

// FrontageStartGameReplay records from the current state. Returns 0 on success.
//
//export FrontageStartGameReplay
func FrontageStartGameReplay(id C.uint64_t) C.int {
	handle := findGame(uint64(id))
	if handle == nil {
		return -1
	}
	handle.mu.Lock()
	defer handle.mu.Unlock()
	if handle.game == nil {
		return -1
	}
	if handle.replay != nil {
		return 0
	}
	replay := &gameReplay{}
	recorder, err := maingame.NewReplayRecorder(&replay.data, handle.game.Status().State)
	if err != nil {
		return -1
	}
	replay.recorder = recorder
	handle.replay = replay
	return 0
}

// FrontageGetGameReplay returns UTF-8 JSON Lines. Release it with FrontageFreeString.
//
//export FrontageGetGameReplay
func FrontageGetGameReplay(id C.uint64_t) *C.char {
	handle := findGame(uint64(id))
	if handle == nil {
		return nil
	}
	handle.mu.Lock()
	defer handle.mu.Unlock()
	if handle.game == nil || handle.replay == nil {
		return nil
	}
	return C.CString(handle.replay.data.String())
}

func gameResponse(id uint64, command *string) *C.char {
	data, err := json.Marshal(respond(id, command))
	if err != nil {
		return C.CString(`{"ok":false,"error":"response encoding failed","state":null}`)
	}
	return C.CString(string(data))
}

func respond(id uint64, command *string) maingame.Response {
	response := maingame.Response{Error: "無効なゲームハンドルです"}
	handle := findGame(id)
	if handle != nil {
		handle.mu.Lock()
		if handle.game != nil {
			if command == nil {
				response = handle.game.Status()
			} else {
				response = handle.game.Execute(*command)
				if response.OK && handle.replay != nil {
					if err := handle.replay.recorder.Record(*command, response.State); err != nil {
						handle.replay = nil
					}
				}
			}
			// The replay keeps both hands; the response shows only the viewer's.
			if handle.viewer != 0 && response.State != nil {
				state := handle.game.StateFor(handle.viewer - 1)
				response.State = &state
			}
		}
		handle.mu.Unlock()
	}
	return response
}

// FrontageSetGameViewer makes later states show only side's hand (0 or 1),
// for a player sitting with a computer opponent; -1 restores the hand of the
// side to act. Zero indicates success, -1 an invalid handle or side.
//
//export FrontageSetGameViewer
func FrontageSetGameViewer(id C.uint64_t, side C.int) C.int {
	if !setViewer(uint64(id), int(side)) {
		return -1
	}
	return 0
}

func setViewer(id uint64, side int) bool {
	if side < -1 || side > 1 {
		return false
	}
	handle := findGame(id)
	if handle == nil {
		return false
	}
	handle.mu.Lock()
	defer handle.mu.Unlock()
	if handle.game == nil {
		return false
	}
	handle.viewer = side + 1
	return true
}

// FrontageCloseGame releases a handle. Zero indicates success, -1 an invalid handle.
//
//export FrontageCloseGame
func FrontageCloseGame(id C.uint64_t) C.int {
	games.Lock()
	handle := games.list[uint64(id)]
	delete(games.list, uint64(id))
	games.Unlock()
	if handle == nil {
		return -1
	}
	handle.mu.Lock()
	handle.game = nil
	handle.replay = nil
	handle.mu.Unlock()
	return 0
}

// FrontageFreeString releases a string returned by this library.
//
//export FrontageFreeString
func FrontageFreeString(value *C.char) {
	C.free(unsafe.Pointer(value))
}
