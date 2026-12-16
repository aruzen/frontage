package maingame

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type replayHeader struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
}

var currentReplayHeader = replayHeader{Format: "frontage-replay", Version: 1}

// ReplayFrame stores the observed state so playback does not rerun game rules.
type ReplayFrame struct {
	Command string          `json:"command,omitempty"`
	State   json.RawMessage `json:"state"`
}

type ReplayRecorder struct {
	encoder *json.Encoder
}

func NewReplayRecorder(output io.Writer, initial *State) (*ReplayRecorder, error) {
	recorder := &ReplayRecorder{encoder: json.NewEncoder(output)}
	if err := recorder.encoder.Encode(currentReplayHeader); err != nil {
		return nil, fmt.Errorf("リプレイのヘッダーを書き込めません: %w", err)
	}
	if err := recorder.Record("", initial); err != nil {
		return nil, err
	}
	return recorder, nil
}

// Record writes a post-command snapshot for an accepted command.
func (r *ReplayRecorder) Record(command string, state *State) error {
	frame := struct {
		Command string `json:"command,omitempty"`
		State   *State `json:"state"`
	}{command, state}
	if err := r.encoder.Encode(frame); err != nil {
		return fmt.Errorf("リプレイの状態を書き込めません: %w", err)
	}
	return nil
}

func ReadReplay(input io.Reader) ([]ReplayFrame, error) {
	decoder := json.NewDecoder(input)
	var header replayHeader
	if err := decoder.Decode(&header); err != nil {
		return nil, fmt.Errorf("リプレイのヘッダーを読み込めません: %w", err)
	}
	if header != currentReplayHeader {
		return nil, fmt.Errorf("未対応のリプレイ形式またはバージョンです")
	}
	var frames []ReplayFrame
	for {
		var frame ReplayFrame
		if err := decoder.Decode(&frame); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("リプレイの手数%dを読み込めません: %w", len(frames), err)
		}
		if len(frame.State) == 0 || frame.State[0] != '{' || (len(frames) == 0) != (frame.Command == "") {
			return nil, fmt.Errorf("リプレイの手数%dに状態または操作がありません", len(frames))
		}
		frames = append(frames, frame)
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("リプレイに初期状態がありません")
	}
	return frames, nil
}
