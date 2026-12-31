package subs

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
	"time"
)

var errMP4Table = errors.New("mp4: the subtitle track can't be read")

// MP4Text reads the subtitles of a text track (tx3g) of an MP4. Its index
// says where every subtitle is, so little of the file is read. Of the
// styling only italics stay.
func MP4Text(ctx context.Context, path string, t Track) ([]Cue, error) {
	if !t.Text() {
		return nil, ErrNotText
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	moov, err := readMoov(f)
	if err != nil {
		return nil, err
	}
	return mp4Text(ctx, f, moov, t.number)
}

// findBox finds a box by its path, like "mdia/mdhd".
func findBox(b []byte, path string) []byte {
	for name := range strings.SplitSeq(path, "/") {
		var found []byte
		children(b, func(typ string, p []byte) {
			if typ == name && found == nil {
				found = p
			}
		})
		if found == nil {
			return nil
		}
		b = found
	}
	return b
}

// table reads the rows of a sample table: a count at offset 4, then rows of
// width numbers.
func table(b []byte, width int) [][]uint32 {
	if len(b) < 8 {
		return nil
	}
	n := min(int(binary.BigEndian.Uint32(b[4:])), (len(b)-8)/(4*width))
	out := make([][]uint32, n)
	for i := range out {
		row := make([]uint32, width)
		for j := range row {
			row[j] = binary.BigEndian.Uint32(b[8+4*(i*width+j):])
		}
		out[i] = row
	}
	return out
}

// mp4Lines counts the subtitles of a text track without reading them.
func mp4Lines(trak []byte, codec string) int {
	stsz := findBox(trak, "mdia/minf/stbl/stsz")
	if codec != "tx3g" || len(stsz) < 12 || binary.BigEndian.Uint32(stsz[4:]) != 0 {
		return 0
	}
	n := 0
	for _, row := range table(stsz[4:], 1) {
		if row[0] > 2 { // 2 is an empty text: a pause
			n++
		}
	}
	return n
}

func timescale(b []byte) int64 { // of mvhd and mdhd alike
	off := 12
	if len(b) > 0 && b[0] == 1 {
		off = 20
	}
	if len(b) < off+4 {
		return 0
	}
	return int64(binary.BigEndian.Uint32(b[off:]))
}

func mp4Text(ctx context.Context, r io.ReaderAt, moov []byte, number int64) ([]Cue, error) {
	list, err := mp4Samples(moov, number)
	if err != nil {
		return nil, err
	}
	var out []Cue
	for _, x := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c, err := x.read(r)
		if err != nil {
			return nil, err
		}
		if c.Text != "" {
			out = append(out, c)
		}
	}
	return out, nil
}

// mp4Sample is where a subtitle is in the file, and when it shows.
type mp4Sample struct {
	offset, size int64
	from, to     time.Duration
}

func (x mp4Sample) read(r io.ReaderAt) (Cue, error) {
	b := make([]byte, x.size)
	if _, err := r.ReadAt(b, x.offset); err != nil {
		return Cue{}, err
	}
	end := min(2+int(binary.BigEndian.Uint16(b)), len(b)) // styling follows the text
	return Cue{Timing: srtTiming(x.from, x.to), Text: strings.TrimSpace(italics(Decode(b[2:end]), findBox(b[end:], "styl")))}, nil
}

// italics marks what is in italics as an SRT does. styl has a count, and then
// from which character to which one, the font and how it looks (12 bytes).
func italics(text string, styl []byte) string {
	if len(styl) < 2 {
		return text
	}
	chars := []rune(text)
	var out strings.Builder
	at := 0
	for b := styl[2:]; len(b) >= 12; b = b[12:] {
		from, to := int(binary.BigEndian.Uint16(b)), min(int(binary.BigEndian.Uint16(b[2:])), len(chars))
		if b[6]&2 == 0 || from < at || from >= to {
			continue
		}
		out.WriteString(string(chars[at:from]) + "<i>" + string(chars[from:to]) + "</i>")
		at = to
	}
	return out.String() + string(chars[at:])
}

// mp4Samples lists the subtitles of a track, without the pauses between them.
func mp4Samples(moov []byte, number int64) ([]mp4Sample, error) {
	var trak []byte
	n := int64(-1)
	children(moov, func(typ string, p []byte) {
		if typ == "trak" {
			if n++; n == number {
				trak = p
			}
		}
	})
	scale := timescale(findBox(trak, "mdia/mdhd"))
	stbl := findBox(trak, "mdia/minf/stbl")
	if scale == 0 || stbl == nil {
		return nil, errMP4Table
	}

	// Sizes, where each chunk starts, and how many samples it has.
	var sizes []uint32
	stsz := findBox(stbl, "stsz")
	if len(stsz) < 12 {
		return nil, errMP4Table
	}
	if same := binary.BigEndian.Uint32(stsz[4:]); same != 0 {
		return nil, errMP4Table // subtitles are never all as long
	}
	for _, row := range table(stsz[4:], 1) {
		sizes = append(sizes, row[0])
	}
	if len(sizes) == 0 {
		return nil, errMP4Table // empty, or cut in fragments
	}
	var chunks []int64
	for _, row := range table(findBox(stbl, "stco"), 1) {
		chunks = append(chunks, int64(row[0]))
	}
	for _, row := range table(findBox(stbl, "co64"), 2) {
		chunks = append(chunks, int64(row[0])<<32|int64(row[1]))
	}
	perChunk := table(findBox(stbl, "stsc"), 3) // first chunk, samples, description
	var durations []uint32
	for _, row := range table(findBox(stbl, "stts"), 2) {
		for range min(int(row[0]), len(sizes)-len(durations)) {
			durations = append(durations, row[1])
		}
	}
	if len(durations) < len(sizes) || len(perChunk) == 0 {
		return nil, errMP4Table
	}

	at := mp4Offset(trak, timescale(findBox(moov, "mvhd")), scale)
	units := func(v int64) time.Duration {
		return time.Duration(v/scale)*time.Second + time.Duration(v%scale)*time.Second/time.Duration(scale)
	}
	var out []mp4Sample
	i, run := 0, 0
	for c, offset := range chunks {
		for run+1 < len(perChunk) && int(perChunk[run+1][0]) <= c+1 {
			run++
		}
		for range perChunk[run][1] {
			if i >= len(sizes) {
				break
			}
			if size := sizes[i]; size > 2 && size < 1<<20 { // 2 is an empty text: a pause
				out = append(out, mp4Sample{offset, int64(size), units(at), units(at + int64(durations[i]))})
			}
			at += int64(durations[i])
			offset += int64(sizes[i])
			i++
		}
	}
	return out, nil
}

// mp4Offset is when the track starts according to its edit list, in units of
// the track.
func mp4Offset(trak []byte, movieScale, scale int64) int64 {
	elst := findBox(trak, "edts/elst")
	if len(elst) < 8 || movieScale == 0 {
		return 0
	}
	n, wide := int(binary.BigEndian.Uint32(elst[4:])), elst[0] == 1
	var offset int64
	b := elst[8:]
	for range n {
		var duration, media int64
		if wide {
			if len(b) < 20 {
				break
			}
			duration, media, b = int64(binary.BigEndian.Uint64(b)), int64(binary.BigEndian.Uint64(b[8:])), b[20:]
		} else {
			if len(b) < 12 {
				break
			}
			duration, media, b = int64(binary.BigEndian.Uint32(b)), int64(int32(binary.BigEndian.Uint32(b[4:]))), b[12:]
		}
		if media >= 0 {
			return offset - media
		}
		offset += duration * scale / movieScale // nothing plays yet
	}
	return offset
}
