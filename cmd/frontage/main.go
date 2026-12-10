package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"frontage/internal/maingame"
)

func main() {
	mode := flag.String("mode", "story", "story または ctf")
	seed := flag.Int64("seed", 42, "ランと山札のシード")
	jsonOutput := flag.Bool("json", false, "状態を1行ずつJSONで出力")
	flag.Parse()
	if err := run(os.Stdin, os.Stdout, maingame.Mode(*mode), *seed, *jsonOutput); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(input io.Reader, output io.Writer, mode maingame.Mode, seed int64, jsonOutput bool) error {
	game, err := maingame.New(mode, seed)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	show := func(message string) error {
		state := game.Snapshot()
		if jsonOutput {
			return encoder.Encode(struct {
				OK    bool           `json:"ok"`
				Error string         `json:"error,omitempty"`
				State maingame.State `json:"state"`
			}{message == "", message, state})
		}
		if message != "" {
			fmt.Fprintln(output, message)
		}
		render(output, state)
		return nil
	}
	if err := show(""); err != nil {
		return err
	}
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch strings.ToLower(line) {
		case "quit":
			return nil
		case "", "state":
			err = show("")
		case "legal":
			legal := game.Snapshot().Legal
			if jsonOutput {
				err = encoder.Encode(legal)
			} else {
				fmt.Fprintln(output, strings.Join(legal, " / "))
			}
		default:
			command, failure := maingame.ParseCommand(line)
			if failure == nil {
				failure = game.Apply(command)
			}
			message := ""
			if failure != nil {
				message = failure.Error()
			}
			err = show(message)
		}
		if err != nil {
			return err
		}
	}
	return scanner.Err()
}

func render(out io.Writer, state maingame.State) {
	b := state.Battle
	objective := map[string]string{"eliminate": "殲滅戦", "siege": "攻城戦", "boss": "ボス戦", "ctf": "CTF"}[b.Objective]
	fmt.Fprintf(out, "\n%s %d×%d | 手番 %d | プレイヤー %d\n", objective, b.Size, b.Size, b.Turn, b.ActiveSide+1)
	for i, player := range b.Players {
		fmt.Fprintf(out, "P%d 資材%d 手札%d 山札%d\n", i+1, player.Supply, player.HandCount, player.DeckCount)
	}
	for i, cell := range b.Cells {
		content := "・"
		switch {
		case cell.Blocked:
			content = "×"
		case cell.Wall != nil:
			content = fmt.Sprintf("P%d防壁%d", cell.Wall.Side+1, cell.Wall.HP)
		case cell.Piece != nil:
			content = fmt.Sprintf("P%d%s%d", cell.Piece.Side+1, cell.Piece.Name, cell.Piece.HP)
			if cell.Castle {
				content += " 城"
			}
		case cell.Castle:
			content = "城"
		}
		if cell.Land != nil {
			content += fmt.Sprintf(" 土地%d:+%d", cell.Land.Side+1, cell.Land.Income)
		}
		fmt.Fprintf(out, "[%s %s] ", cell.Position, content)
		if (i+1)%b.Size == 0 {
			fmt.Fprintln(out)
		}
	}
	switch state.Phase {
	case maingame.BattlePhase:
		fmt.Fprintf(out, "P%dの手札\n", b.HandSide+1)
		for i, card := range b.Hand {
			fmt.Fprintf(out, "%d. %s (%d資材)\n", i+1, card.Name, card.Cost)
		}
		fmt.Fprintln(out, "legal で合法手を表示")
	case maingame.RewardPhase, maingame.MerchantPhase:
		for i, card := range state.Choices {
			fmt.Fprintf(out, "%d. %s\n", i+1, card.Name)
		}
		if state.Phase == maingame.MerchantPhase {
			fmt.Fprintf(out, "金貨%d | buy 番号 / remove 番号 / leave\n", state.Gold)
			for i, card := range state.Deck {
				fmt.Fprintf(out, "デッキ %d. %s\n", i+1, card.Name)
			}
		} else {
			fmt.Fprintln(out, "reward 番号 / skip")
		}
	case maingame.BranchPhase:
		fmt.Fprintln(out, "merchant 商人へ / pray 祈りを選ぶ")
	case maingame.WonPhase:
		fmt.Fprintln(out, "ラン勝利")
	case maingame.LostPhase:
		fmt.Fprintln(out, "ラン敗北")
	case maingame.EndedPhase:
		if b.Winner == 2 {
			fmt.Fprintln(out, "引き分け")
		} else {
			fmt.Fprintf(out, "プレイヤー %d の勝利\n", b.Winner+1)
		}
	}
}
