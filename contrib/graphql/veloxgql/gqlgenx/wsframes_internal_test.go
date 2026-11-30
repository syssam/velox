package gqlgenx

import (
	"encoding/binary"
	"testing"
)

// wsWithin is a reference for wsLimitConn.read: it reads the whole stream b
// at once, frame by frame, and reports whether every message's data frames
// stay within most bytes. A frame's header decides, whether its payload
// has arrived or not; a header cut short ends the stream.
func wsWithin(b []byte, most uint64) bool {
	var message uint64
	for len(b) >= 2 {
		need := 2
		switch b[1] & 0x7f {
		case 126:
			need += 2
		case 127:
			need += 8
		}
		if b[1]&0x80 != 0 {
			need += 4
		}
		if len(b) < need {
			return true
		}
		size := uint64(b[1] & 0x7f)
		switch size {
		case 126:
			size = uint64(binary.BigEndian.Uint16(b[2:]))
		case 127:
			size = binary.BigEndian.Uint64(b[2:])
		}
		if b[0]&0x08 == 0 {
			if size > most || message+size > most {
				return false
			}
			message += size
			if b[0]&0x80 != 0 {
				message = 0
			}
		}
		b = b[need:]
		if size >= uint64(len(b)) {
			return true
		}
		b = b[size:]
	}
	return true
}

// wsFrame is a frame's header for a payload of size bytes, masked, and
// its payload of zeros: fin and op make its first byte.
func wsFrame(fin bool, op byte, size int) []byte {
	b := []byte{op, 0x80}
	if fin {
		b[0] |= 0x80
	}
	switch {
	case size < 126:
		b[1] |= byte(size)
	case size < 1<<16:
		b[1] |= 126
		b = binary.BigEndian.AppendUint16(b, uint16(size))
	default:
		b[1] |= 127
		b = binary.BigEndian.AppendUint64(b, uint64(size))
	}
	b = append(b, 1, 2, 3, 4) // the mask
	return append(b, make([]byte, size)...)
}

// FuzzWSFrames: wsLimitConn.read never panics, and, however the stream is
// cut into reads, decides as wsWithin does on the whole of it. Its state
// between reads stays in bounds: a header of at most 14 bytes, and a
// message within the limit.
func FuzzWSFrames(f *testing.F) {
	cat := func(fs ...[]byte) []byte {
		var b []byte
		for _, x := range fs {
			b = append(b, x...)
		}
		return b
	}
	f.Add([]byte{}, uint16(10), uint8(1))
	f.Add(wsFrame(true, 1, 5), uint16(10), uint8(3))
	f.Add(wsFrame(true, 1, 11), uint16(10), uint8(1))
	f.Add(cat(wsFrame(false, 1, 6), wsFrame(true, 9, 4), wsFrame(true, 0, 6)), uint16(10), uint8(2))
	f.Add(cat(wsFrame(false, 1, 6), wsFrame(true, 0, 4), wsFrame(true, 1, 10)), uint16(10), uint8(7))
	f.Add(wsFrame(true, 2, 300), uint16(400), uint8(64))
	f.Add(wsFrame(true, 2, 70000)[:20], uint16(65535), uint8(5))
	f.Add([]byte{0x82, 0xff, 0x80, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4}, uint16(1), uint8(1))
	f.Add([]byte{0x88, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x81, 0x01}, uint16(1), uint8(4))
	f.Fuzz(func(t *testing.T, stream []byte, most uint16, step uint8) {
		limit := uint64(most) + 1
		want := wsWithin(stream, limit)
		c := &wsLimitConn{most: int64(limit)}
		got := true
		// Reads of step bytes, then of one more each time, so the cuts fall
		// in every part of a header.
		for b, k := stream, max(int(step), 1); len(b) > 0 && got; k++ {
			n := min(k, len(b))
			got = c.read(b[:n])
			b = b[n:]
			if c.headerN >= len(c.header) || got && c.message > limit {
				t.Fatalf("header %d bytes, message %d of %d", c.headerN, c.message, limit)
			}
		}
		if got != want {
			t.Fatalf("read of %x under %d: %v, the whole stream %v", stream, limit, got, want)
		}
	})
}
