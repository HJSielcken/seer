package indexer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/release"
)

// Apibay searches The Pirate Bay through its JSON API (apibay.org).
type Apibay struct {
	BaseURL string
	HTTP    *http.Client
}

func (a *Apibay) Name() string         { return "The Pirate Bay" }
func (a *Apibay) Supports(string) bool { return true }
func (a *Apibay) TextOnly() bool       { return true }

// number is what apibay's search has as a string and its lists as a number.
type number string

func (n *number) UnmarshalJSON(b []byte) error {
	*n = number(strings.Trim(string(b), `"`))
	return nil
}

type apibayItem struct {
	ID       number `json:"id"`
	Name     string `json:"name"`
	InfoHash string `json:"info_hash"`
	Seeders  number `json:"seeders"`
	Leechers number `json:"leechers"`
	Size     number `json:"size"`
	Category number `json:"category"`
	IMDB     string `json:"imdb"`
}

// tpbPage is where people read about a torrent; apibay only has the data.
const tpbPage = "https://thepiratebay.org/description.php?id="

const noResultsHash = "0000000000000000000000000000000000000000"

func (a *Apibay) Search(ctx context.Context, q Query) ([]release.Release, error) {
	cat := "200" // video
	u := strings.TrimRight(a.BaseURL, "/") + "/q.php?cat=" + cat + "&q=" + url.QueryEscape(SearchText(q))
	body, err := getBody(ctx, a.HTTP, u)
	if err != nil {
		return nil, err
	}
	return a.parse(body, q.Type)
}

// Latest lists the 100 videos that were added last. They come 50 to a page,
// which at busy times is less than what is added between two polls, so it reads
// two. Without the second page, the first is still worth having.
func (a *Apibay) Latest(ctx context.Context) ([]release.Release, error) {
	out, err := a.newest(ctx, "category:200")
	if err != nil {
		return nil, err
	}
	more, err := a.newest(ctx, "category:200:1")
	if err != nil {
		return out, nil
	}
	seen := map[string]bool{}
	for _, r := range out {
		seen[r.InfoHash] = true
	}
	for _, r := range more {
		// One that was added in between moves others to the second page.
		if !seen[r.InfoHash] {
			out = append(out, r)
		}
	}
	return out, nil
}

// newest reads one page of the newest torrents of a category.
func (a *Apibay) newest(ctx context.Context, page string) ([]release.Release, error) {
	body, err := getBody(ctx, a.HTTP, strings.TrimRight(a.BaseURL, "/")+"/q.php?q="+page)
	if err != nil {
		return nil, err
	}
	return a.parse(body, "")
}

// parse reads a list of torrents. typ leaves out the other kind of video.
func (a *Apibay) parse(body []byte, typ string) ([]release.Release, error) {
	var items []apibayItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("apibay: %w", err)
	}
	var out []release.Release
	for _, it := range items {
		if it.InfoHash == noResultsHash || it.InfoHash == "" || !strings.HasPrefix(string(it.Category), "2") {
			continue // nothing found, or no video
		}
		// 201/202/207/211 movies, 205/208/212 TV, 299 other video.
		if typ == "movie" && (it.Category == "205" || it.Category == "208" || it.Category == "212") {
			continue
		}
		if typ == "tv" && (it.Category == "201" || it.Category == "202" || it.Category == "207" || it.Category == "211") {
			continue
		}
		size, _ := strconv.ParseInt(string(it.Size), 10, 64)
		seeds, _ := strconv.Atoi(string(it.Seeders))
		leech, _ := strconv.Atoi(string(it.Leechers))
		link := ""
		if id, _ := strconv.Atoi(string(it.ID)); id > 0 {
			link = tpbPage + strconv.Itoa(id)
		}
		out = append(out, release.Release{
			InfoURL:  link,
			Title:    it.Name,
			Indexer:  a.Name(),
			InfoHash: strings.ToLower(it.InfoHash),
			Magnet:   Magnet(it.InfoHash, it.Name),
			Size:     size,
			Seeders:  seeds,
			Leechers: leech,
			IMDBID:   it.IMDB,
		})
	}
	return out, nil
}
