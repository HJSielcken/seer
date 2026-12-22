// Package indexer searches torrent sites for releases.
package indexer

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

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
// takes a single request.
type Feed interface {
	Latest(ctx context.Context) ([]release.Release, error)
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

func getBody(ctx context.Context, c *http.Client, u string) ([]byte, error) {
	return get(ctx, c, u, userAgent)
}

// browserAgent is used for sites that serve HTML to browsers only.
const browserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func getBodyBrowser(ctx context.Context, c *http.Client, u string) ([]byte, error) {
	return get(ctx, c, u, browserAgent)
}

func get(ctx context.Context, c *http.Client, u, agent string) ([]byte, error) {
	if c == nil {
		c = defaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	if agent == browserAgent {
		req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}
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
		return q.Text
	}
	t := cleanTitle(q.Title)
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

func cleanTitle(t string) string {
	t = strings.NewReplacer(":", " ", "'", "", "&", "and", "!", "", "?", "", ",", "", ".", " ").Replace(t)
	return strings.Join(strings.Fields(t), " ")
}
