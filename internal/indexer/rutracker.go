package indexer

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"

	"github.com/HJSielcken/seer/internal/release"
)

// RuTracker scrapes rutracker.org, which only searches for people with an
// account. Its lists have no magnet links, see Resolve.
type RuTracker struct {
	BaseURL  string
	Username string
	Password string
	Site     Site

	mu       sync.Mutex // held while reading a list, and signing in for it
	refused  error      // why signing in failed the last time
	refusedT time.Time
}

func (t *RuTracker) Name() string         { return "RuTracker" }
func (t *RuTracker) Supports(string) bool { return true }

var (
	ruRow   = regexp.MustCompile(`(?s)<tr[^>]*class="[^"]*\bhl-tr\b[^"]*"[^>]*>(.*?)</tr>`)
	ruLink  = regexp.MustCompile(`(?s)<a[^>]*class="[^"]*\btLink\b[^"]*"[^>]*href="viewtopic\.php\?t=(\d+)"[^>]*>(.*?)</a>`)
	ruSize  = regexp.MustCompile(`(?s)<td[^>]*class="[^"]*\btor-size\b[^"]*"[^>]*data-ts_text="(\d+)"`)
	ruSeeds = regexp.MustCompile(`(?s)class="[^"]*\bseedmed\b[^"]*"[^>]*>\s*(\d+)`)
	ruLeech = regexp.MustCompile(`(?s)class="[^"]*\bleechmed\b[^"]*"[^>]*>\s*(\d+)`)
	// Only someone who isn't signed in gets the form to do so.
	ruSignedOut = regexp.MustCompile(`name="login_username"`)
	ruCaptcha   = regexp.MustCompile(`name="cap_sid"`)
	// A list is in this table, also when nothing was found.
	ruList    = regexp.MustCompile(`id="tor-tbl"|Не найдено`)
	ruMessage = regexp.MustCompile(`(?s)<div[^>]*class="[^"]*\bmsg-main\b[^"]*"[^>]*>(.*?)</div>`)
	ruHead    = regexp.MustCompile(`(?s)<title>(.*?)</title>`)
)

func (t *RuTracker) Search(ctx context.Context, q Query) ([]release.Release, error) {
	// Series are there as "Сезон: 1 / Серии: 1-7 из 7", so an episode is
	// found by its season.
	text := SearchText(q)
	if q.Text == "" && q.Type == "tv" && q.Season > 0 {
		text = fmt.Sprintf("%s Сезон: %d", searchWords(q.Title), q.Season)
	}
	nm, err := encoding.ReplaceUnsupported(charmap.Windows1251.NewEncoder()).String(text)
	if err != nil {
		return nil, err
	}
	// Sorted by seeders, most first.
	return t.list(ctx, "o=10&s=2&nm="+url.QueryEscape(nm), q.Title)
}

// Latest lists what was added last.
func (t *RuTracker) Latest(ctx context.Context) ([]release.Release, error) {
	return t.list(ctx, "o=1&s=2", "")
}

// Resolve reads the magnet link of a release.
func (t *RuTracker) Resolve(ctx context.Context, r release.Release) (release.Release, error) {
	return resolve(ctx, &t.Site, t.BaseURL, r)
}

func (t *RuTracker) url(path string) string {
	return strings.TrimRight(t.BaseURL, "/") + "/forum/" + path
}

func (t *RuTracker) list(ctx context.Context, query, title string) ([]release.Release, error) {
	if t.Username == "" || t.Password == "" {
		return nil, errors.New("RuTracker login failed: it needs a user name and password")
	}
	// One at a time: two that find out together that they have to sign in
	// would get in each other's way.
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err // it waited too long
	}
	u := t.url("tracker.php?" + query)
	page, err := t.Site.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	if ruSignedOut.MatchString(page) {
		if err := t.signIn(ctx); err != nil {
			return nil, err
		}
		if page, err = t.Site.Get(ctx, u); err != nil {
			return nil, err
		}
	}
	// Now and then it answers with something else, and with the list a moment
	// later. That isn't the same as finding nothing.
	if !ruList.MatchString(page) && !ruSignedOut.MatchString(page) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(ruRetry):
		}
		if page, err = t.Site.Get(ctx, u); err != nil {
			return nil, err
		}
	}
	if ruSignedOut.MatchString(page) {
		return nil, errors.New("RuTracker login failed: signed out again right away")
	}
	if !ruList.MatchString(page) {
		return nil, fmt.Errorf("RuTracker answered without a list of results%s", ruSays(page))
	}
	return t.parse(page, title), nil
}

// ruRetry is how long to wait before asking again for a list.
var ruRetry = 2 * time.Second

// ruSays is what a page that isn't a list says, as ": the message".
func ruSays(page string) string {
	for _, re := range []*regexp.Regexp{ruMessage, ruHead} {
		if m := re.FindStringSubmatch(page); m != nil {
			text := []rune(strings.Join(strings.Fields(html.UnescapeString(stripTags(m[1]))), " "))
			if len(text) > 0 {
				return ": " + string(text[:min(len(text), 150)])
			}
		}
	}
	return ""
}

// signIn starts a session. t.mu is held.
func (t *RuTracker) signIn(ctx context.Context) error {
	// Every wrong try brings a captcha closer. New settings start afresh.
	if t.refused != nil && time.Since(t.refusedT) < time.Hour {
		return t.refused
	}
	form, err := encoding.ReplaceUnsupported(charmap.Windows1251.NewEncoder()).String("Вход")
	if err != nil {
		return err
	}
	page, err := t.Site.Post(ctx, t.url("login.php"), url.Values{
		"login_username": {t.Username}, "login_password": {t.Password}, "login": {form}}.Encode())
	if err != nil {
		return err
	}
	if ruSignedOut.MatchString(page) {
		t.refused, t.refusedT = errors.New("RuTracker login failed: wrong user name or password"), time.Now()
		if ruCaptcha.MatchString(page) {
			t.refused = errors.New("RuTracker wants a captcha: sign in there once with a browser on the same network, then save the settings here again")
		}
		return t.refused
	}
	t.refused = nil
	return nil
}

func (t *RuTracker) parse(page, wanted string) []release.Release {
	var out []release.Release
	for _, row := range ruRow.FindAllStringSubmatch(page, -1) {
		a := ruLink.FindStringSubmatch(row[1])
		if a == nil {
			continue
		}
		title := ruTitle(html.UnescapeString(stripTags(a[2])), wanted)
		if title == "" {
			continue
		}
		r := release.Release{
			// seer blocks releases by name too, and these names are alike.
			Title:    title + " rt" + a[1],
			Indexer:  t.Name(),
			PageURL:  t.url("viewtopic.php?t=" + a[1]),
			Seeders:  firstNumber(ruSeeds, row[1]),
			Leechers: firstNumber(ruLeech, row[1]),
		}
		r.InfoURL = webPage(r.PageURL)
		if m := ruSize.FindStringSubmatch(row[1]); m != nil {
			r.Size, _ = strconv.ParseInt(m[1], 10, 64)
		}
		out = append(out, r)
	}
	return out
}

var (
	ruSeason   = regexp.MustCompile(`(?i)(?:сезоны?|seasons?)\s*:?\s*(\d{1,2})(?:\s*[-–]\s*(\d{1,2}))?`)
	ruEpisodes = regexp.MustCompile(`(?i)(?:сери[ияй]|эпизоды?|episodes?)\s*:?\s*(\d{1,3})(?:\s*[-–]\s*(\d{1,3}))?(?:\s*(?:из|of)\s*(\d{1,3}))?`)
	ruYear     = regexp.MustCompile(`\b(?:19|20)\d\d\b`)
	ruCyrillic = regexp.MustCompile(`\p{Cyrillic}`)
	ruLatin    = regexp.MustCompile(`[A-Za-z0-9]`)
	// "Sub (Rus, Eng)" at the end is about subtitles.
	ruSubs     = regexp.MustCompile(`(?i)\b(?:sub|subs|subtitles)\b[^+|,]*(?:\([^)]*\))?`)
	ruOriginal = regexp.MustCompile(`(?i)\boriginal\b|оригинал`)
	ruEnglish  = regexp.MustCompile(`(?i)\beng(?:lish)?\b`)
	ruDub      = regexp.MustCompile(`(?i)\b(?:dub|mvo|dvo|avo|vo|rus)\b|дубл|перевод`)
	ruWords    = strings.NewReplacer("BDRemux", "BluRay Remux", "WEB-DLRip", "WEBRip", "HDTVRip", "HDTV", "BDRip-AVC", "BDRip AVC")
)

// ruTitle writes a RuTracker title as releases are usually called:
//
//	Во все тяжкие / Breaking Bad / Сезон: 1 / Серии: 1-7 из 7 (Винс Гиллиган) [2008, США, BDRip 1080p] MVO + Original
//	Breaking Bad S01 2008 BDRip 1080p MULTi RUSSIAN
//
// It has the names in several languages; wanted is the one to prefer. A title
// without any name in Latin script gives "".
func ruTitle(s, wanted string) string {
	s = strings.Join(strings.Fields(s), " ")
	names, tags, sound := s, "", ""
	if i := strings.Index(s, "["); i > 0 {
		names = s[:i]
		tags, sound, _ = strings.Cut(s[i+1:], "]")
	}
	part := ""
	if m := ruSeason.FindStringSubmatch(names); m != nil {
		from, _ := strconv.Atoi(m[1])
		to, _ := strconv.Atoi(m[2])
		part = fmt.Sprintf(" S%02d", from)
		if to > from {
			part += fmt.Sprintf("-S%02d", to)
		} else if e := ruEpisodes.FindStringSubmatch(names); e != nil {
			first, _ := strconv.Atoi(e[1])
			last, _ := strconv.Atoi(e[2])
			total, _ := strconv.Atoi(e[3])
			last = max(last, first)
			if first != 1 || last != total {
				part += fmt.Sprintf("E%02d", first)
				if last > first {
					part += fmt.Sprintf("-E%02d", last)
				}
			}
		}
	}
	// Who made it follows in brackets.
	if i := strings.Index(names, " ("); i > 0 {
		names = names[:i]
	}
	name := ""
	for _, n := range strings.Split(names, " / ") {
		n = strings.TrimSpace(n)
		if ruCyrillic.MatchString(n) || !ruLatin.MatchString(n) || ruSeason.MatchString(n) || ruEpisodes.MatchString(n) {
			continue
		}
		if name == "" || release.TitleKey(n) == release.TitleKey(wanted) {
			name = n
		}
	}
	if name == "" {
		return ""
	}
	out := name + part
	if y := ruYear.FindString(tags); y != "" {
		out += " " + y
	}
	for _, tag := range strings.Split(tags, ",") {
		tag = strings.TrimSpace(tag)
		if !ruCyrillic.MatchString(tag) && !ruYear.MatchString(tag) {
			out += " " + ruWords.Replace(tag)
		}
	}
	// What isn't said to have the original sound is taken to be in Russian.
	sound = ruSubs.ReplaceAllString(sound, "")
	original, dub := ruOriginal.MatchString(sound), ruDub.MatchString(sound)
	switch {
	case original && dub:
		out += " MULTi RUSSIAN"
		if ruEnglish.MatchString(sound) {
			out += " ENGLISH"
		}
	case !original:
		out += " RUSSIAN"
	}
	return strings.Join(strings.Fields(out), " ")
}
