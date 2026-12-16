package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"frontage/internal/maingame"
)

func playReplay(input, replay io.Reader, output io.Writer, jsonOutput bool) error {
	frames, err := maingame.ReadReplay(replay)
	if err != nil {
		return err
	}
	if jsonOutput {
		encoder := json.NewEncoder(output)
		for _, frame := range frames {
			if err := encoder.Encode(frame); err != nil {
				return err
			}
		}
		return nil
	}

	last := len(frames) - 1
	show := func(index int) error {
		frame := frames[index]
		var state maingame.State
		if err := json.Unmarshal(frame.State, &state); err != nil {
			return fmt.Errorf("リプレイの手数%dの状態を表示できません: %w", index, err)
		}
		if state.Phase == maingame.LeaderSelectPhase {
			if state.SelectSide == nil {
				return fmt.Errorf("リプレイの手数%dにリーダー選択の状態がありません", index)
			}
		} else if b := state.Battle; b == nil || b.Size < 1 || b.ActiveSide < 0 || b.ActiveSide >= len(state.Leaders) {
			return fmt.Errorf("リプレイの手数%dの盤面が無効です", index)
		}
		label := frame.Command
		if index == 0 {
			label = "記録開始時"
		}
		var screen strings.Builder
		fmt.Fprintf(&screen, "\nリプレイ %d/%d | %s\n", index, last, label)
		render(&screen, state, false)
		fmt.Fprintln(&screen, "next 次へ / prev 前へ / goto 手数 / state 再表示 / quit 終了")
		_, err := io.WriteString(output, screen.String())
		return err
	}
	index := 0
	if err := show(index); err != nil {
		return err
	}
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		args := strings.Fields(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		if len(args) == 0 {
			continue
		}
		var message string
		switch strings.ToLower(args[0]) {
		case "quit":
			return nil
		case "next":
			if index < last {
				index++
			} else {
				message = "最終手です"
			}
		case "prev":
			if index > 0 {
				index--
			} else {
				message = "記録開始時です"
			}
		case "goto":
			if len(args) == 2 {
				if step, err := strconv.Atoi(args[1]); err == nil && step >= 0 && step <= last {
					index = step
					break
				}
			}
			message = fmt.Sprintf("手数は0～%dです", last)
		case "state":
		default:
			message = "next / prev / goto 手数 / state / quit を指定してください"
		}
		if message != "" {
			if _, err := fmt.Fprintln(output, message); err != nil {
				return err
			}
			continue
		}
		if err := show(index); err != nil {
			return err
		}
	}
	return scanner.Err()
}
