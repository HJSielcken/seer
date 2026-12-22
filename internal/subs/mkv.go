// Package subs finds subtitles: tracks already inside the video, sidecar
// files next to it, and downloads from OpenSubtitles.com.
package subs

import (
	"bufio"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
)

// Track is a subtitle track embedded in a video file.
type Track struct {
	Language string // ISO 639-2 ("eng") or BCP 47 ("en-US") as stored
	Codec    string
	Name     string
	Forced   bool
	HI       bool // marked as made for the hearing-impaired

	number   int64 // Matroska track number, or place among the MP4's tracks
	encoding contentEncoding
}

var (
	reHIName    = regexp.MustCompile(`(?i)\b(sdh|hi|cc)\b|hearing|closed caption`)
	reNotHIName = regexp.MustCompile(`(?i)strip|remov|\b(no|non|without)\b`)
)

// MarkedHI reports whether the track says it is for the hearing-impaired, in
// its flag or its name. A name like "SDH Stripped" says the opposite.
func (t Track) MarkedHI() bool {
	if reNotHIName.MatchString(t.Name) {
		return false
	}
	return t.HI || reHIName.MatchString(t.Name)
}

// Text reports whether the track holds text that can be read, and not
// pictures or styled subtitles.
func (t Track) Text() bool {
	return t.Codec == "S_TEXT/UTF8" || t.Codec == "S_TEXT/ASCII" || t.Codec == "tx3g"
}

// EBML/Matroska element ids we care about.
const (
	idEBML          = 0x1A45DFA3
	idSegment       = 0x18538067
	idTracks        = 0x1654AE6B
	idTrackEntry    = 0xAE
	idTrackType     = 0x83
	idLanguage      = 0x22B59C
	idLanguageBCP47 = 0x22B59D
	idCodecID       = 0x86
	idName          = 0x536E
	idFlagForced    = 0x55AA
	idFlagHI        = 0x55AB
	idTrackNumber   = 0xD7
	idEncodings     = 0x6D80
	idCluster       = 0x1F43B675
	trackTypeSub    = 17
	unknownSize     = -1
)

var errNotMKV = errors.New("not a matroska file")

// MKVSubtitleTracks lists the subtitle tracks of a Matroska (.mkv/.webm)
// file. It reads only the headers, stopping at the first cluster.
func MKVSubtitleTracks(path string) ([]Track, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseMKV(bufio.NewReaderSize(f, 64<<10))
}

type ebmlReader struct {
	r   *bufio.Reader
	s   io.Seeker // when set, long skips seek instead of read
	pos int64
}

func (e *ebmlReader) byte() (byte, error) {
	b, err := e.r.ReadByte()
	if err == nil {
		e.pos++
	}
	return b, err
}

// vint reads a variable length integer. keepMarker is true for element ids.
func (e *ebmlReader) vint(keepMarker bool) (int64, int, error) {
	first, err := e.byte()
	if err != nil {
		return 0, 0, err
	}
	n := 1
	for mask := byte(0x80); mask != 0 && first&mask == 0; mask >>= 1 {
		n++
	}
	if n > 8 {
		return 0, 0, errNotMKV
	}
	v := int64(first)
	if !keepMarker {
		v &= int64(0xFF >> n)
	}
	allOnes := v == int64(0xFF>>n)
	for i := 1; i < n; i++ {
		b, err := e.byte()
		if err != nil {
			return 0, 0, err
		}
		v = v<<8 | int64(b)
		if b != 0xFF {
			allOnes = false
		}
	}
	if !keepMarker && allOnes {
		return unknownSize, n, nil
	}
	return v, n, nil
}

func (e *ebmlReader) header() (id, size int64, err error) {
	if id, _, err = e.vint(true); err != nil {
		return
	}
	size, _, err = e.vint(false)
	return
}

func (e *ebmlReader) skip(n int64) error {
	if n < 0 {
		return errNotMKV
	}
	if e.s != nil && n > int64(e.r.Buffered()) {
		return e.seek(e.pos + n)
	}
	d, err := e.r.Discard(int(n))
	e.pos += int64(d)
	return err
}

func (e *ebmlReader) seek(pos int64) error {
	if _, err := e.s.Seek(pos, io.SeekStart); err != nil {
		return err
	}
	e.r.Reset(e.s.(io.Reader))
	e.pos = pos
	return nil
}

func (e *ebmlReader) bytes(n int64) ([]byte, error) {
	if n < 0 || n > 1<<20 {
		return nil, errNotMKV
	}
	b := make([]byte, n)
	k, err := io.ReadFull(e.r, b)
	e.pos += int64(k)
	return b, err
}

func (e *ebmlReader) uint(n int64) (int64, error) {
	b, err := e.bytes(n)
	var v int64
	for _, x := range b {
		v = v<<8 | int64(x)
	}
	return v, err
}

func parseMKV(r *bufio.Reader) ([]Track, error) {
	e := &ebmlReader{r: r}
	id, size, err := e.header()
	if err != nil || id != idEBML {
		return nil, errNotMKV
	}
	if err := e.skip(size); err != nil {
		return nil, err
	}
	id, size, err = e.header()
	if err != nil || id != idSegment {
		return nil, errNotMKV
	}
	segEnd := int64(-1)
	if size != unknownSize {
		segEnd = e.pos + size
	}
	for segEnd < 0 || e.pos < segEnd {
		id, size, err := e.header()
		if err != nil {
			return nil, err
		}
		switch id {
		case idTracks:
			return e.tracks(e.pos + size)
		case idCluster:
			return nil, nil // tracks come before clusters
		}
		if size == unknownSize {
			return nil, errNotMKV
		}
		if err := e.skip(size); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (e *ebmlReader) tracks(end int64) ([]Track, error) {
	var out []Track
	for e.pos < end {
		id, size, err := e.header()
		if err != nil {
			return out, err
		}
		if id != idTrackEntry {
			if err := e.skip(size); err != nil {
				return out, err
			}
			continue
		}
		t, typ, err := e.trackEntry(e.pos + size)
		if err != nil {
			return out, err
		}
		if typ == trackTypeSub {
			out = append(out, t)
		}
	}
	return out, nil
}

func (e *ebmlReader) trackEntry(end int64) (Track, int64, error) {
	t := Track{Language: "eng"} // Matroska default
	var typ int64
	bcp := ""
	for e.pos < end {
		id, size, err := e.header()
		if err != nil {
			return t, 0, err
		}
		switch id {
		case idTrackType, idFlagForced, idFlagHI, idTrackNumber:
			v, err := e.uint(size)
			if err != nil {
				return t, 0, err
			}
			switch id {
			case idTrackType:
				typ = v
			case idFlagForced:
				t.Forced = v == 1
			case idFlagHI:
				t.HI = v == 1
			case idTrackNumber:
				t.number = v
			}
		case idEncodings:
			if t.encoding, err = e.contentEncodings(e.pos + size); err != nil {
				return t, 0, err
			}
		case idLanguage, idLanguageBCP47, idCodecID, idName:
			b, err := e.bytes(size)
			if err != nil {
				return t, 0, err
			}
			s := strings.TrimRight(string(b), "\x00")
			switch id {
			case idLanguage:
				t.Language = s
			case idLanguageBCP47:
				bcp = s
			case idCodecID:
				t.Codec = s
			case idName:
				t.Name = s
			}
		default:
			if err := e.skip(size); err != nil {
				return t, 0, err
			}
		}
	}
	if bcp != "" {
		t.Language = bcp // takes precedence per the Matroska spec
	}
	return t, typ, nil
}

// iso2 maps common ISO 639-1 codes to their 639-2 forms (B and T).
var iso2 = map[string][]string{
	"en": {"eng"}, "nl": {"dut", "nld"}, "de": {"ger", "deu"}, "fr": {"fre", "fra"}, "es": {"spa"},
	"it": {"ita"}, "pt": {"por"}, "sv": {"swe"}, "da": {"dan"}, "no": {"nor", "nob", "nno"}, "fi": {"fin"},
	"pl": {"pol"}, "ru": {"rus"}, "ja": {"jpn"}, "ko": {"kor"}, "zh": {"chi", "zho"},
}

// SameLanguage reports whether a track language (639-2 or BCP 47) is the
// ISO 639-1 language lang.
func SameLanguage(track, lang string) bool {
	track, lang = strings.ToLower(track), strings.ToLower(lang)
	if track == lang || strings.HasPrefix(track, lang+"-") {
		return true
	}
	for _, c := range iso2[lang] {
		if track == c {
			return true
		}
	}
	return false
}
