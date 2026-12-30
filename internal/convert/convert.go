// Package convert makes a video that a device can't play into one that it can, while it is
// watched: another package, other sound, or another picture. ffmpeg does the work, on the
// graphics chip when there is one. The result is in pieces (HLS) that are only in memory.
package convert

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// ErrNoFFmpeg is for seer outside of its Docker image.
var ErrNoFFmpeg = errors.New("ffmpeg isn't installed here; it is in seer's Docker image")

// Engine starts the conversions.
type Engine struct {
	Log *slog.Logger

	once sync.Once
	chip Chip

	mu     sync.Mutex
	broken map[string]bool // ways of the chip that failed on a video
}

// Ready tells whether there is an ffmpeg.
func (e *Engine) Ready() bool { _, err := exec.LookPath("ffmpeg"); return err == nil }

// Want is what to make of a video.
type Want struct {
	Name     string // for the log
	Input    string // the address of the file
	Duration float64
	// Starts hears from which time on ffmpeg begins to read. It may be nil.
	Starts func(at float64)

	// Video and Audio are the numbers of the tracks, and Audio is -1 for none.
	Video, Audio int

	// CopyPicture keeps the picture as it is. Cuts are then the times it can be cut at (see
	// Cuts), and Tag is what the picture is called in an MP4, "" for the usual.
	CopyPicture bool
	Cuts        []float64
	Tag         string
	// PlainHDR leaves out what is only for Dolby Vision.
	PlainHDR bool

	// Else it becomes H.264, not larger than Width by Height and with Bits a second.
	Width, Height int
	Bits          int
	// Colours is what kind of HDR it is (HDR10, HLG or DOVI), "" for none.
	Colours string
	TenBit  bool

	// CopySound keeps the sound. Else it becomes AAC with at most Channels.
	CopySound bool
	Channels  int
}

const (
	pieceTime = 4.0 // seconds, of a picture that is converted
	leastTime = 5.0 // of one that is cut where it can be
	mostTime  = 30.0
	lastTime  = 1.0 // the last piece is not shorter
)

// Cuts chooses where to cut a video that keeps its picture, from the times of its whole
// pictures. It is false when those are not known or too far apart.
func Cuts(whole []float64, duration float64) ([]float64, bool) {
	out := []float64{0}
	for _, t := range whole {
		if t-out[len(out)-1] >= leastTime && duration-t >= lastTime {
			out = append(out, t)
		}
	}
	last := 0.0
	for _, t := range append(out[1:len(out):len(out)], duration) {
		if t-last > mostTime {
			return nil, false
		}
		last = t
	}
	return out, duration > 0
}

func evenly(duration float64) []float64 {
	out := []float64{0}
	for i := 1; duration-float64(i)*pieceTime >= lastTime; i++ {
		out = append(out, float64(i)*pieceTime)
	}
	return out
}

// Fit is the size of a picture that fits in another one, in even numbers.
func Fit(w, h, maxW, maxH int) (int, int) {
	if w <= 0 || h <= 0 {
		return maxW, maxH
	}
	by := min(1, float64(maxW)/float64(w), float64(maxH)/float64(h))
	even := func(n int) int { return max(int(math.Round(float64(n)*by/2))*2, 2) }
	return even(w), even(h)
}

// environment leaves out a proxy: ffmpeg only talks with seer itself.
func environment() []string {
	var out []string
	for _, x := range os.Environ() {
		name, _, _ := strings.Cut(x, "=")
		if !strings.HasSuffix(strings.ToLower(name), "_proxy") {
			out = append(out, x)
		}
	}
	return out
}

func command(ctx context.Context, bin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = environment()
	return cmd
}
