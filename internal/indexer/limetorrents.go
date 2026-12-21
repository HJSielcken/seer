package indexer

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"net/http"

	"github.com/HJSielcken/seer/internal/release"
)

// LimeTorrents scrapes limetorrents' HTML search. The info hash is in each
// result row (its itorrents .torrent link), so no detail page is needed.
type LimeTorrents struct {
	BaseURL string
	HTTP    *http.Client
}

func (l *LimeTorrents) Name() string         { return "LimeTorrents" }
func (l *LimeTorrents) Supports(string) bool { return true }
func (l *LimeTorrents) TextOnly() bool       { return true }

var (
	limeRow   = regexp.MustCompile(`(?s)<tr[^>]*>\s*<td class="tdleft">(.*?)</tr>`)
	limeHash  = regexp.MustCompile(`(?i)/torrent/([0-9a-f]{40})\.torrent(?:\?title=([^"&]+))?`)
	limeName  = regexp.MustCompile(`(?s)<a href="/[^"]+-torrent-\d+\.html"[^>]*>(.*?)</a>`)
	limeCells = regexp.MustCompile(`(?s)<td class="(tdnormal|tdseed|tdleech)">(.*?)</td>`)
	limeSize  = regexp.MustCompile(`(?i)([\d.,]+)\s*(KB|MB|GB|TB)`)
)

func (l *LimeTorrents) Search(ctx context.Context, q Query) ([]release.Release, error) {
	cat := map[string]string{"movie": "movies", "tv": "tv"}[q.Type]
	if cat == "" {
		cat = "all"
	}
	slug := strings.ReplaceAll(SearchText(q), " ", "-")
	u := strings.TrimRight(l.BaseURL, "/") + "/search/" + cat + "/" + url.PathEscape(slug) + "/seeds/1/"
	body, err := getBodyBrowser(ctx, l.HTTP, u)
	if err != nil {
		return nil, err
	}
	if isChallenge(body) {
		return nil, fmt.Errorf("limetorrents: blocked by a Cloudflare challenge")
	}
	return parseLime(string(body), l.Name()), nil
}

func parseLime(page, indexer string) []release.Release {
	var out []release.Release
	for _, row := range limeRow.FindAllStringSubmatch(page, -1) {
		h := limeHash.FindStringSubmatch(row[1])
		if h == nil {
			continue
		}
		title := ""
		if m := limeName.FindStringSubmatch(row[1]); m != nil {
			title = strings.TrimSpace(html.UnescapeString(stripTags(m[1])))
		}
		// The visible name is sometimes mangled ("the -matrix -1999"); the
		// slug on the .torrent link is cleaner.
		if h[2] != "" && (title == "" || strings.Contains(title, " -")) {
			if s, err := url.QueryUnescape(h[2]); err == nil {
				title = strings.ReplaceAll(s, "-", " ")
			}
		}
		if title == "" {
			continue
		}
		var size int64
		var seeds, leech int
		for _, c := range limeCells.FindAllStringSubmatch(row[1], -1) {
			v := strings.TrimSpace(stripTags(c[2]))
			switch c[1] {
			case "tdnormal":
				if m := limeSize.FindStringSubmatch(v); m != nil && size == 0 && !strings.Contains(v, "ago") {
					size = parseSize(m[1], m[2])
				}
			case "tdseed":
				seeds, _ = strconv.Atoi(strings.ReplaceAll(v, ",", ""))
			case "tdleech":
				leech, _ = strconv.Atoi(strings.ReplaceAll(v, ",", ""))
			}
		}
		hash := strings.ToLower(h[1])
		out = append(out, release.Release{Title: title, Indexer: indexer, InfoHash: hash, Magnet: Magnet(hash, title),
			Size: size, Seeders: seeds, Leechers: leech})
	}
	return out
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string { return tagRe.ReplaceAllString(s, "") }

func parseSize(num, unit string) int64 {
	f, err := strconv.ParseFloat(strings.ReplaceAll(num, ",", ""), 64)
	if err != nil {
		return 0
	}
	mult := map[string]float64{"KB": 1 << 10, "MB": 1 << 20, "GB": 1 << 30, "TB": 1 << 40}[strings.ToUpper(unit)]
	return int64(f * mult)
}

// isChallenge spots a Cloudflare interstitial instead of real content.
func isChallenge(body []byte) bool {
	s := string(body[:min(len(body), 4096)])
	return strings.Contains(s, "<title>Just a moment...</title>") || strings.Contains(s, "cf-chl-")
}
