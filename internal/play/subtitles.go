package play

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Style is how somebody wants subtitles, on every screen.
type Style struct {
	// Size is a percentage of the usual size.
	Size int `json:"size"`
	// Position is how high the text stands: the part of the picture, in
	// percent, that is below it. Without AvoidBars it is a part of the screen.
	Position int `json:"position"`
	// AvoidBars keeps the text inside the picture. Without it the text can be
	// in a black bar, but never halfway.
	AvoidBars bool `json:"avoidBars"`
	Look
}

// Look is what the letters look like. Each is one of a few names, which seer's
// own players know how to draw (web/src/subtitle-look.js and SubtitleLook.kt).
type Look struct {
	Font       string `json:"font"`
	Colour     string `json:"colour"`
	Outline    string `json:"outline"`
	Shadow     string `json:"shadow"`
	Background string `json:"background"`
}

var usualStyle = Style{Size: 100, Position: 6, AvoidBars: true, Look: Look{"standard", "white", "normal", "soft", "none"}}

// What a TV with Google's player makes of them. It has its own fonts, and one
// kind of edge at a time.
var (
	tvFonts       = map[string]string{"standard": "SANS_SERIF", "narrow": "SANS_SERIF", "rounded": "CASUAL", "serif": "SERIF", "typewriter": "MONOSPACED_SANS_SERIF"}
	tvColours     = map[string]string{"white": "#FFFFFFFF", "grey": "#BFBFBFFF", "yellow": "#FFE24AFF", "green": "#7DF08AFF", "cyan": "#6FE8FFFF"}
	tvBackgrounds = map[string]string{"none": "#00000000", "half": "#00000099", "black": "#000000FF"}
	outlines      = map[string]bool{"none": true, "thin": true, "normal": true, "thick": true}
	shadows       = map[string]bool{"none": true, "soft": true, "strong": true}
)

// or fills in what is missing or unknown, as an older app doesn't send all of it.
func (l Look) or(o Look) Look {
	if tvFonts[l.Font] == "" {
		l.Font = o.Font
	}
	if tvColours[l.Colour] == "" {
		l.Colour = o.Colour
	}
	if !outlines[l.Outline] {
		l.Outline = o.Outline
	}
	if !shadows[l.Shadow] {
		l.Shadow = o.Shadow
	}
	if tvBackgrounds[l.Background] == "" {
		l.Background = o.Background
	}
	return l
}

func (s Style) clean() Style {
	s.Size, s.Position = min(max(s.Size, 50), 300), min(max(s.Position, 0), 90)
	s.Look = s.Look.or(usualStyle.Look)
	return s
}

// Bars are the black bars above and below the picture, in percent of the
// height they are part of.
type Bars struct {
	Top    float64 `json:"top"`
	Bottom float64 `json:"bottom"`
}

func (b Bars) ok() bool { return b.Top >= 0 && b.Bottom >= 0 && b.Top+b.Bottom < 70 }

// onScreen adds the bars a 16:9 screen gets around a wide picture to those
// that are in the video itself.
func (b Bars) onScreen(width, height int) Bars {
	if width <= 0 || height <= 0 {
		return b
	}
	part := min(1, (16.0/9)/(float64(width)/float64(height)))
	around := (1 - part) / 2 * 100
	return Bars{around + b.Top*part, around + b.Bottom*part}
}

// lineHeight is the height of a line on a TV at the usual size, in percent of
// the screen.
const lineHeight = 6.0

// gap is what stays free between text and the edge of the picture.
const gap = 1.0

// place gives how far the bottom of a text of this height is from the bottom
// of the screen. The web player does the same (placeSubtitle in playing.js).
func (s Style) place(height float64, bars Bars) float64 {
	at, top := float64(s.Position), 100-bars.Top
	if s.AvoidBars {
		at = bars.Bottom + at*(top-bars.Bottom)/100
	}
	if bars.Bottom > gap && at < bars.Bottom+gap && (s.AvoidBars || at+height > bars.Bottom) {
		if at = bars.Bottom + gap; !s.AvoidBars && height+gap <= bars.Bottom {
			at = bars.Bottom - height // there is room in the bar for all of it
		}
	}
	if at+height > top && (bars.Top <= gap || s.AvoidBars || at < top) {
		at = top - height
		if bars.Top > gap {
			at -= gap
		}
	}
	return max(at, 0)
}

// A delay goes in steps of this, up to the most, in seconds. Below zero the
// text comes earlier.
const (
	stepDelay = .25
	maxDelay  = 60
)

func cleanDelay(d float64) float64 {
	return min(max(math.Round(d/stepDelay)*stepDelay, -maxDelay), maxDelay)
}

type cue struct {
	from, to time.Duration
	text     string
}

// vttTime reads "01:02:03.456", of which the hours can be missing.
func vttTime(s string) time.Duration {
	var seconds float64
	for _, part := range strings.Split(s, ":") {
		n, _ := strconv.ParseFloat(part, 64)
		seconds = seconds*60 + n
	}
	return time.Duration(math.Round(seconds*1000)) * time.Millisecond
}

func writeTime(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// delayed moves the cues in time. What would end before the video starts goes.
func delayed(cues []cue, delay float64) []cue {
	if delay == 0 {
		return cues
	}
	by := time.Duration(delay * float64(time.Second))
	out := make([]cue, 0, len(cues))
	for _, c := range cues {
		if c.to+by > 0 {
			out = append(out, cue{max(c.from+by, 0), c.to + by, c.text})
		}
	}
	return out
}

var cueTiming = regexp.MustCompile(`^\s*((?:\d+:)?\d{2}:\d{2}\.\d{3})\s+-->\s+((?:\d+:)?\d{2}:\d{2}\.\d{3})`)

// readVTT reads the cues of a WebVTT, without where they should stand.
func readVTT(s string) []cue {
	var out []cue
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	for _, block := range strings.Split(s, "\n\n") {
		lines := strings.Split(strings.Trim(block, "\n"), "\n")
		for i, l := range lines {
			if m := cueTiming.FindStringSubmatch(l); m != nil {
				if text := strings.TrimSpace(strings.Join(lines[i+1:], "\n")); text != "" {
					out = append(out, cue{vttTime(m[1]), vttTime(m[2]), text})
				}
				break
			}
		}
	}
	return out
}

func writeVTT(cues []cue, settings func(lines int) string) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n")
	for _, c := range cues {
		fmt.Fprintf(&b, "\n%s --> %s%s\n%s\n", writeTime(c.from), writeTime(c.to), settings(strings.Count(c.text, "\n")+1), c.text)
	}
	return b.String()
}

// sameFiles tells whether a TV needs no other files for o: those only say where
// the text stands.
func (s Style) sameFiles(o Style) bool {
	return s.Size == o.Size && s.Position == o.Position && s.AvoidBars == o.AvoidBars
}

// line is where the top of a text of n lines comes on a TV, in percent.
func (s Style) line(n int, bars Bars) float64 {
	height := float64(n) * lineHeight * float64(s.Size) / 100
	return max(0, 100-s.place(height, bars)-height)
}

// tvVTT puts the lines where the style wants them. A TV only follows what is in
// the file.
func tvVTT(cues []cue, s Style, bars Bars) string {
	return writeVTT(cues, func(n int) string { return fmt.Sprintf(" line:%.1f%%", s.line(n, bars)) })
}

// The TV gets the subtitle that is on at every one of these heights, so it can
// go up and down without starting the video again.
const (
	stepPosition = 2
	maxPosition  = 50
)

// It also gets it this many steps earlier and later, at the height it has.
const delaySteps = 16

// nearest picks from those heights the one that brings text of the size the TV
// has now closest to where the style wants it. loaded is the style the TV got
// its files with. It is false when none does.
func nearest(want, loaded Style, bars Bars) (int, bool) {
	if want.AvoidBars != loaded.AvoidBars || want.Position > maxPosition {
		return 0, false
	}
	target := want.line(2, bars)
	best, off := 0, math.Inf(1)
	for p := 0; p <= maxPosition; p += stepPosition {
		s := loaded
		s.Position = p
		if d := math.Abs(s.line(2, bars) - target); d < off || d == off && p <= want.Position {
			best, off = p, d
		}
	}
	return best, off <= stepPosition
}

// tvStyle is how a TV draws them.
func (s Style) tvStyle() map[string]any {
	l, edge := s.Look.or(usualStyle.Look), "OUTLINE"
	if l.Outline == "none" {
		if edge = "DROP_SHADOW"; l.Shadow == "none" {
			edge = "NONE"
		}
	}
	return map[string]any{"fontScale": float64(s.Size) / 100, "foregroundColor": tvColours[l.Colour], "backgroundColor": tvBackgrounds[l.Background],
		"edgeType": edge, "edgeColor": "#000000FF", "fontGenericFamily": tvFonts[l.Font], "windowType": "NONE"}
}
