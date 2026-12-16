package lobby_handler

import (
	"context"
	"encoding/json"
	"fmt"
	ndata "frontage/pkg/network/data"
	"frontage/pkg/network/lobby_api"
	"frontage/pkg/network/repository"
	"github.com/google/uuid"
	"log/slog"
)

type MatchMakeService interface {
	MatchMake(ctx context.Context, id uuid.UUID, packet lobby_api.WaitMatchMakePacket) error
}

type MatchMakeHandler struct {
	service   MatchMakeService
	matchRepo *repository.MatchRepository
}

func NewMatchMakeHandler(service MatchMakeService, matchRepo *repository.MatchRepository) *MatchMakeHandler {
	return &MatchMakeHandler{service: service, matchRepo: matchRepo}
}

func (h *MatchMakeHandler) ServePacket(id uuid.UUID, data []byte) error {
	return h.ServePacketContext(context.Background(), id, data)
}

func (h *MatchMakeHandler) ServePacketContext(ctx context.Context, id uuid.UUID, data []byte) error {
	var packet lobby_api.WaitMatchMakePacket
	if err := json.Unmarshal(data, &packet); err != nil {
		return err
	}
	switch packet.Type {
	case ndata.PvP, ndata.PvE:
	default:
		return fmt.Errorf("invalid match type: %d", packet.Type)
	}
	if h.matchRepo != nil {
		if _, found := h.matchRepo.FindByPlayerID(id); found && packet.Type != ndata.PvP {
			slog.Error("Already login", "playerID", id)
			return nil
		}
	}
	err := h.service.MatchMake(ctx, id, packet)
	if err != nil && packet.Type == ndata.PvP && ctx.Err() == nil {
		repository.SendPacket(id, lobby_api.MatchRejectedPacket{Error: err.Error()})
	}
	return err
}
