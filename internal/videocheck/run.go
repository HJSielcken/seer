// Package videocheck looks for damage in a video file: it has ffmpeg read all
// of it and decode the picture and the sound, and tells at which times
// something is wrong. It changes nothing.
package videocheck

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Options say what to check.
type Options struct {
	From, To float64 // seconds; To 0 is until the end
	// Quick only reads the file, which finds holes and a file that is cut off,
	// but not a damaged picture.
	Quick bool
}

// lead is how much before a part is read too: a decoder complains about the
// first pictures after a jump, also of a good file.
const lead = 10

// ErrNoFFmpeg is returned where seer runs without its image.
var ErrNoFFmpeg = errors.New("ffmpeg isn't installed here; it is in seer's Docker image")

// Check is a check that runs or is done.
type Check struct {
	opts Options

	mu       sync.Mutex
	duration float64 // what the file says, 0 while unknown
	start    float64 // the time of the first picture, as the file counts
	streams  []*stream
	shown    times // decoded pictures
	size     string
	errs     []problem
	other    []problem
	last     string // the last thing ffmpeg said before it gave up
	failed   bool   // ffmpeg gave up
	done     bool
}

// New is a check that hasn't started.
func New(o Options) *Check { return &Check{opts: o} }

func (o Options) args(path string) []string {
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "level+info",
		// A video can't make it open anything else.
		"-protocol_whitelist", "file", "-format_whitelist", "matroska,mov,avi,mpegts,asf,mpeg,flv",
		"-copyts", "-err_detect", "crccheck", "-threads", strconv.Itoa(max(1, runtime.NumCPU()/2))}
	from := max(o.From-lead, 0)
	if from > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", from))
	}
	if o.To > 0 {
		args = append(args, "-t", fmt.Sprintf("%.3f", o.To-from+1))
	}
	args = append(args, "-i", "file:"+path)
	tracks := []string{"-map", "0:V:0?", "-map", "0:a?"}
	// One line for each packet, on stdout.
	args = append(append(args, tracks...), "-c", "copy", "-flush_packets", "1", "-f", "framecrc", "pipe:1")
	if !o.Quick {
		// One line for each picture, between the errors on stderr.
		args = append(append(args, tracks...), "-fps_mode", "passthrough", "-noautoscale", "-vf", "showinfo=checksum=0", "-f", "null", "-")
	}
	return args
}

// Run does the check. What is wrong with the file is in Report; an error means
// that it couldn't be checked.
func (c *Check) Run(ctx context.Context, path string) error {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return ErrNoFFmpeg
	}
	cmd := exec.CommandContext(ctx, bin, c.opts.args(path)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Whoever is watching goes first.
	_ = syscall.Setpriority(syscall.PRIO_PGRP, cmd.Process.Pid, 19)
	var wg sync.WaitGroup
	wg.Go(func() { eachLine(stdout, c.packet) })
	wg.Go(func() { eachLine(stderr, c.message) })
	wg.Wait()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.failed, c.done = err != nil, true
	return nil
}

// eachLine reads to the end whatever comes, as ffmpeg waits otherwise. Of a
// very long line it only gives the start.
func eachLine(r io.Reader, fn func(string)) {
	b := bufio.NewReaderSize(r, 64<<10)
	for {
		line, more, err := b.ReadLine()
		if err != nil {
			return
		}
		text := string(line)
		for more && err == nil {
			_, more, err = b.ReadLine()
		}
		fn(text)
	}
}

type stream struct {
	kind   string // video or audio
	tick   float64
	times  times
	latest float64
	bytes  map[int]int64 // by second
}

// packet reads a line of framecrc: "#tb 0: 1/1000", "#media_type 0: video" or
// "0, dts, pts, duration, size, checksum".
func (c *Check) packet(line string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if name, ok := strings.CutPrefix(line, "#"); ok {
		name, value, _ := strings.Cut(name, ": ")
		name, number, _ := strings.Cut(name, " ")
		i, err := strconv.Atoi(number)
		if err != nil || i < 0 || i > 200 {
			return
		}
		for len(c.streams) <= i {
			c.streams = append(c.streams, &stream{bytes: map[int]int64{}, latest: -1})
		}
		switch name {
		case "tb":
			a, b, _ := strings.Cut(value, "/")
			n, _ := strconv.ParseFloat(a, 64)
			if d, _ := strconv.ParseFloat(b, 64); d > 0 {
				c.streams[i].tick = n / d
			}
		case "media_type":
			c.streams[i].kind = value
		}
		return
	}
	var v [5]int64
	parts := strings.Split(line, ",")
	if len(parts) < 6 {
		return
	}
	for i := range v {
		n, err := strconv.ParseInt(strings.TrimSpace(parts[i]), 10, 64)
		if err != nil {
			return // no time
		}
		v[i] = n
	}
	if v[0] < 0 || int(v[0]) >= len(c.streams) {
		return
	}
	s := c.streams[v[0]]
	at := float64(v[2])*s.tick - c.start
	if s.kind == "audio" && s.latest >= 0 && at < s.latest-0.5 {
		c.note(&c.other, problem{at, s.latest, kindTime, fmt.Sprintf("the time of %s jumps back from %s to %s", c.name(int(v[0])), Clock(s.latest), Clock(at))})
	}
	s.latest = at
	s.times.add(at, float64(v[3])*s.tick)
	s.bytes[int(max(at, 0))] += v[4]
}

func (c *Check) name(i int) string {
	if c.streams[i].kind == "video" {
		return "the picture"
	}
	n, all := 0, 0
	for j, s := range c.streams {
		if s.kind == "audio" {
			if all++; j <= i {
				n++
			}
		}
	}
	if all == 1 {
		return "the sound"
	}
	return fmt.Sprintf("sound track %d", n)
}

var (
	reDuration = regexp.MustCompile(`^\[info\] +Duration: (\d+):(\d+):([\d.]+), start: (-?[\d.]+)`)
	reShown    = regexp.MustCompile(`\bpts_time:(-?[\d.]+) .*?\bduration_time:([\d.]+)`)
	reSize     = regexp.MustCompile(` s:(\d+x\d+) `)
	reLevel    = regexp.MustCompile(`^((?:\[[^\]]*\] )*)\[(error|fatal|panic|warning)\] (.*)$`)
	reDamage   = regexp.MustCompile(`(?i)corrupt|invalid|ended prematurely|truncat|damaged`)
	reAddress  = regexp.MustCompile(` @ 0x[0-9a-f]+`)
	// What it says as it gives up; what comes before tells why.
	reGivesUp = regexp.MustCompile(`^(Error opening (input|output) files?|Conversion failed)`)
)

// message reads a line of ffmpeg's log.
func (c *Check) message(line string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.HasPrefix(line, "[Parsed_showinfo") {
		if m := reShown.FindStringSubmatch(line); m != nil {
			at, _ := strconv.ParseFloat(m[1], 64)
			long, _ := strconv.ParseFloat(m[2], 64)
			at -= c.start
			c.shown.add(at, long)
			if m := reSize.FindStringSubmatch(line); m != nil {
				if c.size != "" && c.size != m[1] {
					c.note(&c.other, problem{at, at, kindFormat, fmt.Sprintf("the size of the picture changes from %s to %s", c.size, m[1])})
				}
				c.size = m[1]
			}
		}
		return
	}
	if m := reDuration.FindStringSubmatch(line); m != nil && c.duration == 0 {
		h, _ := strconv.ParseFloat(m[1], 64)
		min, _ := strconv.ParseFloat(m[2], 64)
		s, _ := strconv.ParseFloat(m[3], 64)
		c.duration = h*3600 + min*60 + s
		c.start, _ = strconv.ParseFloat(m[4], 64)
		return
	}
	m := reLevel.FindStringSubmatch(line)
	if m == nil || m[2] == "warning" && !reDamage.MatchString(m[3]) {
		return
	}
	text := reAddress.ReplaceAllString(m[1], "") + m[3]
	if !reGivesUp.MatchString(m[3]) {
		c.last = text
	}
	c.note(&c.errs, problem{c.now(), c.now(), kindDamage, text})
}

// now is about where ffmpeg is: at the last picture, or without decoding at
// the last packet.
func (c *Check) now() float64 {
	if !c.opts.Quick && len(c.shown) > 0 {
		return max(c.shown[len(c.shown)-1].at, 0)
	}
	at := 0.0
	if c.opts.Quick {
		for _, s := range c.streams {
			at = max(at, s.latest)
		}
	}
	return at
}

// most is how much is kept of a file with errors everywhere.
const most = 20_000

func (c *Check) note(list *[]problem, p problem) {
	if len(*list) < most {
		*list = append(*list, p)
	}
}

// Clock writes seconds as 1:02:03.
func Clock(seconds float64) string {
	d := time.Duration(max(seconds, 0) * float64(time.Second)).Truncate(time.Second)
	return fmt.Sprintf("%d:%02d:%02d", int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60)
}

// ParseClock reads "1:02:03", "32:50" or a number of seconds.
func ParseClock(text string) (float64, error) {
	bad := fmt.Errorf("%q is no time: write 32:50, 1:02:03 or a number of seconds", text)
	parts := strings.Split(strings.TrimSpace(text), ":")
	if len(parts) > 3 {
		return 0, bad
	}
	out := 0.0
	for _, p := range parts {
		n, err := strconv.ParseFloat(p, 64)
		if err != nil || !(n >= 0 && n < 1e6) || len(parts) > 1 && p != parts[0] && n >= 60 {
			return 0, bad
		}
		out = out*60 + n
	}
	return out, nil
}
