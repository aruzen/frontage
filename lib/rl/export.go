// Command rl builds frontage-rl, a C ABI over internal/rlenv for training
// bindings. Callers own every buffer; the library writes into them in place.
package main

/*
#include <stdint.h>

typedef struct {
	float* board;
	float* global;
	float* hand;
	int32_t* actions;
	int32_t* counts;
	int32_t* sides;
	float* potentials;
	uint8_t* done;
	int32_t* winners;
	int32_t* lengths;
} FrontageRLBatch;
*/
import "C"

import (
	"bytes"
	"encoding/json"
	"runtime/debug"
	"sync"
	"unsafe"

	"frontage/internal/maingame"
	"frontage/internal/rlenv"
)

const apiVersion = 4

type handle struct {
	mu     sync.Mutex
	vector *rlenv.Vector
	err    string
}

var handles = struct {
	sync.Mutex
	last uint64
	list map[uint64]*handle
	err  string // the last creation failure
}{list: make(map[uint64]*handle)}

func init() {
	// Environments allocate many short-lived boards; fewer collections are faster.
	debug.SetGCPercent(400)
}

// FrontageRLVersion returns the version of the layout and calling contract.
//
//export FrontageRLVersion
func FrontageRLVersion() C.int { return apiVersion }

// FrontageRLLayout writes board channels, board width, global size, hand slots,
// card size, and action fields into out and returns the number written.
//
//export FrontageRLLayout
func FrontageRLLayout(out *C.int32_t, capacity C.int) C.int {
	layout := []int{maingame.ObsBoardChannels, maingame.ObsWidth, maingame.ObsGlobalSize, maingame.ObsHandSlots,
		maingame.ObsCardSize, maingame.ObsActionFields}
	if out == nil || int(capacity) < len(layout) {
		return -1
	}
	values := unsafe.Slice((*int32)(unsafe.Pointer(out)), len(layout))
	for i, value := range layout {
		values[i] = int32(value)
	}
	return C.int(len(layout))
}

// FrontageRLCreate accepts an rlenv.Config as JSON and returns zero on failure.
//
//export FrontageRLCreate
func FrontageRLCreate(config *C.char) C.uint64_t {
	var settings rlenv.Config
	failure := func(err error) C.uint64_t {
		handles.Lock()
		handles.err = err.Error()
		handles.Unlock()
		return 0
	}
	if config == nil {
		return failure(errNilConfig)
	}
	if err := json.Unmarshal([]byte(C.GoString(config)), &settings); err != nil {
		return failure(err)
	}
	vector, err := rlenv.New(settings)
	if err != nil {
		return failure(err)
	}
	handles.Lock()
	defer handles.Unlock()
	handles.last++
	handles.list[handles.last] = &handle{vector: vector}
	return C.uint64_t(handles.last)
}

type apiError string

func (e apiError) Error() string { return string(e) }

const errNilConfig = apiError("config is null")

func lookup(id C.uint64_t) *handle {
	handles.Lock()
	defer handles.Unlock()
	return handles.list[uint64(id)]
}

// FrontageRLMaxActions returns the command capacity of each batch row, or -1.
//
//export FrontageRLMaxActions
func FrontageRLMaxActions(id C.uint64_t) C.int {
	h := lookup(id)
	if h == nil {
		return -1
	}
	return C.int(h.vector.MaxActions())
}

func batch(v *rlenv.Vector, b *C.FrontageRLBatch) *rlenv.Batch {
	n := v.Envs()
	return &rlenv.Batch{
		Board:      unsafe.Slice((*float32)(unsafe.Pointer(b.board)), n*rlenv.BoardSize),
		Global:     unsafe.Slice((*float32)(unsafe.Pointer(b.global)), n*rlenv.GlobalSize),
		Hand:       unsafe.Slice((*float32)(unsafe.Pointer(b.hand)), n*rlenv.HandSize),
		Actions:    unsafe.Slice((*int32)(unsafe.Pointer(b.actions)), n*v.MaxActions()*rlenv.ActionFields),
		Counts:     unsafe.Slice((*int32)(unsafe.Pointer(b.counts)), n),
		Sides:      unsafe.Slice((*int32)(unsafe.Pointer(b.sides)), n),
		Potentials: unsafe.Slice((*float32)(unsafe.Pointer(b.potentials)), n),
		Done:       unsafe.Slice((*uint8)(unsafe.Pointer(b.done)), n),
		Winners:    unsafe.Slice((*int32)(unsafe.Pointer(b.winners)), n),
		Lengths:    unsafe.Slice((*int32)(unsafe.Pointer(b.lengths)), n),
	}
}

func run(id C.uint64_t, b *C.FrontageRLBatch, work func(*rlenv.Vector, *rlenv.Batch) error) C.int {
	h := lookup(id)
	if h == nil {
		return -1
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.err = ""
	if b == nil || b.board == nil || b.global == nil || b.hand == nil || b.actions == nil || b.counts == nil ||
		b.sides == nil || b.potentials == nil || b.done == nil || b.winners == nil || b.lengths == nil {
		h.err = "batch has a null buffer"
		return -1
	}
	if err := work(h.vector, batch(h.vector, b)); err != nil {
		h.err = err.Error()
		return -1
	}
	return 0
}

// FrontageRLReset starts new episodes everywhere. Zero indicates success.
//
//export FrontageRLReset
func FrontageRLReset(id C.uint64_t, b *C.FrontageRLBatch) C.int {
	return run(id, b, func(v *rlenv.Vector, out *rlenv.Batch) error { return v.Reset(out) })
}

// FrontageRLStep applies one legal command index per environment.
//
//export FrontageRLStep
func FrontageRLStep(id C.uint64_t, choices *C.int32_t, b *C.FrontageRLBatch) C.int {
	return run(id, b, func(v *rlenv.Vector, out *rlenv.Batch) error {
		if choices == nil {
			return apiError("choices is null")
		}
		return v.Step(unsafe.Slice((*int32)(unsafe.Pointer(choices)), v.Envs()), out)
	})
}

// FrontageRLSetOpponent changes an environment's opponent from its next episode.
//
//export FrontageRLSetOpponent
func FrontageRLSetOpponent(id C.uint64_t, env C.int, opponent C.int) C.int {
	h := lookup(id)
	if h == nil {
		return -1
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.vector.SetOpponent(int(env), rlenv.Opponent(opponent)); err != nil {
		h.err = err.Error()
		return -1
	}
	return 0
}

// FrontageRLOverflows counts observations that dropped legal commands.
//
//export FrontageRLOverflows
func FrontageRLOverflows(id C.uint64_t) C.int64_t {
	h := lookup(id)
	if h == nil {
		return -1
	}
	return C.int64_t(h.vector.Overflows())
}

// FrontageRLDescribe writes one environment's state and legal commands as JSON.
// It returns the full length, so a larger buffer can be retried, or -1.
//
//export FrontageRLDescribe
func FrontageRLDescribe(id C.uint64_t, env C.int, out *C.char, capacity C.int) C.int {
	h := lookup(id)
	if h == nil {
		return -1
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	state, legal, err := h.vector.Describe(int(env))
	if err != nil {
		h.err = err.Error()
		return -1
	}
	data, err := json.Marshal(struct {
		State maingame.Response `json:"state"`
		Legal []string          `json:"legal"`
	}{state, legal})
	if err != nil {
		h.err = err.Error()
		return -1
	}
	return copyString(data, out, capacity)
}

// FrontageRLReplay writes the last finished game of one environment as
// frontage-replay JSON Lines, the format the CLI's -replay opens. The vector
// must be created with "record": true. It returns the full length, or -1.
//
//export FrontageRLReplay
func FrontageRLReplay(id C.uint64_t, env C.int, out *C.char, capacity C.int) C.int {
	h := lookup(id)
	if h == nil {
		return -1
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	replay, err := h.vector.Replay(int(env))
	if err == nil {
		var data bytes.Buffer
		if err = replay.WriteFrames(&data); err == nil {
			return copyString(data.Bytes(), out, capacity)
		}
	}
	h.err = err.Error()
	return -1
}

// FrontageRLError writes the last failure of a handle, or of creation for handle zero.
//
//export FrontageRLError
func FrontageRLError(id C.uint64_t, out *C.char, capacity C.int) C.int {
	message := ""
	if id == 0 {
		handles.Lock()
		message = handles.err
		handles.Unlock()
	} else if h := lookup(id); h != nil {
		h.mu.Lock()
		message = h.err
		h.mu.Unlock()
	} else {
		message = "invalid handle"
	}
	return copyString([]byte(message), out, capacity)
}

func copyString(data []byte, out *C.char, capacity C.int) C.int {
	if out != nil && int(capacity) > len(data) {
		buffer := unsafe.Slice((*byte)(unsafe.Pointer(out)), len(data)+1)
		copy(buffer, data)
		buffer[len(data)] = 0
	}
	return C.int(len(data))
}

// FrontageRLClose releases a handle. Zero indicates success.
//
//export FrontageRLClose
func FrontageRLClose(id C.uint64_t) C.int {
	handles.Lock()
	h := handles.list[uint64(id)]
	delete(handles.list, uint64(id))
	handles.Unlock()
	if h == nil {
		return -1
	}
	return 0
}

func main() {}
