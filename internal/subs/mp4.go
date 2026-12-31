package subs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

var errNotMP4 = errors.New("not an mp4 file")

// MP4SubtitleTracks lists the subtitle tracks of an MP4/MOV (.mp4, .m4v,
// .mov) file. It reads only the moov box, seeking past the media data.
func MP4SubtitleTracks(path string) ([]Track, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseMP4(f)
}

// moovLimit caps how much of the moov box is read into memory.
const moovLimit = 64 << 20

func parseMP4(r io.ReadSeeker) ([]Track, error) {
	moov, err := readMoov(r)
	if err != nil {
		return nil, err
	}
	return moovTracks(moov), nil
}

func readMoov(r io.ReadSeeker) ([]byte, error) {
	first := true
	for {
		typ, size, hdr, err := boxHeader(r)
		if err == io.EOF {
			return nil, errNotMP4
		}
		if err != nil {
			return nil, err
		}
		if first {
			if typ != "ftyp" && typ != "moov" && typ != "free" && typ != "wide" && typ != "mdat" {
				return nil, errNotMP4
			}
			first = false
		}
		if typ == "moov" {
			if size < 0 || size-hdr > moovLimit {
				return nil, errors.New("mp4: moov box too large")
			}
			buf := make([]byte, size-hdr)
			if _, err := io.ReadFull(r, buf); err != nil {
				return nil, err
			}
			return buf, nil
		}
		if size < 0 { // box runs to end of file
			return nil, errNotMP4
		}
		if _, err := r.Seek(size-hdr, io.SeekCurrent); err != nil {
			return nil, err
		}
	}
}

// boxHeader reads a box header: type, total size (-1 = to end of file) and
// header length.
func boxHeader(r io.Reader) (string, int64, int64, error) {
	var h [8]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		if err == io.ErrUnexpectedEOF {
			err = io.EOF
		}
		return "", 0, 0, err
	}
	size, typ, hdr := int64(binary.BigEndian.Uint32(h[:4])), string(h[4:]), int64(8)
	switch size {
	case 0:
		size = -1
	case 1:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return "", 0, 0, err
		}
		size, hdr = int64(binary.BigEndian.Uint64(ext[:])), 16
	}
	if size >= 0 && size < hdr {
		return "", 0, 0, errNotMP4
	}
	return typ, size, hdr, nil
}

// children splits an in-memory box payload into child boxes.
func children(b []byte, fn func(typ string, payload []byte)) {
	for len(b) >= 8 {
		size, typ, hdr := uint64(binary.BigEndian.Uint32(b[:4])), string(b[4:8]), uint64(8)
		if size == 1 {
			if len(b) < 16 {
				return
			}
			size, hdr = binary.BigEndian.Uint64(b[8:16]), 16
		} else if size == 0 {
			size = uint64(len(b))
		}
		if size < hdr || size > uint64(len(b)) {
			return
		}
		fn(typ, b[hdr:size])
		b = b[size:]
	}
}

var subtitleHandlers = map[string]bool{"sbtl": true, "text": true, "subt": true, "subp": true, "clcp": true}

func moovTracks(moov []byte) []Track {
	var out []Track
	chapters := chapterTracks(moov)
	n := int64(-1)
	children(moov, func(typ string, trak []byte) {
		if typ != "trak" {
			return
		}
		n++
		var (
			handler, lang, bcp, codec, name string
			forced                          bool
		)
		children(trak, func(typ string, p []byte) {
			switch typ {
			case "mdia":
				children(p, func(typ string, p []byte) {
					switch typ {
					case "hdlr": // version/flags, pre_defined, handler_type, reserved, name
						if len(p) >= 12 {
							handler = string(p[8:12])
						}
						if len(p) > 24 {
							name = string(bytes.TrimRight(p[24:], "\x00"))
						}
					case "mdhd":
						lang = mdhdLanguage(p)
					case "elng":
						if len(p) > 4 {
							bcp = string(bytes.TrimRight(p[4:], "\x00"))
						}
					case "minf":
						codec = sampleEntry(p)
					}
				})
			case "udta":
				// Some muxers mark forced tracks in the track name.
				if bytes.Contains(bytes.ToLower(p), []byte("forced")) {
					forced = true
				}
			}
		})
		if !subtitleHandlers[handler] || chapters[trackID(trak)] {
			return
		}
		if bcp != "" {
			lang = bcp
		}
		if lang == "" || lang == "und" {
			lang = "und"
		}
		if bytes.Contains(bytes.ToLower([]byte(name)), []byte("forced")) {
			forced = true
		}
		out = append(out, Track{Language: lang, Codec: codec, Name: name, Forced: forced, Lines: mp4Lines(trak, codec), number: n})
	})
	return out
}

// chapterTracks are the IDs of the tracks with the names of the chapters. Those
// are text too, but no subtitles: ffprobe and Jellyfin don't list them as such.
func chapterTracks(moov []byte) map[uint32]bool {
	out := map[uint32]bool{}
	children(moov, func(typ string, trak []byte) {
		if typ != "trak" {
			return
		}
		for ids := findBox(trak, "tref/chap"); len(ids) >= 4; ids = ids[4:] {
			out[binary.BigEndian.Uint32(ids)] = true
		}
	})
	return out
}

func trackID(trak []byte) uint32 {
	tkhd := findBox(trak, "tkhd")
	off := 12
	if len(tkhd) > 0 && tkhd[0] == 1 { // times are 64-bit
		off = 20
	}
	if len(tkhd) < off+4 {
		return 0
	}
	return binary.BigEndian.Uint32(tkhd[off:])
}

// mdhdLanguage decodes the packed ISO 639-2/T code of an mdhd box.
func mdhdLanguage(p []byte) string {
	if len(p) < 4 {
		return ""
	}
	off := 4 + 4 + 4 + 4 + 4 // version 0: times are 32-bit
	if p[0] == 1 {
		off = 4 + 8 + 8 + 4 + 8
	}
	if len(p) < off+2 {
		return ""
	}
	v := binary.BigEndian.Uint16(p[off:])
	if v == 0 || v == 0x7fff || v < 0x400 { // unset or a Macintosh language code
		return ""
	}
	return string([]byte{byte(v>>10&0x1f) + 0x60, byte(v>>5&0x1f) + 0x60, byte(v&0x1f) + 0x60})
}

// sampleEntry returns the codec fourcc of a track (minf/stbl/stsd).
func sampleEntry(minf []byte) string {
	var codec string
	children(minf, func(typ string, p []byte) {
		if typ != "stbl" {
			return
		}
		children(p, func(typ string, p []byte) {
			if typ == "stsd" && len(p) >= 16 {
				codec = string(p[12:16])
			}
		})
	})
	return codec
}
