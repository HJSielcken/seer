package subs

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// gone marks a removed byte while a cue is being cleaned, so that every rule
// still knows where it is in the original text.
const gone = '\x00'

const notes = "♪♫♬♩"

// lead is what may stand before the words of a line: removed parts, spaces,
// formatting and the dash of a second speaker.
const lead = `(?:[\x00\s]|<[^>\n]*>|\{[^}\n]*\}|[-–—])*`

var (
	reBrackets = regexp.MustCompile(`\[[^\[\]]*\]|\([^()]*\)|【[^】]*】|（[^）]*）|［[^］]*］`)
	// "JOHN:", "MAN #2:", "DR. O'NEIL:"
	reSpeaker = regexp.MustCompile(`(?m)^` + lead + `([\p{Lu}\p{N}][\p{Lu}\p{N}\x00 .,'’&#/-]*:)`)
	// What is left of "John [on phone]:" and "[JOHN]:"
	reSpeakerRest = regexp.MustCompile(`(?m)^` + lead + `(\p{Lu}[\p{L}\p{N} .'’&#-]{0,30}\x00[\x00 ]*:|:)`)
	reFormat      = regexp.MustCompile(`</?[a-zA-Z][^>\n]*>|\{\\[^}\n]*\}`)
	rePair        = regexp.MustCompile(`<i>[\x00\s]*</i>|<b>[\x00\s]*</b>|<u>[\x00\s]*</u>`)
	reSpaces      = regexp.MustCompile(` {2,}`)
	reBeforeMark  = regexp.MustCompile(`( +)\x00[\x00 ]*[,.!?;:]`)
	reDash        = regexp.MustCompile(`(?m)^(?:[\x00\s]|<[^>\n]*>|\{[^}\n]*\})*([-–—] ?)`)
	reFormatSpace = regexp.MustCompile(`^((?:<[^>]*>|\{\\[^}]*\})+) +`)
	reNextSpeaker = regexp.MustCompile(`\n(?:\s|<[^>\n]*>|\{[^}\n]*\})*[-–—]`)
	reBlankLines  = regexp.MustCompile(`\n{3,}`)
)

// Part is a piece of a cue's text, removed or kept.
type Part struct {
	Text    string `json:"text"`
	Removed bool   `json:"removed,omitempty"`
}

// StripHI removes what is only there for the hearing-impaired from the text
// of one cue: sounds in brackets (see asides for those that stay), names of speakers and song lyrics. It
// returns the text that is left and, when anything was removed, the original
// text in parts.
func StripHI(text string) (string, []Part) {
	b := []byte(text)
	removed := false
	erase := func(from, to int) {
		for i := from; i < to; i++ {
			b[i] = gone
		}
		removed = removed || to > from
	}
	kept := asides(b)
	for { // again for brackets inside brackets
		n := 0
		for _, m := range reBrackets.FindAllIndex(b, -1) {
			if b[m[0]] == '(' && slices.ContainsFunc(kept, func(k [2]int) bool { return k[0] <= m[0] && m[1] <= k[1] }) {
				continue
			}
			erase(m[0], m[1])
			n++
		}
		if n == 0 {
			break
		}
	}
	eraseLyrics(b, erase)
	for _, m := range reSpeaker.FindAllSubmatchIndex(b, -1) {
		if isSpeaker(string(b[m[2]:m[3]-1])) && !digitAt(b, m[3]) {
			erase(m[2], m[3])
		}
	}
	for _, m := range reSpeakerRest.FindAllSubmatchIndex(b, -1) {
		if removedBefore(b, m[3]-1) && !digitAt(b, m[3]) {
			erase(m[2], m[3])
		}
	}
	if !removed {
		return text, nil
	}
	eraseEmpty(b, text, erase)
	return tidy(b), parts(text, b)
}

// asides finds the round brackets that are part of a sentence, as in "He's not
// even (an ethnic) Sherpa.": there are words before them on their line, without
// a mark that ends or breaks off the sentence, and words after them.
func asides(b []byte) [][2]int {
	var out [][2]int
	open, depth := 0, 0
	for i, c := range b {
		switch {
		case c == '(':
			if depth == 0 {
				open = i
			}
			depth++
		case c == ')' && depth > 0:
			if depth--; depth == 0 && midSentence(b, open, i+1) {
				out = append(out, [2]int{open, i + 1})
			}
		}
	}
	return out
}

func midSentence(b []byte, from, to int) bool {
	words := func(t []byte) string { // without tags and formatting
		t = reBrackets.ReplaceAll(reFormat.ReplaceAll(t, nil), nil)
		return strings.Trim(string(t), " \n\"'”’“‘")
	}
	before := words(b[bytes.LastIndexByte(b[:from], '\n')+1 : from])
	if !hasWords([]byte(before)) || strings.ContainsRune(".!?…,;:-–—"+notes, lastRune(before)) {
		return false
	}
	rest := b[to:]
	if i := reNextSpeaker.FindIndex(rest); i != nil {
		rest = rest[:i[0]]
	}
	after := words(rest)
	return hasWords([]byte(after)) && !strings.HasPrefix(after, ":") // "John (on phone): Hi."
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

// isSpeaker wants two capitals, so that "I:" and "A:" stay.
func isSpeaker(s string) bool {
	n := 0
	for _, r := range s {
		if unicode.IsUpper(r) {
			n++
		}
	}
	return n >= 2 && len(s) <= 40
}

// digitAt is true for the minutes of "AT 12:30".
func digitAt(b []byte, i int) bool { return i < len(b) && b[i] >= '0' && b[i] <= '9' }

// removedBefore reports whether the nearest text before i was removed.
func removedBefore(b []byte, i int) bool {
	t := bytes.TrimRight(b[:i], " ")
	return len(t) > 0 && t[len(t)-1] == gone
}

// eraseLyrics removes what stands between music notes. Lyrics can go on over
// lines; without a closing note they end with their line.
func eraseLyrics(b []byte, erase func(from, to int)) {
	open := false
	for from := 0; from < len(b); {
		to := len(b)
		if i := bytes.IndexByte(b[from:], '\n'); i >= 0 {
			to = from + i
		}
		at := from
		first := bytes.TrimLeft(reFormat.ReplaceAll(b[from:to], nil), "\x00 ")
		if open && (bytes.HasPrefix(first, []byte("-")) || bytes.IndexAny(first, notes) == 0) {
			open = false // another speaker, or a line with its own notes
		}
		for at < to {
			i := bytes.IndexAny(b[at:to], notes)
			if open {
				end := to
				if i >= 0 {
					end = at + i + len("♪")
					open = false
				}
				eraseText(b, at, end, erase)
				at = end
				continue
			}
			if i < 0 {
				break
			}
			at += i
			erase(at, at+len("♪"))
			at += len("♪")
			// Only as long as another note follows do later lines belong to it.
			open = bytes.ContainsAny(b[at:], notes)
			if !open {
				if len(bytes.Trim(b[from:at], "\x00 -")) == 0 { // "♪ la la la"
					eraseText(b, at, to, erase)
				}
				break
			}
		}
		from = to + 1
	}
}

// eraseText erases b[from:to] but keeps formatting, whose other half may
// stand elsewhere in the cue.
func eraseText(b []byte, from, to int, erase func(from, to int)) {
	at := from
	for _, m := range reFormat.FindAllIndex(b[from:to], -1) {
		erase(at, from+m[0])
		at = from + m[1]
	}
	erase(at, to)
}

// eraseEmpty erases what the removed parts leave behind: lines without words,
// formatting around nothing, spaces before a comma, and the dash of a speaker
// who is now the only one.
func eraseEmpty(b []byte, text string, erase func(from, to int)) {
	for from := 0; from < len(b); {
		to := len(b)
		if i := bytes.IndexByte(b[from:], '\n'); i >= 0 {
			to = from + i
		}
		if line := b[from:to]; bytes.IndexByte(line, gone) >= 0 && !hasWords(line) {
			eraseText(b, from, to, erase)
			if to < len(b) {
				erase(to, to+1)
			} else if i := bytes.LastIndexByte(b[:from], '\n'); i >= 0 {
				erase(i, i+1)
			}
		}
		from = to + 1
	}
	if !hasWords(b) {
		erase(0, len(b))
		return
	}
	for { // again for <b><i></i></b>
		found := rePair.FindAllIndex(b, -1)
		for _, m := range found {
			erase(m[0], m[1])
		}
		if len(found) == 0 {
			break
		}
	}
	for _, m := range reBeforeMark.FindAllSubmatchIndex(b, -1) {
		erase(m[2], m[3])
	}
	if left := reDash.FindAllSubmatchIndex(b, -1); len(left) == 1 && len(reDash.FindAllString(text, 3)) > 1 {
		erase(left[0][2], left[0][3])
	}
}

func hasWords(b []byte) bool {
	return bytes.ContainsFunc(reFormat.ReplaceAll(b, nil), func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) })
}

// tidy takes the erased bytes out and the spaces they leave behind.
func tidy(b []byte) string {
	lines := strings.Split(string(bytes.ReplaceAll(b, []byte{gone}, nil)), "\n")
	for i, l := range lines {
		l = strings.TrimSpace(reSpaces.ReplaceAllString(l, " "))
		lines[i] = reFormatSpace.ReplaceAllString(l, "$1")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func parts(text string, b []byte) []Part {
	var out []Part
	for i := 0; i < len(b); {
		j := i
		for j < len(b) && (b[j] == gone) == (b[i] == gone) {
			j++
		}
		out = append(out, Part{Text: text[i:j], Removed: b[i] == gone})
		i = j
	}
	return out
}

// IsHI tells subtitles for the hearing-impaired from ordinary ones, which can
// have a few tagged cues too.
func IsHI(tagged, cues int) bool { return tagged > 0 && tagged*50 >= cues }

// CountHI counts the cues StripHI would change.
func CountHI(cues []Cue) int {
	n := 0
	for _, c := range cues {
		if _, p := StripHI(c.Text); p != nil {
			n++
		}
	}
	return n
}

// Clean normalises an SRT: UTF-8, LF line endings, no font tags, and with
// stripHI also without what is only there for the hearing-impaired.
func Clean(data []byte, stripHI bool) []byte { return clean(data, stripHI, nil) }

// CleanExcept is Clean with stripHI that leaves the cues with these indexes
// as they are.
func CleanExcept(data []byte, keep []int) []byte { return clean(data, true, keep) }

func clean(data []byte, stripHI bool, keep []int) []byte {
	s := reFontTags.ReplaceAllString(Decode(data), "")
	if stripHI {
		if cues := ParseSRT([]byte(s)); len(cues) > 0 {
			for i := range cues {
				if !slices.Contains(keep, i) {
					cues[i].Text, _ = StripHI(cues[i].Text)
				}
			}
			return FormatSRT(cues)
		}
	}
	return []byte(reBlankLines.ReplaceAllString(strings.TrimSpace(s), "\n\n") + "\n")
}
