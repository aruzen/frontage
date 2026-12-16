package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"frontage/internal/maingame"
	"frontage/pkg/network"
	"frontage/pkg/network/data"
	"frontage/pkg/network/game_api"
	"frontage/pkg/network/lobby_api"
)

func loadMatchDeck(path string) ([]string, error) {
	if path == "" {
		return nil, fmt.Errorf("-deck にデッキファイルを指定してください")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	input := bufio.NewReader(file)
	// PowerShell's UTF-8 redirection may emit a BOM.
	if bom, _ := input.Peek(3); bytes.Equal(bom, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = input.Discard(3)
	}
	var deck []string
	decoder := json.NewDecoder(input)
	var first json.RawMessage
	if err := decoder.Decode(&first); err != nil {
		return nil, err
	}
	if len(first) > 0 && first[0] == '[' {
		if err := json.Unmarshal(first, &deck); err != nil {
			return nil, err
		}
	} else {
		recording := io.MultiReader(bytes.NewReader(first), decoder.Buffered(), input)
		frames, err := maingame.ReadReplay(recording)
		if err != nil {
			return nil, fmt.Errorf("ストーリーのリプレイを読み込めません: %w", err)
		}
		var state maingame.State
		if err := json.Unmarshal(frames[len(frames)-1].State, &state); err != nil {
			return nil, err
		}
		if state.Mode != maingame.Story {
			return nil, fmt.Errorf("ストーリーのリプレイを指定してください")
		}
		for _, card := range state.Deck {
			deck = append(deck, card.Key)
		}
	}
	return deck, maingame.ValidateMatchDeck(deck)
}

func runOnline(input io.Reader, output io.Writer, addr string, useTLS bool, mode maingame.Mode, path string, jsonOutput bool) error {
	if !mode.IsVersus() {
		return fmt.Errorf("-mode に duel、siege、ctf のいずれかを指定してください")
	}
	deck, err := loadMatchDeck(path)
	if err != nil {
		return err
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	var conn net.Conn
	if useTLS {
		conn, err = tls.DialWithDialer(&dialer, "tcp", addr, &tls.Config{MinVersion: tls.VersionTLS12})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := writeOnline(conn, lobby_api.WaitMatchMakePacket{Type: data.PvP, Mode: mode, Deck: deck}); err != nil {
		return err
	}
	if !jsonOutput {
		fmt.Fprintln(output, "対戦相手を待っています。quit で終了します。")
	}
	return playOnline(input, output, conn, jsonOutput)
}

func writeOnline(conn net.Conn, packet network.Packet) error {
	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	return network.WriteFrame(conn, packet)
}

func playOnline(input io.Reader, output io.Writer, conn net.Conn, jsonOutput bool) error {
	commands := make(chan string)
	packets := make(chan network.UnsolvedPacket)
	readErrors := make(chan error, 1)
	inputErrors := make(chan error, 1)
	done := make(chan struct{})
	defer close(done)
	go func() {
		scanner := bufio.NewScanner(input)
		for scanner.Scan() {
			select {
			case commands <- strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff")):
			case <-done:
				return
			}
		}
		inputErrors <- scanner.Err()
	}()
	go func() {
		for {
			packet, err := network.ReadFrame(conn)
			if err != nil {
				readErrors <- err
				return
			}
			select {
			case packets <- packet:
			case <-done:
				return
			}
		}
	}()

	encoder := json.NewEncoder(output)
	var state *game_api.VersusStatePacket
	pending := false
	for {
		select {
		case err := <-inputErrors:
			return err
		case err := <-readErrors:
			return fmt.Errorf("対戦サーバーとの接続が終了しました: %w", err)
		case frame := <-packets:
			switch frame.Tag {
			case network.MATCH_REJECTED_PACKET_TAG:
				var message lobby_api.MatchRejectedPacket
				if err := json.Unmarshal(frame.Body, &message); err != nil {
					return err
				}
				return fmt.Errorf("対戦を開始できません: %s", message.Error)
			case network.VERSUS_STATE_PACKET_TAG:
				var packet game_api.VersusStatePacket
				if err := json.Unmarshal(frame.Body, &packet); err != nil {
					return err
				}
				state, pending = &packet, false
				if jsonOutput {
					if err := encoder.Encode(packet); err != nil {
						return err
					}
				} else {
					fmt.Fprintf(output, "\nオンライン対戦 | あなたはP%d\n", packet.Side+1)
					if packet.Error != "" {
						fmt.Fprintln(output, packet.Error)
					}
					render(output, packet.State, len(packet.State.Legal) > 0)
					if packet.Reason == "opponent_disconnected" {
						fmt.Fprintln(output, "相手が切断したため勝利しました。")
					}
				}
				if packet.Winner != nil {
					return nil
				}
			}
		case line := <-commands:
			switch strings.ToLower(line) {
			case "quit":
				return nil
			case "", "state", "legal":
				if state != nil {
					if strings.EqualFold(line, "legal") {
						if jsonOutput {
							if err := encoder.Encode(state.State.Legal); err != nil {
								return err
							}
						} else {
							fmt.Fprintln(output, strings.Join(state.State.Legal, " / "))
						}
					} else if jsonOutput {
						if err := encoder.Encode(state); err != nil {
							return err
						}
					} else {
						render(output, state.State, len(state.State.Legal) > 0)
					}
				}
			default:
				if state == nil || len(state.State.Legal) == 0 || pending {
					if jsonOutput {
						if err := encoder.Encode(map[string]string{"error": "自分の操作順までお待ちください。"}); err != nil {
							return err
						}
					} else {
						fmt.Fprintln(output, "自分の操作順までお待ちください。")
					}
					continue
				}
				if err := writeOnline(conn, game_api.VersusCommandPacket{
					MatchID: state.MatchID, Revision: state.Revision, Command: line,
				}); err != nil {
					return err
				}
				pending = true
			}
		}
	}
}
