package subs

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ReplaceWord replaces find in the text of a cue, capitals and all. It leaves
// formatting such as <i> alone and, unless part is true, only takes whole
// words: "bunk" isn't in "bunker", but it is in "bunk's".
func ReplaceWord(text, find, to string, part bool) string {
	if find == "" {
		return text
	}
	tags := reFormat.FindAllStringIndex(text, -1)
	var b strings.Builder
	done := 0
	for from := 0; ; {
		i := strings.Index(text[from:], find)
		if i < 0 {
			break
		}
		at := from + i
		end := at + len(find)
		inTag := false
		for _, t := range tags {
			inTag = inTag || at < t[1] && end > t[0]
		}
		if inTag || !part && (joined(text, at) || joined(text, end)) {
			_, n := utf8.DecodeRuneInString(text[at:])
			from = at + n
			continue
		}
		b.WriteString(text[done:at])
		b.WriteString(to)
		from, done = end, end
	}
	b.WriteString(text[done:])
	return b.String()
}

// joined tells whether there is a letter or digit on both sides of i.
func joined(s string, i int) bool {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) }
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	after, _ := utf8.DecodeRuneInString(s[i:])
	return word(before) && word(after)
}

// CueText makes text fit in a cue: a blank line would end it there, and a
// timing line would start another.
func CueText(text string) (string, error) {
	if strings.Contains(text, "-->") {
		return "", errors.New(`the text of a line can't have "-->" in it`)
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n"), nil
}

// CheckTiming tells whether a timing line is one that ends after it starts.
func CheckTiming(timing string) error {
	var h1, m1, s1, ms1, h2, m2, s2, ms2 int
	_, err := fmt.Sscanf(strings.ReplaceAll(timing, ".", ","), "%d:%d:%d,%d --> %d:%d:%d,%d", &h1, &m1, &s1, &ms1, &h2, &m2, &s2, &ms2)
	if err != nil || m1 > 59 || s1 > 59 || m2 > 59 || s2 > 59 {
		return fmt.Errorf("%q is no time, such as 00:01:02,345 --> 00:01:04,000", timing)
	}
	if ((h2*60+m2)*60+s2)*1000+ms2 <= ((h1*60+m1)*60+s1)*1000+ms1 {
		return fmt.Errorf("%q ends before it starts", timing)
	}
	return nil
}
