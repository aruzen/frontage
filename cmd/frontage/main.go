package main

import (
	"bufio"
	"encoding/json"
	"errors"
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
	mode := flag.String("mode", "story", "story / duel / siege / ctf")
	seed := flag.Int64("seed", 42, "ランと山札のシード")
	jsonOutput := flag.Bool("json", false, "状態を1行ずつJSONで出力")
	generated := flag.Bool("generated-cards", false, "CTFの両デッキを学習用の生成カードで組む")
	recordPath := flag.String("record", "", "プレイを指定のリプレイファイルに記録")
	replayPath := flag.String("replay", "", "指定のリプレイファイルを再生")
	connect := flag.String("connect", "", "対戦サーバーのアドレス")
	tlsEnabled := flag.Bool("tls", false, "対戦サーバーへTLSで接続")
	deckPath := flag.String("deck", "", "オンライン対戦に送るデッキJSONまたはストーリーのリプレイ")
	starterDeck := flag.Int("starter-deck", 0, "リーダー番号に対応するデッキのカードキーをJSONで出力")
	versusAI := flag.Bool("ai", false, "学習済みモデルのAIと対戦（duel / ctf）")
	aiModel := flag.String("ai-model", "", "AIのモデル（既定は rl/models/<mode>.safetensors）")
	aiSide := flag.Int("ai-side", 2, "AIが操作する陣営（1 = 先手、2 = 後手）")
	aiLeader := flag.Int("ai-leader", 0, "AIのリーダー番号（0 はシードから無作為に選ぶ）")
	flag.Parse()
	var rules maingame.Rules
	if *generated {
		config := maingame.DefaultCardGeneration()
		rules.CardGeneration = &config
	}
	run := func() error {
		if *starterDeck != 0 {
			deck, err := maingame.StarterDeck(*starterDeck)
			if err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(deck)
		}
		aiFlags := *versusAI || *aiModel != ""
		if *connect != "" {
			if *recordPath != "" || *replayPath != "" || *generated || aiFlags {
				return fmt.Errorf("-connect は -record、-replay、-generated-cards、-ai と同時に指定できません")
			}
			return runOnline(os.Stdin, os.Stdout, *connect, *tlsEnabled, maingame.Mode(*mode), *deckPath, *jsonOutput)
		}
		if *deckPath != "" || *tlsEnabled {
			return fmt.Errorf("-deck と -tls は -connect と組み合わせてください")
		}
		var ai *computer
		if aiFlags {
			if *replayPath != "" {
				return fmt.Errorf("-ai と -replay は同時に指定できません")
			}
			var err error
			if ai, err = newComputer(maingame.Mode(*mode), *aiModel, *aiSide, *aiLeader, *seed); err != nil {
				return err
			}
		}
		return runCLI(maingame.Mode(*mode), *seed, rules, *jsonOutput, *recordPath, *replayPath, ai)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCLI(mode maingame.Mode, seed int64, rules maingame.Rules, jsonOutput bool, recordPath, replayPath string, ai *computer) error {
	if replayPath != "" {
		if recordPath != "" {
			return fmt.Errorf("-record と -replay は同時に指定できません")
		}
		file, err := os.Open(replayPath)
		if err != nil {
			return err
		}
		defer file.Close()
		return playReplay(os.Stdin, file, os.Stdout, jsonOutput)
	}
	game, err := maingame.NewWithRules(mode, seed, rules)
	if err != nil {
		return err
	}
	if ai != nil {
		if leaders := len(game.Snapshot().LeaderChoices); ai.leader < 0 || ai.leader > leaders {
			return fmt.Errorf("-ai-leader は0から%dの番号にしてください", leaders)
		}
	}
	if recordPath == "" {
		return run(os.Stdin, os.Stdout, game, jsonOutput, nil, ai)
	}
	file, err := os.OpenFile(recordPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if err != nil {
		return err
	}
	runErr := run(os.Stdin, os.Stdout, game, jsonOutput, file, ai)
	return errors.Join(runErr, file.Close())
}

// computerMove is a JSON output line for a command the computer played.
type computerMove struct {
	AI string `json:"ai"`
	maingame.Response
}

func run(input io.Reader, output io.Writer, game *maingame.Game, jsonOutput bool, record io.Writer, ai *computer) error {
	encoder := json.NewEncoder(output)
	// Against the computer, the player only ever sees their own hand.
	view := func(response maingame.Response) maingame.Response {
		if ai != nil {
			state := game.StateFor(1 - ai.side)
			response.State = &state
		}
		return response
	}
	show := func(response maingame.Response) error {
		response = view(response)
		if jsonOutput {
			return encoder.Encode(response)
		}
		if response.Error != "" {
			fmt.Fprintln(output, response.Error)
		}
		render(output, *response.State, true)
		return nil
	}
	initial := game.Status()
	var recorder *maingame.ReplayRecorder
	if record != nil {
		var err error
		recorder, err = maingame.NewReplayRecorder(record, initial.State)
		if err != nil {
			return err
		}
	}
	// play lets the computer act until the next decision is the player's.
	play := func() error {
		for {
			command, ok, err := ai.next(game)
			if err != nil || !ok {
				return err
			}
			response := game.Execute(command)
			if !response.OK {
				return fmt.Errorf("AIの操作 %q が失敗しました: %s", command, response.Error)
			}
			if recorder != nil {
				if err := recorder.Record(command, response.State); err != nil {
					return err
				}
			}
			if jsonOutput {
				if err := encoder.Encode(computerMove{AI: command, Response: view(response)}); err != nil {
					return err
				}
				continue
			}
			note := ""
			if leader := response.State.Leaders[ai.side]; strings.HasPrefix(command, "leader") && leader != nil {
				note = "（" + leader.Name + "）"
			}
			fmt.Fprintf(output, "AI(P%d) > %s%s\n", ai.side+1, command, note)
		}
	}
	if ai == nil || jsonOutput {
		if err := show(initial); err != nil {
			return err
		}
	}
	if ai != nil {
		if !jsonOutput {
			fmt.Fprintf(output, "AI（%s）がP%dを操作します。あなたはP%dです。\n", ai.path, ai.side+1, 2-ai.side)
		}
		if err := play(); err != nil {
			return err
		}
		if !jsonOutput {
			if err := show(game.Status()); err != nil {
				return err
			}
		}
	}
	scanner := bufio.NewScanner(input)
	firstLine := true
	var err error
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
			response := game.Execute(line)
			if recorder != nil && response.OK {
				if err := recorder.Record(line, response.State); err != nil {
					return err
				}
			}
			if ai == nil || !response.OK {
				err = show(response)
				break
			}
			if jsonOutput {
				if err := show(response); err != nil {
					return err
				}
			}
			if err := play(); err != nil {
				return err
			}
			if !jsonOutput {
				err = show(game.Status())
			}
		}
		if err != nil {
			return err
		}
	}
	return scanner.Err()
}

func render(out io.Writer, state maingame.State, live bool) {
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
		if live {
			fmt.Fprintln(out, "leader 番号")
		}
		return
	}
	b := state.Battle
	objective := map[string]string{
		"eliminate": "殲滅戦", "siege": "攻城戦", "boss": "ボス戦", "ctf": "CTF",
		"duel": "1対1", "assault": "対人攻城戦",
	}[b.Objective]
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
		if leader := state.Leaders[b.ActiveSide]; live && leader != nil && leader.Active {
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
		if live {
			fmt.Fprintln(out, "legal で合法手を表示")
		}
	case maingame.RewardPhase, maingame.MerchantPhase:
		for i, card := range state.Choices {
			fmt.Fprintf(out, "%d. %s\n", i+1, describeCard(card))
		}
		if state.Phase == maingame.MerchantPhase {
			fmt.Fprintf(out, "金貨%d", state.Gold)
			if live {
				fmt.Fprint(out, " | buy 番号 / remove 番号 / leave")
			}
			fmt.Fprintln(out)
			for i, card := range state.Deck {
				fmt.Fprintf(out, "デッキ %d. %s\n", i+1, describeCard(card))
			}
		} else if live {
			fmt.Fprintln(out, "reward 番号 / skip")
		}
	case maingame.BranchPhase:
		if live {
			fmt.Fprintln(out, "merchant 商人へ / pray 祈りを選ぶ")
		} else {
			fmt.Fprintln(out, "進路選択")
		}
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
		stats := fmt.Sprintf("攻撃%d HP%d", card.ATK, card.HP)
		if card.Range > 1 {
			stats += fmt.Sprintf(" 射程%d", card.Range)
		}
		details = append(details, stats)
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
