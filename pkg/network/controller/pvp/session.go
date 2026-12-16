package pvp

import (
	"context"
	"encoding/json"
	"errors"

	"frontage/internal/maingame"
	"frontage/pkg/network"
	"frontage/pkg/network/game_api"
	"frontage/pkg/network/lobby_api"
	"frontage/pkg/network/repository"

	"github.com/google/uuid"
)

type Participant struct {
	ID      uuid.UUID
	Context context.Context
	Input   *repository.BarrierGameChannel
}

type versusMatch struct {
	id       uuid.UUID
	game     *maingame.Game
	players  [2]Participant
	revision uint64
}

func RunMatch(id uuid.UUID, game *maingame.Game, players [2]Participant) {
	match := versusMatch{id: id, game: game, players: players}
	var connected [2]bool
	for side, player := range players {
		connected[side] = player.Context.Err() == nil &&
			repository.SendPacket(player.ID, lobby_api.CompleteMatchMakePacket{MatchID: id})
	}
	for side, alive := range connected {
		if !alive {
			if connected[1-side] {
				match.disconnect(side)
			}
			return
		}
	}
	if !match.broadcast() {
		return
	}
	for {
		select {
		case <-players[0].Context.Done():
			match.disconnect(0)
			return
		case <-players[1].Context.Done():
			match.disconnect(1)
			return
		case packet, ok := <-players[0].Input.Chan:
			if !ok {
				match.disconnect(0)
				return
			}
			if !match.command(0, packet) {
				return
			}
		case packet, ok := <-players[1].Input.Chan:
			if !ok {
				match.disconnect(1)
				return
			}
			if !match.command(1, packet) {
				return
			}
		}
	}
}

func (m *versusMatch) state(side int) game_api.VersusStatePacket {
	state := m.game.OnlineState(side)
	packet := game_api.VersusStatePacket{MatchID: m.id, Side: side, Revision: m.revision, State: state}
	if state.Phase == maingame.EndedPhase {
		winner := state.Battle.Winner
		packet.Winner = &winner
		packet.Reason = "finished"
	}
	return packet
}

func (m *versusMatch) send(side int, packet game_api.VersusStatePacket) bool {
	player := m.players[side]
	return player.Context.Err() == nil && repository.SendPacket(player.ID, packet)
}

func (m *versusMatch) disconnect(side int) {
	winner := 1 - side
	packet := m.state(winner)
	packet.Winner = &winner
	packet.Reason = "opponent_disconnected"
	packet.State.Legal = []string{}
	m.send(winner, packet)
}

func (m *versusMatch) broadcast() bool {
	finished := false
	for side := range m.players {
		packet := m.state(side)
		finished = packet.Winner != nil
		if !m.send(side, packet) {
			if !finished {
				m.disconnect(side)
				return false
			}
		}
	}
	return !finished
}

func (m *versusMatch) command(side int, packet network.UnsolvedPacket) bool {
	err := m.apply(side, packet)
	if err == nil {
		m.revision++
		return m.broadcast()
	}
	response := m.state(side)
	response.Error = err.Error()
	if !m.send(side, response) {
		m.disconnect(side)
		return false
	}
	return true
}

func (m *versusMatch) apply(side int, packet network.UnsolvedPacket) error {
	if packet.Tag != network.VERSUS_COMMAND_PACKET_TAG {
		return errors.New("対戦コマンドのパケットが必要です")
	}
	var command game_api.VersusCommandPacket
	if err := json.Unmarshal(packet.Body, &command); err != nil {
		return errors.New("対戦コマンドを読み込めません")
	}
	if command.MatchID != m.id || command.Revision != m.revision {
		return errors.New("操作時の対戦状態が古くなっています")
	}
	return m.game.ApplyOnline(side, command.Command)
}
