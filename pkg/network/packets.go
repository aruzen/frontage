package network

type PacketTag uint16

// PacketTag の上位 2bit をカテゴリ判定に使う前提。
// 新しいタグ追加時は <<14 を維持すること。
type Packet interface {
	PacketTag() PacketTag
}

type PacketHeader struct {
	PacketTag PacketTag
}

type UnsolvedPacket struct {
	Tag  PacketTag
	Body []byte
}

const (
	SystemPacketFlag PacketTag = iota
	LobbyPacketFlag
	GamePacketFlag
)

const (
	WAIT_MATCH_MAKE_PACKET_TAG PacketTag = iota + LobbyPacketFlag<<14
	COMPLETE_MATCH_MAKE_PACKET_TAG
	MATCH_REJECTED_PACKET_TAG
)

const (
	ACT_EVENT_PACKET_TAG PacketTag = iota + GamePacketFlag<<14
	GAME_INITIALIZE_PACKET_TAG
	OPPONENT_PLAYER_INITIALIZE_PACKET_TAG
	MY_DECK_UPLOAD_PACKET_TAG
	TURN_START_PACKET_TAG
	TURN_END_PACKET_TAG
	TURN_PASS_PACKET_TAG
	ACT_PIECE_SKILL_PACKET_TAG
	ACT_STRUCTURE_SKILL_PACKET_TAG
	PLAY_CARD_PACKET_TAG
	DRAW_PHASE_PACKET_TAG
	SYNC_PACKET_TAG
	VERSUS_COMMAND_PACKET_TAG
	VERSUS_STATE_PACKET_TAG
)
