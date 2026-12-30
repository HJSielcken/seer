package convert

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ffmpeg writes an MP4 in fragments: first what the video is made of (the init), and then
// for every whole picture a fragment with all until the next one.

// largestBox is more than any fragment: a minute of the heaviest film.
const largestBox = 1 << 30

var errNoMP4 = errors.New("ffmpeg gave something else than a video")

// readBox reads a whole box with its header.
func readBox(r io.Reader) (kind string, b []byte, err error) {
	head := make([]byte, 16)
	if _, err := io.ReadFull(r, head[:8]); err != nil {
		return "", nil, err
	}
	size, n := uint64(binary.BigEndian.Uint32(head)), 8
	if size == 1 {
		if _, err := io.ReadFull(r, head[8:]); err != nil {
			return "", nil, err
		}
		size, n = binary.BigEndian.Uint64(head[8:]), 16
	}
	if size < uint64(n) || size > largestBox {
		return "", nil, errNoMP4
	}
	b = make([]byte, size)
	copy(b, head[:n])
	if _, err := io.ReadFull(r, b[n:]); err != nil {
		return "", nil, err
	}
	return string(head[4:8]), b, nil
}

// boxes walks through the boxes in b.
func boxes(b []byte, found func(kind string, body []byte)) {
	for len(b) >= 8 {
		size, head := uint64(binary.BigEndian.Uint32(b)), uint64(8)
		if size == 1 && len(b) >= 16 {
			size, head = binary.BigEndian.Uint64(b[8:]), 16
		}
		if size < head || size > uint64(len(b)) {
			return
		}
		found(string(b[4:8]), b[head:size])
		b = b[size:]
	}
}

// inside gives the first box at a path such as mdia/mdhd.
func inside(b []byte, path string) []byte {
	for _, want := range strings.Split(path, "/") {
		var next []byte
		boxes(b, func(kind string, body []byte) {
			if kind == want && next == nil {
				next = body
			}
		})
		if b = next; b == nil {
			return nil
		}
	}
	return b
}

// made is what the init says of the video.
type made struct {
	video  uint32 // the number of its track
	scale  float64
	codecs []string // as a playlist names them
}

func u32(b []byte, at int) uint32 {
	if len(b) < at+4 {
		return 0
	}
	return binary.BigEndian.Uint32(b[at:])
}

func readInit(moov []byte) made {
	var out made
	boxes(moov, func(kind string, trak []byte) {
		if kind != "trak" {
			return
		}
		tkhd, mdhd, hdlr := inside(trak, "tkhd"), inside(trak, "mdia/mdhd"), inside(trak, "mdia/hdlr")
		stsd := inside(trak, "mdia/minf/stbl/stsd")
		if len(tkhd) == 0 || len(mdhd) == 0 || len(hdlr) < 12 || len(stsd) < 8 {
			return
		}
		at := func(b []byte) int {
			if b[0] == 1 {
				return 20
			}
			return 12
		}
		video := string(hdlr[8:12]) == "vide"
		if video && out.video == 0 {
			out.video, out.scale = u32(tkhd, at(tkhd)), float64(u32(mdhd, at(mdhd)))
		}
		boxes(stsd[8:], func(kind string, body []byte) {
			if name := codecName(kind, body, video); name != "" {
				out.codecs = append(out.codecs, name)
			}
		})
	})
	return out
}

// codecName writes a codec as players want it (RFC 6381), "" when seer doesn't know how.
func codecName(kind string, body []byte, video bool) string {
	head := 28 // of a sound, before the boxes in it
	if video {
		head = 78
	}
	if len(body) < head {
		return ""
	}
	body = body[head:]
	switch kind {
	case "avc1", "avc3":
		if c := inside(body, "avcC"); len(c) > 3 {
			return fmt.Sprintf("%s.%02X%02X%02X", kind, c[1], c[2], c[3])
		}
	case "hvc1", "hev1", "dvh1", "dvhe":
		c := inside(body, "hvcC")
		if len(c) < 13 {
			return ""
		}
		if d := inside(body, "dvcC"); strings.HasPrefix(kind, "dvh") && len(d) > 4 {
			v := binary.BigEndian.Uint16(d[2:])
			return fmt.Sprintf("%s.%02d.%02d", kind, v>>9, v>>3&0x3f)
		}
		space := []string{"", "A", "B", "C"}[c[1]>>6]
		tier := map[bool]string{false: "L", true: "H"}[c[1]&0x20 != 0]
		// The flags are written from the last bit to the first.
		flags := uint32(0)
		for i, v := 0, u32(c, 2); i < 32; i++ {
			flags = flags<<1 | v>>i&1
		}
		out := fmt.Sprintf("%s.%s%d.%X.%s%d", kind, space, c[1]&0x1f, flags, tier, c[12])
		limits := c[6:12]
		for len(limits) > 0 && limits[len(limits)-1] == 0 {
			limits = limits[:len(limits)-1]
		}
		for _, x := range limits {
			out += fmt.Sprintf(".%X", x)
		}
		return out
	case "av01":
		if c := inside(body, "av1C"); len(c) > 2 {
			depth := "08"
			if c[2]&0x40 != 0 {
				depth = "10"
			}
			tier := map[bool]string{false: "M", true: "H"}[c[2]&0x80 != 0]
			return fmt.Sprintf("av01.%d.%02d%s.%s", c[1]>>5, c[1]&0x1f, tier, depth)
		}
	case "vp09":
		if c := inside(body, "vpcC"); len(c) > 6 {
			return fmt.Sprintf("vp09.%02d.%02d.%02d", c[4], c[5], c[6]>>4)
		}
	case "mp4a":
		return "mp4a.40.2"
	case "ac-3", "ec-3", "fLaC", "Opus":
		return kind
	}
	return ""
}

// begins is when the video of a fragment starts, in seconds, and whether it has any. A
// track of which the time is below zero is put at zero: ffmpeg has the sound start a
// moment before the picture, which at the very start of a file nobody can tell.
func (m made) begins(moof []byte) (at float64, ok bool) {
	if len(moof) < 8 {
		return 0, false
	}
	boxes(moof[8:], func(kind string, traf []byte) {
		if kind != "traf" {
			return
		}
		id, time := u32(inside(traf, "tfhd"), 4), int64(0)
		if b := inside(traf, "tfdt"); len(b) >= 12 && b[0] == 1 {
			if time = int64(binary.BigEndian.Uint64(b[4:])); time < 0 { //nolint:gosec
				time = 0
				clear(b[4:12])
			}
		} else {
			time = int64(u32(b, 4))
		}
		if id != m.video || m.scale == 0 {
			return
		}
		trun := inside(traf, "trun")
		if u32(trun, 4) == 0 {
			return
		}
		at, ok = float64(time+shows(trun))/m.scale, true
	})
	return at, ok
}

// shows is how much later than it is decoded the first picture of a trun shows, which can
// be below zero.
func shows(b []byte) int64 {
	if len(b) < 8 {
		return 0
	}
	flags, at := binary.BigEndian.Uint32(b)&0xffffff, 8
	if flags&0x800 == 0 {
		return 0
	}
	for _, f := range []uint32{1, 4, 0x100, 0x200, 0x400} {
		if flags&f != 0 {
			at += 4
		}
	}
	return int64(int32(u32(b, at))) //nolint:gosec
}
