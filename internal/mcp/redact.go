package mcp

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const hidden = "[hidden]"

// Secrets that seer doesn't know, by what they look like: cookies and keys of
// other apps in an address, a header or an error.
var secretLooks = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`magnet:\?[^\s"'<>]+`), "magnet:" + hidden}, // trackers in it can have a personal key
	{regexp.MustCompile(`(?i)([\w.-]*(?:api[_-]?key|token|password|passwd|passkey|authkey|rsskey|torrent_pass|secret|cookie|cf_clearance|bb_session|session|sid)["']?(?:=|%3D)["']?)[^\s&"'<>,;]+`), "${1}" + hidden},
	{regexp.MustCompile(`(?i)\b((?:proxy-)?authorization|(?:set-)?cookie|x-api-key|x-emby-token)(["']?:\s*)[^\r\n]+`), "${1}${2}" + hidden},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[\w.~+/=-]{16,}`), "${1} " + hidden},
	{regexp.MustCompile(`(://)[^/\s@"'<>]+@`), "${1}" + hidden + "@"},
}

// redactor hides secrets in everything that goes to Claude.
type redactor struct {
	known *strings.Replacer
	short *regexp.Regexp // of a few letters: only as a whole word
}

func newRedactor(secrets []string) redactor {
	var forms, short []string
	for _, s := range secrets {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		if len(s) < 6 {
			short = append(short, regexp.QuoteMeta(s))
			continue
		}
		quoted := strconv.Quote(s)
		for _, f := range []string{s, url.QueryEscape(s), url.PathEscape(s), quoted[1 : len(quoted)-1]} {
			if !slices.Contains(forms, f) {
				forms = append(forms, f)
			}
		}
	}
	// One secret can be the start of another.
	slices.SortFunc(forms, func(a, b string) int { return len(b) - len(a) })
	var pairs []string
	for _, f := range forms {
		pairs = append(pairs, f, hidden)
	}
	r := redactor{known: strings.NewReplacer(pairs...)}
	if len(short) > 0 {
		r.short = regexp.MustCompile(`(^|[^\pL\pN])(?:` + strings.Join(short, "|") + `)($|[^\pL\pN])`)
	}
	return r
}

func (r redactor) text(s string) string {
	s = r.known.Replace(s)
	if r.short != nil {
		s = r.short.ReplaceAllString(s, "${1}"+hidden+"${2}")
	}
	for _, l := range secretLooks {
		s = l.re.ReplaceAllString(s, l.with)
	}
	return s
}

var jsonString = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// json writes v as JSON, with every text in it redacted.
func (r redactor) json(v any) (string, error) {
	b, err := plainJSON(v)
	if err != nil {
		return "", err
	}
	return jsonString.ReplaceAllStringFunc(string(b), func(lit string) string {
		var s string
		if json.Unmarshal([]byte(lit), &s) != nil {
			return `"` + hidden + `"`
		}
		clean := r.text(s)
		if clean == s {
			return lit
		}
		b, _ := plainJSON(clean)
		return string(b)
	}), nil
}

// plainJSON leaves & and < as they are, which is shorter and easier to read.
func plainJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}
