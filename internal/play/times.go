package play

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// When Jellyfin only repacks a video, a piece can start only where the video has a
// whole picture. For an MP4 its playlist has every piece start at a round number of
// seconds anyway, and Google's player on a TV believes that. So what it says about
// where the video is can be off, another bit after every jump, and the subtitles
// with it. The pieces themselves tell the right time. seer reads it as they pass,
// and its player on the TV asks for it (see tv-player.jsx).

// timesPart is the name under which the player asks for them.
const timesPart = "times"

// timesHead is how much of a piece seer keeps to read its time. That is in front
// of the video itself.
const timesHead = 256 << 10

// Times is the piece from which the TV plays on without a jump: where the playlist
// says that it starts and where it does, in seconds.
type Times struct {
	Piece   string  `json:"piece"`
	Planned float64 `json:"planned"`
	Real    float64 `json:"real"`
}

// trackTime says how a track counts: its units a second, and at which of them the
// video starts. That is a few pictures in when they are not decoded in the order
// they show.
type trackTime struct{ scale, zero float64 }

// trackStart is what the start of a piece says about one track.
type trackStart struct {
	id   uint32
	time int64
}

// boxes walks through the boxes of an MP4 and stops where b does.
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

// trackTimes reads how the tracks count, from the init of a video.
func trackTimes(b []byte) map[uint32]trackTime {
	out := map[uint32]trackTime{}
	number := func(b []byte, short, long int) uint32 {
		if len(b) > 0 && b[0] == 1 {
			short = long
		}
		if len(b) < short+4 {
			return 0
		}
		return binary.BigEndian.Uint32(b[short:])
	}
	boxes(b, func(kind string, moov []byte) {
		if kind != "moov" {
			return
		}
		boxes(moov, func(kind string, trak []byte) {
			if kind != "trak" {
				return
			}
			var id, scale uint32
			zero := 0.0
			boxes(trak, func(kind string, body []byte) {
				switch kind {
				case "tkhd":
					id = number(body, 12, 20)
				case "edts":
					boxes(body, func(kind string, elst []byte) {
						if kind != "elst" || len(elst) < 16 {
							return
						}
						from := int64(int32(binary.BigEndian.Uint32(elst[12:]))) //nolint:gosec
						if elst[0] == 1 && len(elst) >= 24 {
							from = int64(binary.BigEndian.Uint64(elst[16:])) //nolint:gosec
						}
						zero = float64(max(from, 0))
					})
				case "mdia":
					boxes(body, func(kind string, mdhd []byte) {
						if kind == "mdhd" {
							scale = number(mdhd, 12, 20)
						}
					})
				}
			})
			if scale > 0 {
				out[id] = trackTime{float64(scale), zero}
			}
		})
	})
	return out
}

// starts reads when the first sample of every track shows, from the first moof.
func starts(b []byte) []trackStart {
	var out []trackStart
	done := false
	boxes(b, func(kind string, moof []byte) {
		if kind != "moof" || done {
			return
		}
		done = true
		boxes(moof, func(kind string, traf []byte) {
			if kind != "traf" {
				return
			}
			var t trackStart
			var shown int64
			timed, ran := false, false
			boxes(traf, func(kind string, b []byte) {
				switch {
				case kind == "tfhd" && len(b) >= 8:
					t.id = binary.BigEndian.Uint32(b[4:])
				case kind == "tfdt" && len(b) >= 12 && b[0] == 1:
					t.time, timed = int64(binary.BigEndian.Uint64(b[4:])), true //nolint:gosec
				case kind == "tfdt" && len(b) >= 8:
					t.time, timed = int64(binary.BigEndian.Uint32(b[4:])), true
				case kind == "trun" && !ran:
					ran, shown = true, showsLater(b)
				}
			})
			if t.time += shown; timed {
				out = append(out, t)
			}
		})
	})
	return out
}

// showsLater is how much later than it is decoded the first sample of a trun shows.
func showsLater(b []byte) int64 {
	if len(b) < 8 || binary.BigEndian.Uint32(b[4:]) == 0 {
		return 0
	}
	flags, at := binary.BigEndian.Uint32(b)&0xffffff, 8
	if flags&0x800 == 0 {
		return 0
	}
	// What comes before it: two fields of the trun and three of the sample.
	for _, f := range []uint32{1, 4, 0x100, 0x200, 0x400} {
		if flags&f != 0 {
			at += 4
		}
	}
	if len(b) < at+4 {
		return 0
	}
	return int64(int32(binary.BigEndian.Uint32(b[at:]))) //nolint:gosec
}

// keepStart notes the time of a piece that a TV gets, from its first bytes. It is
// called before the last of those bytes go out, so the TV can't ask too soon.
func (s *session) keepStart(part string, head []byte) {
	if strings.HasSuffix(part, "-init.mp4") {
		scales := trackTimes(head)
		s.mu.Lock()
		s.scales = scales
		s.mu.Unlock()
		return
	}
	n, ok := pieceNumber(part)
	if !ok {
		return
	}
	found := starts(head)
	s.mu.Lock()
	defer s.mu.Unlock()
	// One that doesn't follow the one before is where the TV jumped to.
	if s.first == "" || n != s.last && n != s.last+1 {
		s.first, s.began = part, found
	}
	s.last = n
}

// pieceNumber reads the number in v0-12.mp4.
func pieceNumber(part string) (int, bool) {
	_, rest, _ := strings.Cut(strings.TrimSuffix(part, ".mp4"), "-")
	n, err := strconv.Atoi(rest)
	return n, err == nil && strings.HasSuffix(part, ".mp4")
}

// times tells where the TV jumped to last. It is false while seer doesn't know.
func (s *session) times() (Times, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	planned, ok := s.planned[s.first]
	out := Times{Piece: s.first, Planned: planned}
	known := false
	for _, t := range s.began {
		// The TV has the piece from where it has both picture and sound.
		if track := s.scales[t.id]; track.scale > 0 {
			if at := (float64(t.time) - track.zero) / track.scale; !known || at > out.Real {
				out.Real, known = at, true
			}
		}
	}
	return out, ok && known
}

func (s *session) serveTimes(w http.ResponseWriter) {
	t, ok := s.times()
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(t)
}

// heading keeps the first bytes of a piece on their way to a TV.
type heading struct {
	http.ResponseWriter
	s    *session
	part string
	head []byte
	done bool
}

func (h *heading) Write(b []byte) (int, error) {
	if !h.done {
		h.head = append(h.head, b[:min(len(b), timesHead-len(h.head))]...)
		if len(h.head) == timesHead {
			h.read()
		}
	}
	return h.ResponseWriter.Write(b)
}

func (h *heading) read() {
	if !h.done {
		h.done = true
		h.s.keepStart(h.part, h.head)
		h.head = nil
	}
}

func (h *heading) Unwrap() http.ResponseWriter { return h.ResponseWriter }
