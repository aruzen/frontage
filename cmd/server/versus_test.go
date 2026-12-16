package main

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"testing"
	"time"

	"frontage/internal/maingame"
	"frontage/pkg/network"
	"frontage/pkg/network/data"
	"frontage/pkg/network/game_api"
	"frontage/pkg/network/lobby_api"
)

func TestOnlineVersusThroughTCP(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serverDone := make(chan error, 1)
	go func() { serverDone <- serve(ctx, listener) }()
	t.Cleanup(func() {
		cancel()
		if err := <-serverDone; err != nil {
			t.Error(err)
		}
	})

	for _, tc := range []struct {
		name       string
		mode       maingame.Mode
		disconnect bool
	}{
		{"duel", maingame.Duel, false},
		{"siege", maingame.Siege, false},
		{"ctf", maingame.CTF, false},
		{"disconnect", maingame.Duel, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open := func() net.Conn {
				conn, err := net.Dial("tcp", listener.Addr().String())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = conn.Close() })
				return conn
			}
			players := [2]net.Conn{open(), open()}
			write := func(side int, packet network.Packet) {
				t.Helper()
				if err := players[side].SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
					t.Fatal(err)
				}
				if err := network.WriteFrame(players[side], packet); err != nil {
					t.Fatal(err)
				}
			}
			read := func(side int, tag network.PacketTag, dest any) {
				t.Helper()
				if err := players[side].SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
					t.Fatal(err)
				}
				packet, err := network.ReadFrame(players[side])
				if err != nil {
					t.Fatal(err)
				}
				if packet.Tag != tag {
					t.Fatalf("P%d received tag %d, want %d: %s", side+1, packet.Tag, tag, packet.Body)
				}
				if err := json.Unmarshal(packet.Body, dest); err != nil {
					t.Fatal(err)
				}
			}
			matchRequest := func(deck []string) lobby_api.WaitMatchMakePacket {
				return lobby_api.WaitMatchMakePacket{Type: data.PvP, Mode: tc.mode, Deck: deck}
			}
			write(0, matchRequest(slices.Repeat([]string{"invented_card"}, 14)))
			var rejected lobby_api.MatchRejectedPacket
			read(0, network.MATCH_REJECTED_PACKET_TAG, &rejected)
			if rejected.Error == "" {
				t.Fatal("server did not explain why it rejected the deck")
			}
			write(0, matchRequest(slices.Repeat([]string{"aether_radiance"}, 14)))
			// Use the repeat request to confirm P1 is queued before P2 joins.
			write(0, matchRequest(slices.Repeat([]string{"aether_radiance"}, 14)))
			read(0, network.MATCH_REJECTED_PACKET_TAG, &rejected)
			write(1, matchRequest(slices.Repeat([]string{"land_geo"}, 14)))
			var paired [2]lobby_api.CompleteMatchMakePacket
			var state [2]game_api.VersusStatePacket
			for side := range players {
				read(side, network.COMPLETE_MATCH_MAKE_PACKET_TAG, &paired[side])
				read(side, network.VERSUS_STATE_PACKET_TAG, &state[side])
				if state[side].Side != side || state[side].State.Seed != 0 || paired[side].MatchID != state[side].MatchID {
					t.Fatalf("invalid initial view for P%d", side+1)
				}
			}
			if paired[0].MatchID != paired[1].MatchID || len(state[1].State.Legal) != 0 {
				t.Fatal("players were not paired or the waiting player received legal commands")
			}

			sendCommand := func(side int, revision uint64, command string) {
				write(side, game_api.VersusCommandPacket{MatchID: paired[side].MatchID, Revision: revision, Command: command})
			}
			step := func(side int, command string) {
				t.Helper()
				if !slices.Contains(state[side].State.Legal, command) {
					t.Fatalf("P%d command %q missing from legal commands", side+1, command)
				}
				revision := state[side].Revision + 1
				sendCommand(side, state[side].Revision, command)
				for recipient := range players {
					read(recipient, network.VERSUS_STATE_PACKET_TAG, &state[recipient])
					if state[recipient].Revision != revision || state[recipient].Error != "" {
						t.Fatalf("P%d did not receive successful revision %d", recipient+1, revision)
					}
				}
			}
			sendCommand(1, 0, "leader 6")
			var outOfTurn game_api.VersusStatePacket
			read(1, network.VERSUS_STATE_PACKET_TAG, &outOfTurn)
			if outOfTurn.Error == "" || outOfTurn.Revision != 0 {
				t.Fatal("server accepted a leader selection out of turn")
			}
			step(0, "leader 1")
			step(1, "leader 6")
			for side, key := range []string{"aether_radiance", "land_geo"} {
				hand := state[side].State.Battle.Hand
				want := 5
				if side == 1 && (tc.mode == maingame.CTF || tc.mode == maingame.Duel) {
					want++ // the second player opens with one extra card
				}
				if len(hand) != want || slices.ContainsFunc(hand, func(card maingame.CardView) bool { return card.Key != key }) {
					t.Fatalf("P%d did not receive exclusively its submitted deck: %d cards", side+1, len(hand))
				}
			}
			if len(state[1].State.Legal) != 0 {
				t.Fatal("waiting player received the opponent's legal commands")
			}
			sendCommand(0, 1, "end")
			var stale game_api.VersusStatePacket
			read(0, network.VERSUS_STATE_PACKET_TAG, &stale)
			if stale.Error == "" || stale.Revision != 2 {
				t.Fatal("server accepted a command from a stale revision")
			}

			if tc.disconnect {
				if err := players[1].Close(); err != nil {
					t.Fatal(err)
				}
				read(0, network.VERSUS_STATE_PACKET_TAG, &state[0])
				if state[0].Winner == nil || *state[0].Winner != 0 || state[0].Reason != "opponent_disconnected" ||
					len(state[0].State.Legal) != 0 {
					t.Fatal("remaining player did not receive the disconnect result")
				}
				return
			}
			switch tc.mode {
			case maingame.Duel:
				for turn := 0; turn < 10 && state[0].Winner == nil; turn++ {
					if slices.Contains(state[0].State.Legal, "play 1 D1") {
						step(0, "play 1 D1")
					} else {
						step(0, "end")
						step(1, "end")
					}
				}
			case maingame.Siege, maingame.CTF:
				path := []string{"move A4 B4", "move B4 C4", "move C4 C3"}
				if tc.mode == maingame.CTF {
					path = []string{"move A6 B6", "move B6 B5", "move B5 B4", "move B4 B3", "move B3 B2", "move B2 B1"}
				}
				for i, action := range path {
					step(0, action)
					step(0, "end")
					if i < len(path)-1 {
						step(1, "end")
					}
				}
			}
			for side := range players {
				if state[side].Winner == nil || *state[side].Winner != 0 || state[side].State.Phase != maingame.EndedPhase {
					t.Fatalf("P%d did not receive the expected final result: %+v", side+1, state[side].Winner)
				}
			}
		})
	}
}
