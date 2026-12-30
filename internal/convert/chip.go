package convert

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Chip is the graphics chip of the server, which converts a picture many times faster than
// the processor.
type Chip struct {
	Device string // /dev/dri/renderD128, "" when it can't be used
	Why    string // it can't be used
	// Missing is true when there is none in the container at all, which is no error.
	Missing bool

	lowPower bool // only its simpler encoder works, as on the newest of Intel
	tonemapx bool // ffmpeg can make HDR normal on the processor
}

const (
	devices  = "/dev/dri/renderD*"
	testTime = 20 * time.Second
)

// Chip looks once what the graphics chip can do, by having it convert a second of video.
func (e *Engine) Chip() Chip {
	e.once.Do(func() { e.chip = e.look() })
	return e.chip
}

func (e *Engine) look() Chip {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return Chip{Why: ErrNoFFmpeg.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), testTime)
	defer cancel()
	out := Chip{}
	filters, _ := command(ctx, bin, "-hide_banner", "-filters").Output()
	out.tonemapx = strings.Contains(string(filters), " tonemapx ")
	list, _ := filepath.Glob(devices)
	if len(list) == 0 {
		out.Missing, out.Why = true, "the container has no graphics chip (/dev/dri)"
		e.Log.Info("pictures are converted on the processor", "why", out.Why)
		return out
	}
	for _, device := range list {
		if why := closed(device); why != "" {
			out.Why = why
			continue
		}
		for _, lowPower := range []bool{false, true} {
			try := Chip{Device: device, lowPower: lowPower, tonemapx: out.tonemapx}
			args := append(try.open(), "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=24:d=1", "-vf", try.upload(false)+",scale_vaapi=w=640:h=360:format=nv12")
			args = append(append(args, try.encoder(1_000_000)...), "-f", "null", "-")
			text, err := command(ctx, bin, append([]string{"-hide_banner", "-nostdin", "-loglevel", "error"}, args...)...).CombinedOutput()
			if err == nil {
				e.Log.Info("the graphics chip can convert pictures", "device", device, "lowPower", lowPower)
				return try
			}
			out.Why = "it failed on a test: " + firstLine(string(text), err)
		}
	}
	e.Log.Warn("the graphics chip can't be used, so pictures are converted on the processor", "why", out.Why)
	return out
}

// closed tells why seer may not use a device.
func closed(device string) string {
	f, err := os.OpenFile(device, os.O_RDWR, 0)
	if err == nil {
		_ = f.Close()
		return ""
	}
	if errors.Is(err, fs.ErrPermission) {
		if fi, e := os.Stat(device); e == nil {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok {
				return fmt.Sprintf("seer may not use %s: add its group, %d, to group_add in the compose file", device, st.Gid)
			}
		}
	}
	return err.Error()
}

func firstLine(text string, err error) string {
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return err.Error()
}

// open is what ffmpeg needs before the input, to encode on the chip.
func (c Chip) open() []string {
	return []string{"-init_hw_device", "vaapi=va:" + c.Device, "-filter_hw_device", "va"}
}

// decode has the chip read the picture too. ffmpeg does it itself when the chip can't.
func (c Chip) decode() []string {
	return []string{"-hwaccel", "vaapi", "-hwaccel_device", "va", "-hwaccel_output_format", "vaapi"}
}

// upload brings a picture to the chip that isn't there yet.
func (c Chip) upload(tenBit bool) string {
	if tenBit {
		return "format=p010|vaapi,hwupload"
	}
	return "format=nv12|vaapi,hwupload"
}

func (c Chip) encoder(bits int) []string {
	out := []string{"-c:v", "h264_vaapi", "-profile:v", "high", "-bf", "0", "-rc_mode", "VBR"}
	if c.lowPower {
		out = append(out, "-low_power", "1")
	}
	return append(out, rate(bits)...)
}

func rate(bits int) []string {
	return []string{"-b:v", fmt.Sprint(bits), "-maxrate", fmt.Sprint(bits * 5 / 4), "-bufsize", fmt.Sprint(bits * 2)}
}
