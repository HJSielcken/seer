package subs

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

var (
	reHIBrackets = regexp.MustCompile(`\[[^\]\n]*\]|\([^)\n]*\)|♪[^♪\n]*♪?`)
	reSpeaker    = regexp.MustCompile(`(?m)^(- ?)?[A-Z][A-Z0-9 .'-]{1,30}:\s*`)
	reTags       = regexp.MustCompile(`(?i)</?font[^>]*>`)
	reBlankLines = regexp.MustCompile(`\n{3,}`)
)

// Clean normalises an SRT: UTF-8, LF line endings, no font tags, and with
// stripHI also without [SOUND] cues and SPEAKER: labels. Cues left empty
// keep their timing with an empty line, which players ignore.
func Clean(data []byte, stripHI bool) []byte {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		if dec, err := charmap.Windows1252.NewDecoder().Bytes(data); err == nil {
			data = dec
		}
	}
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	s = reTags.ReplaceAllString(s, "")
	if stripHI {
		var out []string
		for _, block := range strings.Split(s, "\n\n") {
			lines := strings.Split(block, "\n")
			if len(lines) < 3 {
				out = append(out, block)
				continue
			}
			var text []string
			for _, l := range lines[2:] {
				l = reHIBrackets.ReplaceAllString(l, "")
				l = reSpeaker.ReplaceAllString(l, "$1")
				l = strings.TrimSpace(l)
				if l != "" && l != "-" {
					text = append(text, l)
				}
			}
			if len(text) == 0 {
				continue // drop cues that were only sound descriptions
			}
			out = append(out, strings.Join(append(lines[:2], text...), "\n"))
		}
		s = strings.Join(out, "\n\n")
	}
	s = reBlankLines.ReplaceAllString(strings.TrimSpace(s), "\n\n") + "\n"
	return []byte(s)
}
