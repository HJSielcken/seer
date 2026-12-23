package indexer

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/release"
)

// Torznab is a generic Torznab feed (Jackett, Prowlarr, ...). Useful while
// migrating, or for trackers that seer has no native support for.
type Torznab struct {
	IndexerName string
	URL         string // e.g. http://jackett:9117/api/v2.0/indexers/1337x/results/torznab
	APIKey      string
	HTTP        *http.Client
}

func (t *Torznab) Name() string         { return t.IndexerName }
func (t *Torznab) Supports(string) bool { return true }

type torznabFeed struct {
	Channel struct {
		Items []struct {
			Title     string `xml:"title"`
			Link      string `xml:"link"`
			GUID      string `xml:"guid"`
			Comments  string `xml:"comments"`
			Size      int64  `xml:"size"`
			Enclosure struct {
				URL    string `xml:"url,attr"`
				Length int64  `xml:"length,attr"`
			} `xml:"enclosure"`
			Attrs []struct {
				Name  string `xml:"name,attr"`
				Value string `xml:"value,attr"`
			} `xml:"attr"`
		} `xml:"item"`
	} `xml:"channel"`
}

var reBtih = regexp.MustCompile(`(?i)urn:btih:([a-z0-9]{32,40})`)

func (t *Torznab) Search(ctx context.Context, q Query) ([]release.Release, error) {
	v := url.Values{}
	v.Set("apikey", t.APIKey)
	switch {
	case q.Text != "":
		v.Set("t", "search")
		v.Set("q", SearchText(q))
		if q.Type == "movie" {
			v.Set("cat", "2000")
		} else if q.Type == "tv" {
			v.Set("cat", "5000")
		}
	case q.Type == "movie":
		v.Set("t", "movie")
		v.Set("cat", "2000")
		if q.IMDBID != "" {
			v.Set("imdbid", q.IMDBID)
		} else {
			v.Set("q", SearchText(q))
		}
	case q.Type == "tv":
		v.Set("t", "tvsearch")
		v.Set("cat", "5000")
		v.Set("q", searchWords(q.Title))
		if q.Season > 0 {
			v.Set("season", strconv.Itoa(q.Season))
		}
		if q.Episode > 0 {
			v.Set("ep", strconv.Itoa(q.Episode))
		}
	default:
		v.Set("t", "search")
		v.Set("q", SearchText(q))
	}
	return t.fetch(ctx, v)
}

// Latest is a search without words, which Torznab answers with what is new.
func (t *Torznab) Latest(ctx context.Context) ([]release.Release, error) {
	return t.fetch(ctx, url.Values{"apikey": {t.APIKey}, "t": {"search"}, "cat": {"2000,5000"}})
}

func (t *Torznab) fetch(ctx context.Context, v url.Values) ([]release.Release, error) {
	base := strings.TrimRight(t.URL, "/")
	if !strings.HasSuffix(base, "/api") {
		base += "/api"
	}
	body, err := getBody(ctx, t.HTTP, base+"?"+v.Encode())
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(body[:min(len(body), 300)]), "<error") {
		return nil, fmt.Errorf("torznab %s: %s", t.IndexerName, strings.TrimSpace(string(body[:min(len(body), 300)])))
	}
	var feed torznabFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("torznab %s: %w", t.IndexerName, err)
	}
	var out []release.Release
	for _, it := range feed.Channel.Items {
		r := release.Release{Title: it.Title, Indexer: t.IndexerName, Size: it.Size}
		if r.Size == 0 {
			r.Size = it.Enclosure.Length
		}
		for _, a := range it.Attrs {
			switch a.Name {
			case "seeders":
				r.Seeders, _ = strconv.Atoi(a.Value)
			case "peers":
				p, _ := strconv.Atoi(a.Value)
				r.Leechers = max(p-r.Seeders, 0)
			case "infohash":
				r.InfoHash = strings.ToLower(a.Value)
			case "magneturl":
				r.Magnet = a.Value
			case "imdbid", "imdb":
				if a.Value != "" && a.Value != "0" {
					r.IMDBID = "tt" + strings.TrimPrefix(a.Value, "tt")
				}
			case "size":
				if r.Size == 0 {
					r.Size, _ = strconv.ParseInt(a.Value, 10, 64)
				}
			}
		}
		if r.InfoURL = t.infoURL(it.Comments); r.InfoURL == "" {
			r.InfoURL = t.infoURL(it.GUID)
		}
		link := it.Enclosure.URL
		if link == "" {
			link = it.Link
		}
		if r.Magnet == "" && strings.HasPrefix(link, "magnet:") {
			r.Magnet = link
		} else if r.Magnet == "" {
			r.TorrentURL = link
		}
		if r.InfoHash == "" {
			if m := reBtih.FindStringSubmatch(r.Magnet); m != nil {
				r.InfoHash = strings.ToLower(m[1])
			}
		}
		if r.Magnet == "" && r.TorrentURL == "" {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// infoURL is u when it is a page on the site. Addresses of Jackett or Prowlarr
// itself aren't, and can have the API key in them.
func (t *Torznab) infoURL(u string) string {
	page, err := url.Parse(webPage(u))
	if err != nil || page.Host == "" || t.APIKey != "" && strings.Contains(u, t.APIKey) {
		return ""
	}
	if own, err := url.Parse(t.URL); err == nil && strings.EqualFold(own.Host, page.Host) {
		return ""
	}
	for k := range page.Query() {
		if k = strings.ToLower(k); strings.Contains(k, "key") || strings.Contains(k, "token") {
			return ""
		}
	}
	return page.String()
}
