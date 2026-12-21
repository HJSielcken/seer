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

// apibay returns every field as a string.
type apibayItem struct {
	Name     string `json:"name"`
	InfoHash string `json:"info_hash"`
	Seeders  string `json:"seeders"`
	Leechers string `json:"leechers"`
	Size     string `json:"size"`
	Category string `json:"category"`
	IMDB     string `json:"imdb"`
}

const noResultsHash = "0000000000000000000000000000000000000000"

func (a *Apibay) Search(ctx context.Context, q Query) ([]release.Release, error) {
	cat := "200" // video
	u := strings.TrimRight(a.BaseURL, "/") + "/q.php?cat=" + cat + "&q=" + url.QueryEscape(SearchText(q))
	body, err := getBody(ctx, a.HTTP, u)
	if err != nil {
		return nil, err
	}
	var items []apibayItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("apibay: %w", err)
	}
	var out []release.Release
	for _, it := range items {
		if it.InfoHash == noResultsHash || it.InfoHash == "" {
			continue
		}
		// 201/202/207/211 movies, 205/208/212 TV, 299 other video.
		if q.Type == "movie" && (it.Category == "205" || it.Category == "208" || it.Category == "212") {
			continue
		}
		if q.Type == "tv" && (it.Category == "201" || it.Category == "202" || it.Category == "207" || it.Category == "211") {
			continue
		}
		size, _ := strconv.ParseInt(it.Size, 10, 64)
		seeds, _ := strconv.Atoi(it.Seeders)
		leech, _ := strconv.Atoi(it.Leechers)
		out = append(out, release.Release{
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
