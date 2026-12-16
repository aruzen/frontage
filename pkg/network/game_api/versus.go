package game_api

import (
	"frontage/internal/maingame"
	"frontage/pkg/network"

	"github.com/google/uuid"
)

type VersusCommandPacket struct {
	MatchID  uuid.UUID `json:"match_id"`
	Revision uint64    `json:"revision"`
	Command  string    `json:"command"`
}

func (VersusCommandPacket) PacketTag() network.PacketTag { return network.VERSUS_COMMAND_PACKET_TAG }

type VersusStatePacket struct {
	MatchID  uuid.UUID      `json:"match_id"`
	Revision uint64         `json:"revision"`
	Side     int            `json:"side"`
	State    maingame.State `json:"state"`
	Error    string         `json:"error,omitempty"`
	Winner   *int           `json:"winner,omitempty"`
	Reason   string         `json:"reason,omitempty"`
}

func (VersusStatePacket) PacketTag() network.PacketTag { return network.VERSUS_STATE_PACKET_TAG }
