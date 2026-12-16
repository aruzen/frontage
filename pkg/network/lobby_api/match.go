package lobby_api

import (
	"frontage/internal/maingame"
	"frontage/pkg/network"
	"frontage/pkg/network/data"
	"github.com/google/uuid"
)

type WaitMatchMakePacket struct {
	Type data.MatchType
	Mode maingame.Mode `json:",omitempty"`
	Deck []string      `json:",omitempty"`
}

type CompleteMatchMakePacket struct {
	MatchID uuid.UUID
}

type MatchRejectedPacket struct {
	Error string `json:"error"`
}

func (MatchRejectedPacket) PacketTag() network.PacketTag {
	return network.MATCH_REJECTED_PACKET_TAG
}

func (p WaitMatchMakePacket) PacketTag() network.PacketTag {
	return network.WAIT_MATCH_MAKE_PACKET_TAG
}

func (p CompleteMatchMakePacket) PacketTag() network.PacketTag {
	return network.COMPLETE_MATCH_MAKE_PACKET_TAG
}
