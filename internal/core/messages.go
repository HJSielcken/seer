package core

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// What people read in emails, push messages and webhooks. The history has
// lines of its own (history.go), which are read back from the database.

// Sentence gives text a capital and a full stop. Names that start small, like
// seer and qBittorrent, stay as they are.
func Sentence(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	word, _, _ := strings.Cut(text, " ")
	if word != "seer" && !strings.Contains(word, "://") && !strings.ContainsFunc(word, unicode.IsUpper) {
		r, n := utf8.DecodeRuneInString(text)
		text = string(unicode.ToUpper(r)) + text[n:]
	}
	if !strings.ContainsRune(".!?…", rune(text[len(text)-1])) && !strings.HasSuffix(text, "…") {
		text += "."
	}
	return text
}

// partName says what of a series something is: "Season 1, episode 5", or
// "Season 1" for a whole one. It is "" for a movie.
func partName(season *int, episodes []int) string {
	if season == nil {
		return ""
	}
	name := "Specials"
	if *season > 0 {
		name = "Season " + strconv.Itoa(*season)
	}
	switch len(episodes) {
	case 0:
		return name
	case 1:
		return name + ", episode " + strconv.Itoa(episodes[0])
	}
	nums := make([]string, len(episodes))
	for i, e := range episodes {
		nums[i] = strconv.Itoa(e)
	}
	return name + ", episodes " + strings.Join(nums[:len(nums)-1], ", ") + " and " + nums[len(nums)-1]
}

// downloadPart is partName of a download. A season pack is a whole season.
func downloadPart(season *int, episodes []int, title string) string {
	if len(episodes) > 1 && len(release.Parse(title).Episodes) == 0 {
		episodes = nil
	}
	return partName(season, episodes)
}

// failedText says why a download failed. reason is as it stands in the
// history.
func failedText(part, reason string, again bool) string {
	text := reason
	if part != "" {
		text = part + " failed: " + reason
		for from, to := range map[string]string{
			"No progress":                    "made no progress",
			"Can't add this to the library:": "can't be added to the library:",
			"Contains":                       "contains",
		} {
			if rest, ok := strings.CutPrefix(reason, from); ok {
				text = part + " " + to + rest
			}
		}
	}
	text = Sentence(text)
	if again {
		text += " Searching for another download."
	}
	return text
}

// requestText is "Anna requests season 2.", or without a part, as for a
// movie, "Requested by Anna.".
func requestText(who, part string) string {
	if part == "" {
		return "Requested by " + who + "."
	}
	return who + " requests " + part + "."
}

// requestPart names what of a series a request is about, or "".
func requestPart(seasons []int, choice string) string {
	switch {
	case len(seasons) > 0:
		return seasonList(seasons)
	case choice == MonitorFirst || choice == MonitorLatest:
		return "the " + monitorNames[choice]
	}
	return monitorNames[choice]
}

// languageName is the English name of a subtitle language like "nl".
func languageName(code string) string {
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	return display.English.Tags().Name(tag)
}

// diskName starts the name of an outage that is about disk space.
const diskName = "Disk space on "

// headline is the title of a message and what it is about. What breaks says
// both in one line, and has nothing left for the second.
func headline(e store.Event) (head, about string) {
	path, disk := strings.CutPrefix(e.Title, diskName)
	switch {
	case e.Kind == EventBroken && disk:
		return "Not enough disk space on " + path, ""
	case e.Kind == EventBroken:
		return e.Title + " doesn't work", ""
	case e.Kind == EventSolved && disk:
		return "Enough disk space on " + path + " again", ""
	case e.Kind == EventSolved:
		return e.Title + " works again", ""
	case eventTitles[e.Kind] == "":
		return e.Kind, e.Title
	}
	return eventTitles[e.Kind], e.Title
}

// subject is a headline on one line.
func subject(head, about string) string {
	if about == "" {
		return head
	}
	return head + ": " + about
}

// howLong is a duration in words: "20 minutes", "2 hours", "3 days".
func howLong(d time.Duration) string {
	n, unit := int(d.Round(time.Minute)/time.Minute), "minute"
	switch {
	case d >= 48*time.Hour:
		n, unit = int(d.Round(24*time.Hour)/(24*time.Hour)), "day"
	case d >= 90*time.Minute:
		n, unit = int(d.Round(time.Hour)/time.Hour), "hour"
	}
	return fmt.Sprintf("%d %s", n, pluralWord(n, unit))
}

// troubles are errors of what seer connects to, in words. The first that
// matches counts.
var troubles = []struct {
	re   *regexp.Regexp
	text string
}{
	{regexp.MustCompile(`without a list of results`), "Gave another page than the search results. Usually works again later."},
	{regexp.MustCompile(`no results for a test search`), "Found nothing in a test search."},
	{regexp.MustCompile(`flaresolverr could not pass|error solving the challenge`), "FlareSolverr can't get past the Cloudflare check."},
	{regexp.MustCompile(`flaresolverr was still busy`), "FlareSolverr took too long to get past the Cloudflare check."},
	{regexp.MustCompile(`flaresolverr gave no usable answer`), "FlareSolverr gave no usable answer."},
	{regexp.MustCompile(`flaresolverr can't be reached|flaresolverr:`), "seer can't reach FlareSolverr."},
	{regexp.MustCompile(`cloudflare check`), "Blocks seer. FlareSolverr can help."},
	{regexp.MustCompile(`wants a captcha`), "Wants a captcha. Sign in there once with your browser."},
	{regexp.MustCompile(`timeout|timed out|deadline`), "No answer."},
	{regexp.MustCompile(`no such host|lookup .* on|dial tcp: lookup`), "The address doesn't exist, or seer can't find it."},
	{regexp.MustCompile(`connection refused|connection reset|no route|unreachable|eof\b`), "seer can't connect."},
	{regexp.MustCompile(`certificate|x509|tls`), "Invalid certificate."},
	{regexp.MustCompile(`login failed`), "Wrong username or password."},
	{regexp.MustCompile(`\b(401|unauthori[sz]ed)\b|api ?key`), "The API key isn't accepted."},
	{regexp.MustCompile(`\b(403|forbidden)\b|cloudflare|captcha`), "Blocks seer."},
	{regexp.MustCompile(`\b429\b|too many requests`), "Too many searches. Usually works again later."},
	{regexp.MustCompile(`\b404\b`), "Nothing at this address."},
	{regexp.MustCompile(`\b5\d\d\b`), "Has a problem of its own. Usually works again later."},
	{regexp.MustCompile(`invalid character|unmarshal|xml|parse|syntax`), "Unreadable answer."},
}

// trouble says in words what an error means, or "" when it doesn't know.
func trouble(raw string) string {
	raw = strings.ToLower(raw)
	i := slices.IndexFunc(troubles, func(t struct {
		re   *regexp.Regexp
		text string
	}) bool {
		return t.re.MatchString(raw)
	})
	if i < 0 {
		return ""
	}
	return troubles[i].text
}
