package subs

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// Cue is one subtitle: when it shows and what it says.
type Cue struct {
	Number string // as in the file, usually counting from 1
	Timing string // "00:00:01,000 --> 00:00:02,000"
	Text   string // lines separated by \n
}

var (
	reTiming   = regexp.MustCompile(`^\s*\d{1,3}:\d{2}:\d{2}[,.]\d{1,3}\s*-->\s*\d{1,3}:\d{2}:\d{2}[,.]\d{1,3}.*$`)
	reNumber   = regexp.MustCompile(`^\s*\d+\s*$`)
	reFontTags = regexp.MustCompile(`(?i)</?font[^>]*>`)
)

// Decode turns a subtitle file into text: UTF-8 or UTF-16 with a byte order
// mark, plain UTF-8, or else Windows-1252, with LF line endings.
func Decode(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\xff\xfe")), bytes.HasPrefix(data, []byte("\xfe\xff")):
		if dec, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data); err == nil {
			data = dec
		}
	case !utf8.Valid(data):
		if dec, err := charmap.Windows1252.NewDecoder().Bytes(data); err == nil {
			data = dec
		}
	}
	s := strings.TrimPrefix(string(data), "\ufeff")
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// ParseSRT reads the cues of an SRT. A cue starts at its timing line, so
// blank lines inside a cue and missing ones between cues do no harm.
func ParseSRT(data []byte) []Cue {
	var out []Cue
	lines := strings.Split(Decode(data), "\n")
	var text []string
	number := ""
	finish := func() {
		if len(out) > 0 {
			out[len(out)-1].Text = strings.Trim(strings.Join(text, "\n"), "\n ")
		}
		text = nil
	}
	for i, l := range lines {
		switch {
		case reTiming.MatchString(l):
			finish()
			out = append(out, Cue{Number: number, Timing: strings.TrimSpace(l)})
			number = ""
		case i+1 < len(lines) && reNumber.MatchString(l) && reTiming.MatchString(lines[i+1]):
			number = strings.TrimSpace(l)
		default:
			text = append(text, l)
		}
	}
	finish()
	return out
}

// FormatSRT writes cues as an SRT, leaving out empty ones.
func FormatSRT(cues []Cue) []byte {
	var b bytes.Buffer
	n := 0
	for _, c := range cues {
		if strings.TrimSpace(c.Text) == "" {
			continue
		}
		if n++; n > 1 {
			b.WriteByte('\n')
		}
		num := c.Number
		if num == "" {
			num = fmt.Sprint(n)
		}
		fmt.Fprintf(&b, "%s\n%s\n%s\n", num, c.Timing, c.Text)
	}
	return b.Bytes()
}

// srtTiming formats a timing line.
func srtTiming(start, end time.Duration) string {
	f := func(d time.Duration) string {
		ms := max(d, 0).Milliseconds()
		return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
	}
	return f(start) + " --> " + f(end)
}
