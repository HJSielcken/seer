package indexer

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/release"
)

// Leetx scrapes 1337x, which is behind Cloudflare's check most of the time.
// Its lists have no magnet links, see Resolve.
type Leetx struct {
	BaseURL string
	Site    Site
}

func (l *Leetx) Name() string         { return "1337x" }
func (l *Leetx) Supports(string) bool { return true }
func (l *Leetx) TextOnly() bool       { return true }

var (
	leetxRow   = regexp.MustCompile(`(?s)<tr[^>]*>(.*?)</tr>`)
	leetxLink  = regexp.MustCompile(`(?s)<a href="(/torrent/\d+/([^/"]*)/?)"[^>]*>(.*?)</a>`)
	leetxSeeds = regexp.MustCompile(`(?s)<td class="coll-2[^"]*">\s*([\d,]+)`)
	leetxLeech = regexp.MustCompile(`(?s)<td class="coll-3[^"]*">\s*([\d,]+)`)
	leetxSize  = regexp.MustCompile(`(?is)<td class="coll-4[^"]*">\s*([\d.,]+)\s*(KB|MB|GB|TB)`)
	leetxBlood = regexp.MustCompile(`(?i)\bblood(y)?\b`)
	leetxGroup = regexp.MustCompile(`-([A-Za-z0-9]+)$`)
)

func (l *Leetx) Search(ctx context.Context, q Query) ([]release.Release, error) {
	// The site refuses any search with "blood" in it.
	text := strings.Join(strings.Fields(leetxBlood.ReplaceAllString(SearchText(q), " ")), " ")
	path := "/sort-search/" + url.PathEscape(text) + "/seeders/desc/1/"
	if q.Type == "movie" {
		path = "/sort-category-search/" + url.PathEscape(text) + "/Movies/seeders/desc/1/"
	}
	return l.list(ctx, path)
}

// Latest lists the movies and the series that were added last. Those are two
// pages.
func (l *Leetx) Latest(ctx context.Context) ([]release.Release, error) {
	out, err := l.list(ctx, "/cat/Movies/1/")
	if err != nil {
		return nil, err
	}
	tv, err := l.list(ctx, "/cat/TV/1/")
	return append(out, tv...), err
}

// Resolve reads the magnet link of a release.
func (l *Leetx) Resolve(ctx context.Context, r release.Release) (release.Release, error) {
	return resolve(ctx, &l.Site, l.BaseURL, r)
}

func (l *Leetx) list(ctx context.Context, path string) ([]release.Release, error) {
	base := strings.TrimRight(l.BaseURL, "/")
	page, err := l.Site.Get(ctx, base+path)
	if err != nil {
		return nil, err
	}
	var out []release.Release
	for _, row := range leetxRow.FindAllStringSubmatch(page, -1) {
		a := leetxLink.FindStringSubmatch(row[1])
		if a == nil {
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(stripTags(a[3])))
		if strings.HasSuffix(title, "...") || title == "" {
			// Long names are cut off. The link has all of it, with dashes.
			if s, err := url.PathUnescape(a[2]); err == nil {
				title = undash(s)
			}
		}
		r := release.Release{Title: title, Indexer: l.Name(), PageURL: base + html.UnescapeString(a[1])}
		r.InfoURL = webPage(r.PageURL)
		if m := leetxSize.FindStringSubmatch(row[1]); m != nil {
			r.Size = parseSize(m[1], m[2])
		}
		r.Seeders = firstNumber(leetxSeeds, row[1])
		r.Leechers = firstNumber(leetxLeech, row[1])
		out = append(out, r)
	}
	return out, nil
}

// undash puts spaces back in a name, but leaves the dash of the group.
func undash(s string) string {
	group := leetxGroup.FindString(s)
	return strings.ReplaceAll(strings.TrimSuffix(s, group), "-", " ") + group
}

func firstNumber(re *regexp.Regexp, s string) int {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
	return n
}
