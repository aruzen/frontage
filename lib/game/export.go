package main

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"sync"
	"unsafe"

	"frontage/internal/maingame"
)

type gameHandle struct {
	mu   sync.Mutex
	game *maingame.Game
}

var games = struct {
	sync.Mutex
	last uint64
	list map[uint64]*gameHandle
}{list: make(map[uint64]*gameHandle)}

// FrontageGameAPIVersion returns the version of the command and JSON contract.
//
//export FrontageGameAPIVersion
func FrontageGameAPIVersion() C.int { return 1 }

// FrontageCreateGame accepts "story" or "ctf". Zero indicates invalid input.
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

func gameResponse(id uint64, command *string) *C.char {
	response := maingame.Response{Error: "無効なゲームハンドルです"}
	games.Lock()
	handle := games.list[id]
	games.Unlock()
	if handle != nil {
		handle.mu.Lock()
		if handle.game != nil {
			if command == nil {
				response = handle.game.Status()
			} else {
				response = handle.game.Execute(*command)
			}
		}
		handle.mu.Unlock()
	}
	data, err := json.Marshal(response)
	if err != nil {
		return C.CString(`{"ok":false,"error":"response encoding failed","state":null}`)
	}
	return C.CString(string(data))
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
	handle.mu.Unlock()
	return 0
}

// FrontageFreeString releases a string returned by this library.
//
//export FrontageFreeString
func FrontageFreeString(value *C.char) {
	C.free(unsafe.Pointer(value))
}
