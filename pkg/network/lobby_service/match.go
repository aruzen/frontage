package lobby_service

import (
	"context"
	"encoding/binary"
	"errors"
	"frontage/internal/maingame"
	"frontage/pkg/network/controller/pve"
	"frontage/pkg/network/controller/pvp"
	"frontage/pkg/network/data"
	"frontage/pkg/network/lobby_api"
	"frontage/pkg/network/repository"
	"github.com/google/uuid"
	"sync"
)

type MatchMakeService struct {
	matchRepo *repository.MatchRepository
	pveRepos  pve.RequireContents
	mu        sync.Mutex
	waiting   map[maingame.Mode]queuedPlayer
}

type queuedPlayer struct {
	pvp.Participant
	deck []string
}

func NewMatchMakeService(matchRepo *repository.MatchRepository, pve pve.RequireContents) *MatchMakeService {
	return &MatchMakeService{matchRepo: matchRepo, pveRepos: pve, waiting: make(map[maingame.Mode]queuedPlayer)}
}

func (m *MatchMakeService) MatchMake(ctx context.Context, id uuid.UUID, packet lobby_api.WaitMatchMakePacket) error {
	switch packet.Type {
	case data.PvE:
		channel := repository.GetGameChannel(id)
		if channel == nil || channel.Chan == nil {
			return errors.New("game channel not found")
		}
		m.mu.Lock()
		if channel.Living.Load() || m.isWaiting(id) {
			m.mu.Unlock()
			return errors.New("すでに試合中または対戦待機中です")
		}
		matchID := uuid.New()
		if m.matchRepo != nil {
			m.matchRepo.Insert(matchID, id, uuid.Nil)
		}
		channel.Living.Store(true)
		m.mu.Unlock()
		if !repository.SendPacket(id, lobby_api.CompleteMatchMakePacket{MatchID: matchID}) {
			m.releaseMatch(matchID, channel)
			return errors.New("failed to send match confirmation")
		}
		go func() {
			defer m.releaseMatch(matchID, channel)
			pve.Game(ctx, m.pveRepos, id, pve.DefaultGameInfo())
		}()
		return nil
	case data.PvP:
		return m.joinVersus(ctx, id, packet)
	}
	return errors.New("unknown match type")
}

// The caller holds m.mu.
func (m *MatchMakeService) isWaiting(id uuid.UUID) bool {
	for _, player := range m.waiting {
		if player.ID == id {
			return true
		}
	}
	return false
}

func (m *MatchMakeService) CancelWaiting(id uuid.UUID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for mode, player := range m.waiting {
		if player.ID == id {
			delete(m.waiting, mode)
			return
		}
	}
}

func (m *MatchMakeService) joinVersus(ctx context.Context, id uuid.UUID, packet lobby_api.WaitMatchMakePacket) error {
	if !packet.Mode.IsVersus() {
		return errors.New("対戦モードは duel、siege、ctf のいずれかを指定してください")
	}
	if err := maingame.ValidateMatchDeck(packet.Deck); err != nil {
		return err
	}
	channel := repository.GetGameChannel(id)
	if channel == nil || channel.Chan == nil || ctx.Err() != nil {
		return errors.New("対戦用の接続がありません")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if channel.Living.Load() || m.isWaiting(id) {
		return errors.New("すでに試合中または対戦待機中です")
	}
	player := queuedPlayer{Participant: pvp.Participant{ID: id, Context: ctx, Input: channel}, deck: packet.Deck}
	opponent, waiting := m.waiting[packet.Mode]
	if !waiting || opponent.Context.Err() != nil {
		m.waiting[packet.Mode] = player
		return nil
	}

	random := uuid.New()
	game, err := maingame.NewOnlineMatch(packet.Mode, int64(binary.LittleEndian.Uint64(random[:8])),
		[2][]string{opponent.deck, player.deck})
	if err != nil {
		return err
	}
	delete(m.waiting, packet.Mode)
	matchID := uuid.New()
	if m.matchRepo != nil {
		m.matchRepo.Insert(matchID, opponent.ID, player.ID)
	}
	players := [2]pvp.Participant{opponent.Participant, player.Participant}
	for _, participant := range players {
		participant.Input.Living.Store(true)
	}
	go func() {
		defer m.releaseMatch(matchID, opponent.Input, player.Input)
		pvp.RunMatch(matchID, game, players)
	}()
	return nil
}

func (m *MatchMakeService) releaseMatch(id uuid.UUID, channels ...*repository.BarrierGameChannel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.matchRepo != nil {
		m.matchRepo.Remove(id)
	}
	for _, channel := range channels {
		channel.Living.Store(false)
	}
}
