package cast

import (
	"encoding/binary"
	"errors"
	"io"
)

// The namespaces of the Cast protocol that seer speaks.
const (
	nsConnection = "urn:x-cast:com.google.cast.tp.connection"
	nsHeartbeat  = "urn:x-cast:com.google.cast.tp.heartbeat"
	nsReceiver   = "urn:x-cast:com.google.cast.receiver"
	nsMedia      = "urn:x-cast:com.google.cast.media"
)

// maxMessage is far more than a Chromecast sends (64 KB).
const maxMessage = 1 << 20

var errMessage = errors.New("the Chromecast sent something seer can't read")

// message is a CastMessage: a small protobuf that carries JSON.
type message struct {
	source, destination, namespace, payload string
}

// encode gives the message with its length in front, as it goes over the line.
func (m message) encode() []byte {
	b := make([]byte, 4, 64+len(m.payload)+len(m.namespace))
	text := func(field byte, s string) {
		b = append(b, field<<3|2)
		b = binary.AppendUvarint(b, uint64(len(s)))
		b = append(b, s...)
	}
	b = append(b, 1<<3, 0) // protocol version CASTV2_1_0
	text(2, m.source)
	text(3, m.destination)
	text(4, m.namespace)
	b = append(b, 5<<3, 0) // the payload is text
	text(6, m.payload)
	binary.BigEndian.PutUint32(b, uint32(len(b)-4))
	return b
}

func decode(b []byte) (message, error) {
	var m message
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 {
			return m, errMessage
		}
		b = b[n:]
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return m, errMessage
		}
		b = b[n:]
		switch key & 7 {
		case 0: // a number, of which seer needs none
		case 2:
			if v > uint64(len(b)) {
				return m, errMessage
			}
			s := string(b[:v])
			b = b[v:]
			switch key >> 3 {
			case 2:
				m.source = s
			case 3:
				m.destination = s
			case 4:
				m.namespace = s
			case 6:
				m.payload = s
			}
		default:
			return m, errMessage
		}
	}
	return m, nil
}

func read(r io.Reader) (message, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return message{}, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > maxMessage {
		return message{}, errMessage
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return message{}, err
	}
	return decode(b)
}
