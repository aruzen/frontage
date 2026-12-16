package network

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
)

const MaxFrameBodySize = 1 << 20

func ReadFrame(reader io.Reader) (UnsolvedPacket, error) {
	var header [6]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return UnsolvedPacket{}, err
	}
	size := binary.LittleEndian.Uint32(header[2:])
	if size > MaxFrameBodySize {
		return UnsolvedPacket{}, fmt.Errorf("packet body exceeds %d bytes", MaxFrameBodySize)
	}
	packet := UnsolvedPacket{Tag: PacketTag(binary.LittleEndian.Uint16(header[:2])), Body: make([]byte, size)}
	_, err := io.ReadFull(reader, packet.Body)
	return packet, err
}

func WriteFrame(writer io.Writer, packet Packet) error {
	body, err := json.Marshal(packet)
	if err != nil {
		return err
	}
	if len(body) > MaxFrameBodySize {
		return fmt.Errorf("packet body exceeds %d bytes", MaxFrameBodySize)
	}
	frame := make([]byte, 6, 6+len(body))
	binary.LittleEndian.PutUint16(frame[:2], uint16(packet.PacketTag()))
	binary.LittleEndian.PutUint32(frame[2:6], uint32(len(body)))
	frame = append(frame, body...)
	_, err = io.Copy(writer, bytes.NewReader(frame))
	return err
}
