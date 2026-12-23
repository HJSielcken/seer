// Package indexer searches torrent sites for releases.
package indexer

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/HJSielcken/seer/internal/release"
)

// Query describes what to search for. Indexers use whatever fields they
// support (IMDb id where possible, otherwise text).
type Query struct {
	Type    string // movie | tv
	Title   string
	Year    int
	IMDBID  string // tt1234567
	TVDBID  int64
	Season  int // 0 = any
	Episode int // 0 = whole season
	// Text, when set, is sent as-is to indexers that search by text
	// (manual search text, or "Title Season 1" for season packs).
	Text string
}

// TextOnly is implemented by indexers that only search by text, so seer
// can try extra phrasings (e.g. "Season 1" next to "S01") with them.
type TextOnly interface{ TextOnly() bool }

// Indexer is a source of releases.
type Indexer interface {
	Name() string
	Supports(mediaType string) bool
	Search(ctx context.Context, q Query) ([]release.Release, error)
}

// Feed is implemented by indexers that can list their newest releases. It
// takes one request, or two.
type Feed interface {
	Latest(ctx context.Context) ([]release.Release, error)
}

// Resolver is implemented by indexers whose lists have no magnet link. It is
// on the page of each release, which is only read for one that is wanted.
type Resolver interface {
	// Resolve fills in the magnet link and the info hash.
	Resolve(ctx context.Context, r release.Release) (release.Release, error)
}

// Public trackers added to magnets built from a bare info hash.
var trackers = []string{
	"udp://tracker.opentrackr.org:1337/announce",
	"udp://open.stealth.si:80/announce",
	"udp://tracker.torrent.eu.org:451/announce",
	"udp://exodus.desync.com:6969/announce",
	"udp://tracker.openbittorrent.com:6969/announce",
	"udp://explodie.org:6969/announce",
	"udp://tracker.tiny-vps.com:6969/announce",
}

// Magnet builds a magnet link from an info hash.
func Magnet(hash, name string) string {
	v := url.Values{}
	v.Set("dn", name)
	var b strings.Builder
	b.WriteString("magnet:?xt=urn:btih:")
	b.WriteString(strings.ToLower(hash))
	b.WriteString("&")
	b.WriteString(v.Encode())
	for _, t := range trackers {
		b.WriteString("&tr=")
		b.WriteString(url.QueryEscape(t))
	}
	return b.String()
}

var defaultClient = &http.Client{Timeout: 20 * time.Second}

const userAgent = "seer/0.1 (+https://github.com/HJSielcken/seer)"

// browserAgent is used for sites that serve HTML to browsers only.
const browserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func getBody(ctx context.Context, c *http.Client, u string) ([]byte, error) {
	if c == nil {
		c = defaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", redact(u), resp.Status)
	}
	return body, nil
}

// redact hides API keys in URLs used in error messages.
func redact(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	q := p.Query()
	if q.Has("apikey") {
		q.Set("apikey", "xxx")
		p.RawQuery = q.Encode()
	}
	return p.String()
}

// SearchText is the text query used by indexers without id search.
func SearchText(q Query) string {
	if q.Text != "" {
		return searchWords(q.Text)
	}
	t := searchWords(q.Title)
	switch {
	case q.Type == "movie" && q.Year > 0:
		return fmt.Sprintf("%s %d", t, q.Year)
	case q.Type == "tv" && q.Season > 0 && q.Episode > 0:
		return fmt.Sprintf("%s S%02dE%02d", t, q.Season, q.Episode)
	case q.Type == "tv" && q.Season > 0:
		return fmt.Sprintf("%s S%02d", t, q.Season)
	}
	return t
}

// cleanTitle writes a title as releases are named: without accents, and
// without punctuation but the dash inside a word.
func cleanTitle(t string) string {
	t = strings.NewReplacer("'", "", ",", "", "*", "", "&", " and ").Replace(release.Fold(t))
	t = strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			return r
		}
		return ' '
	}, t)
	words := strings.Fields(t)
	for i := range words {
		words[i] = strings.Trim(words[i], "-")
	}
	return strings.Join(strings.Fields(strings.Join(words, " ")), " ")
}

// searchWords is cleanTitle for sites that look for every word. It leaves out
// "and", so that names with "&", with "and" and with neither are all found.
func searchWords(t string) string {
	clean := cleanTitle(t)
	words := slices.DeleteFunc(strings.Fields(clean), func(w string) bool { return strings.EqualFold(w, "and") })
	if len(words) == 0 {
		return clean
	}
	return strings.Join(words, " ")
}

var pageMagnet = regexp.MustCompile(`(?i)href="(magnet:\?[^"]*urn:btih:([a-z0-9]{32,40})[^"]*)"`)

// resolve reads the magnet link from the page of a release. The address may
// come from the browser, so it has to be on the site itself.
func resolve(ctx context.Context, s *Site, base string, r release.Release) (release.Release, error) {
	base = strings.TrimRight(base, "/") + "/"
	if !strings.HasPrefix(r.PageURL, base) {
		return r, fmt.Errorf("%s: not a page of %s", r.PageURL, base)
	}
	page, err := s.Get(ctx, r.PageURL)
	if err != nil {
		return r, err
	}
	m := pageMagnet.FindStringSubmatch(page)
	if m == nil {
		return r, fmt.Errorf("%s: no magnet link on the page", r.PageURL)
	}
	r.Magnet, r.InfoHash = html.UnescapeString(m[1]), strings.ToLower(m[2])
	return r, nil
}

// webPage is u when a browser can open it as a normal page, or "". It comes
// from outside, and could just as well be a script.
func webPage(u string) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil || p.Scheme != "http" && p.Scheme != "https" || p.Host == "" || p.User != nil {
		return ""
	}
	return p.String()
}
