package stream

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/subs"
)

// A device that can't play the file as it is gets it converted (internal/convert). ffmpeg
// reads it from seer, and starts anew at every jump. Then it first reads the start of the
// file and the list at its end, before it goes to the right place.

// converting is in the address that ffmpeg reads from to convert.
const converting = "convert"

const (
	indexTime = 15 * time.Second
	ends      = 2 << 20 // of the start and the end of a file: what it is made of, and the list
)

// index is where the whole pictures of the video are.
type index struct {
	once sync.Once
	list []subs.Keyframe
}

// pin keeps the start and the end of the file in memory, so that a jump doesn't wait for
// them again. With large pieces and a small buffer that would take too much of it.
func (s *Stream) pin() {
	size, last := s.t.Info().PieceLength, s.file.Length()-1
	var l []int
	for _, x := range [][2]int64{{0, min(ends, last)}, {max(last-ends, 0), last}} {
		for i := s.pieceAt(x[0]); i <= s.pieceAt(x[1]); i++ {
			l = append(l, i)
		}
	}
	if int64(len(l))*size <= s.memory.max/8 {
		s.memory.pin(l...)
	}
}

// Input is the address for ffmpeg to read the video from, on this computer only.
func (s *Stream) Input() (string, error) {
	s.e.mu.Lock()
	defer s.e.mu.Unlock()
	if s.e.inside == nil || s.ctx.Err() != nil {
		return "", ErrGone
	}
	return s.e.inside.url(s) + "?" + converting, nil
}

// Whole are the times of the whole pictures in the video, at which it can be cut. It has
// none when the file doesn't tell.
func (s *Stream) Whole() []float64 {
	out := []float64{}
	for _, x := range s.keyframes() {
		out = append(out, x.At)
	}
	return out
}

func (s *Stream) keyframes() []subs.Keyframe {
	s.index.once.Do(func() {
		ctx, cancel := context.WithTimeout(s.ctx, indexTime)
		defer cancel()
		m := s.Media()
		r := s.reader(ctx, false)
		defer r.Close()
		list, err := subs.Keyframes(ctx, &inTurn{r: r}, m.Size, m.Container)
		if err == nil && len(list) == 0 {
			err = errors.New("it has no index")
		}
		if err != nil {
			s.e.Log.Info("where the pictures in a stream are is not known", "release", s.Source.Name, "container", m.Container, "err", err)
		}
		s.index.list = list
	})
	return s.index.list
}

// Goes tells that they are going to watch from a time on, so that this comes in before
// ffmpeg asks for it.
func (s *Stream) Goes(at float64) {
	m := s.Media()
	if m.Seconds() <= 0 {
		return
	}
	to := int64(at / m.Seconds() * float64(m.Size))
	if l := s.keyframes(); len(l) > 0 {
		i := sort.Search(len(l), func(i int) bool { return l[i].At > at+.05 })
		to = l[max(i-1, 0)].Offset
	}
	s.watchAt(min(max(to, 0), m.Size-1))
}
