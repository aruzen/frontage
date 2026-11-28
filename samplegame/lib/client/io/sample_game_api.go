package main

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"frontage/samplegame/internal/samplegame"
	"sync"
	"sync/atomic"
	"unsafe"
)

type sampleGameSession struct {
	mu        sync.Mutex
	game      *samplegame.Game
	requestID uint64
	cancelled atomic.Bool
	closed    bool
}

var sampleGamesMu sync.RWMutex
var sampleGames = make(map[uint64]*sampleGameSession)
var sampleGameSequence atomic.Uint64

func newSampleGame(seed int64) uint64 {
	session := &sampleGameSession{game: samplegame.New(seed)}
	id := sampleGameSequence.Add(1)
	sampleGamesMu.Lock()
	sampleGames[id] = session
	sampleGamesMu.Unlock()
	return id
}
func findSampleGame(id uint64) *sampleGameSession {
	sampleGamesMu.RLock()
	session := sampleGames[id]
	sampleGamesMu.RUnlock()
	return session
}
func sampleGameError(message string) string {
	encoded, _ := json.Marshal(map[string]any{"version": 1, "engine": "frontage/sample-game", "id": 0,
		"ok": false, "error": message, "events": []string{}, "state": nil})
	return string(encoded)
}
func sampleGameResponse(id uint64, command *string) string {
	session := findSampleGame(id)
	if session == nil {
		return sampleGameError("invalid sample-game handle")
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.closed {
		return sampleGameError("sample-game is closed")
	}
	var messages []string
	var err error
	if command != nil {
		session.requestID++
		session.cancelled.Store(false)
		messages, err = applySampleCommand(session.game, *command, session.cancelled.Load)
	} else {
		messages = append(messages, session.game.Events...)
	}
	message := ""
	if err != nil {
		message = err.Error()
	}
	if len(messages) > 40 {
		messages = messages[len(messages)-40:]
	}
	encoded, encodeErr := json.Marshal(map[string]any{"version": 1, "engine": "frontage/sample-game", "id": session.requestID,
		"ok": err == nil, "error": message, "events": messages, "state": sampleGameSnapshot(session.game)})
	if encodeErr != nil {
		return sampleGameError(encodeErr.Error())
	}
	return string(encoded)
}
func closeSampleGame(id uint64) int {
	sampleGamesMu.Lock()
	session := sampleGames[id]
	delete(sampleGames, id)
	sampleGamesMu.Unlock()
	if session == nil {
		return -1
	}
	session.cancelled.Store(true)
	session.mu.Lock()
	session.closed = true
	session.game = nil
	session.mu.Unlock()
	return 0
}

// SampleGameAPIVersion identifies the JSON snapshot schema.
//
//export SampleGameAPIVersion
func SampleGameAPIVersion() C.int { return 1 }

// CreateSampleGame returns an opaque, nonzero handle. No Go pointers cross the ABI.
//
//export CreateSampleGame
func CreateSampleGame(seed C.int64_t) (result C.uint64_t) {
	defer func() {
		if recover() != nil {
			result = 0
		}
	}()
	return C.uint64_t(newSampleGame(int64(seed)))
}

// CloseSampleGame cancels work, waits for in-flight access, and invalidates the handle.
//
//export CloseSampleGame
func CloseSampleGame(id C.uint64_t) C.int { return C.int(closeSampleGame(uint64(id))) }

// GetSampleGameState returns UTF-8 JSON. Release it with FreeSampleGameString.
//
//export GetSampleGameState
func GetSampleGameState(id C.uint64_t) (result *C.char) {
	defer func() {
		if value := recover(); value != nil {
			result = C.CString(sampleGameError(fmt.Sprint(value)))
		}
	}()
	return C.CString(sampleGameResponse(uint64(id), nil))
}

// ApplySampleGameCommand accepts the sample CLI syntax, "step", or "auto".
// Each call increments the per-game response ID, including rejected commands.
//
//export ApplySampleGameCommand
func ApplySampleGameCommand(id C.uint64_t, command *C.char) (result *C.char) {
	defer func() {
		if value := recover(); value != nil {
			result = C.CString(sampleGameError(fmt.Sprint(value)))
		}
	}()
	text := ""
	if command != nil {
		text = C.GoString(command)
	}
	return C.CString(sampleGameResponse(uint64(id), &text))
}

// CancelSampleGame requests cancellation between complete, atomic game operations.
//
//export CancelSampleGame
func CancelSampleGame(id C.uint64_t) C.int {
	session := findSampleGame(uint64(id))
	if session == nil {
		return -1
	}
	session.cancelled.Store(true)
	return 0
}

// FreeSampleGameString releases only strings returned by this API; nil is allowed.
//
//export FreeSampleGameString
func FreeSampleGameString(value *C.char) {
	if value != nil {
		C.free(unsafe.Pointer(value))
	}
}
