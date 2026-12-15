package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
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
	show := func(response maingame.Response) error {
		if jsonOutput {
			return encoder.Encode(response)
		}
		if response.Error != "" {
			fmt.Fprintln(output, response.Error)
		}
		render(output, *response.State)
		return nil
	}
	if err := show(game.Status()); err != nil {
		return err
	}
	scanner := bufio.NewScanner(input)
	firstLine := true
	for scanner.Scan() {
		line := scanner.Text()
		if firstLine {
			line = strings.TrimPrefix(line, "\ufeff")
			firstLine = false
		}
		line = strings.TrimSpace(line)
		switch strings.ToLower(line) {
		case "quit":
			return nil
		case "", "state":
			err = show(game.Status())
		case "legal":
			legal := game.Snapshot().Legal
			if jsonOutput {
				err = encoder.Encode(legal)
			} else {
				fmt.Fprintln(output, strings.Join(legal, " / "))
			}
		default:
			err = show(game.Execute(line))
		}
		if err != nil {
			return err
		}
	}
	return scanner.Err()
}

func render(out io.Writer, state maingame.State) {
	if state.Phase == maingame.LeaderSelectPhase {
		fmt.Fprintf(out, "\nP%d リーダーを選択\n", *state.SelectSide+1)
		fmt.Fprintln(out, "リーダーは自分の土地にのみ移動できます。")
		for i, leader := range state.LeaderChoices {
			kind := "常時"
			if leader.Active {
				kind = "発動"
			}
			fmt.Fprintf(out, "%d. %s (%s) | %s・%s %s\n", i+1, leader.Name, leader.Material, kind, leader.SkillName, leader.Description)
			names := make([]string, 0, len(leader.StarterCards))
			for _, card := range leader.StarterCards {
				names = append(names, card.Name)
			}
			fmt.Fprintf(out, "   初期デッキ %s\n", strings.Join(names, "・"))
		}
		fmt.Fprintln(out, "leader 番号")
		return
	}
	b := state.Battle
	objective := map[string]string{"eliminate": "殲滅戦", "siege": "攻城戦", "boss": "ボス戦", "ctf": "CTF"}[b.Objective]
	fmt.Fprintf(out, "\n%s %d×%d | 手番 %d | プレイヤー %d\n", objective, b.Size, b.Size, b.Turn, b.ActiveSide+1)
	for i, player := range b.Players {
		balance := formatMaterials(player.Materials, "なし")
		fmt.Fprintf(out, "P%d 資材 %s | 手札%d 山札%d\n", i+1, balance, player.HandCount, player.DeckCount)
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
			content += fmt.Sprintf(" P%d土地 %s+%d", cell.Land.Side+1, cell.Land.Material, cell.Land.Income)
		}
		fmt.Fprintf(out, "[%s %s] ", cell.Position, content)
		if (i+1)%b.Size == 0 {
			fmt.Fprintln(out)
		}
	}
	switch state.Phase {
	case maingame.BattlePhase:
		if leader := state.Leaders[b.ActiveSide]; leader != nil && leader.Active {
			for _, cell := range b.Cells {
				if cell.Piece != nil && cell.Piece.Side == b.ActiveSide && cell.Piece.Key == string(leader.Key) {
					fmt.Fprintf(out, "%s | skill %s %s", leader.SkillName, cell.Position, leader.Skill)
					if leader.Target {
						fmt.Fprint(out, " 対象")
					}
					fmt.Fprintln(out)
					break
				}
			}
		}
		fmt.Fprintf(out, "P%dの手札\n", b.HandSide+1)
		for i, card := range b.Hand {
			fmt.Fprintf(out, "%d. %s\n", i+1, describeCard(card))
		}
		fmt.Fprintln(out, "legal で合法手を表示")
	case maingame.RewardPhase, maingame.MerchantPhase:
		for i, card := range state.Choices {
			fmt.Fprintf(out, "%d. %s\n", i+1, describeCard(card))
		}
		if state.Phase == maingame.MerchantPhase {
			fmt.Fprintf(out, "金貨%d | buy 番号 / remove 番号 / leave\n", state.Gold)
			for i, card := range state.Deck {
				fmt.Fprintf(out, "デッキ %d. %s\n", i+1, describeCard(card))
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

func formatMaterials(amounts map[string]int, empty string) string {
	if len(amounts) == 0 {
		return empty
	}
	parts := make([]string, 0, len(amounts))
	for _, material := range slices.Sorted(maps.Keys(amounts)) {
		parts = append(parts, fmt.Sprintf("%s×%d", material, amounts[material]))
	}
	return strings.Join(parts, " + ")
}

func describeCard(card maingame.CardView) string {
	details := []string{formatMaterials(card.MaterialCost, "無料")}
	if len(card.RequiredLands) > 0 {
		details = append(details, "必要な土地 "+strings.Join(card.RequiredLands, "・"))
	}
	switch card.Kind {
	case "land":
		details = append(details, fmt.Sprintf("自分の手番ごとに %s+%d", card.Produces, card.Value))
	case "unit":
		details = append(details, fmt.Sprintf("攻撃%d HP%d", card.ATK, card.HP))
	case "damage":
		details = append(details, fmt.Sprintf("%dダメージ", card.Value))
	case "heal":
		details = append(details, fmt.Sprintf("HP%d回復", card.Value))
	case "teleport":
		details = append(details, "味方を転移")
	case "draw":
		details = append(details, fmt.Sprintf("カードを最大%d枚引く（座標不要）", card.Value))
	case "refresh":
		details = append(details, "行動済みの味方を再行動可能にする")
	}
	for _, step := range card.Effects {
		target := "選んだ味方の駒"
		switch step.Target {
		case "selected_ally_unit":
			target = "選んだ味方ユニット"
		case "selected_enemy_piece":
			target = "選んだ敵の駒"
		case "casting_unit":
			target = "発動元のユニット"
		case "own_core":
			target = "自軍のコア"
		}
		switch step.Effect {
		case "heal":
			details = append(details, fmt.Sprintf("%sのHPを%d回復", target, step.Amount))
		case "damage":
			details = append(details, fmt.Sprintf("%sに%dダメージ", target, step.Amount))
		case "draw":
			details = append(details, fmt.Sprintf("カードを最大%d枚引く", step.Amount))
		case "move":
			details = append(details, "発動元のユニットを転移")
		case "increase_attack":
			details = append(details, fmt.Sprintf("%sの攻撃力を%d上げる", target, step.Amount))
		case "refresh":
			details = append(details, fmt.Sprintf("%sを再行動可能にする", target))
		}
	}
	return card.Name + " (" + strings.Join(details, " | ") + ")"
}
