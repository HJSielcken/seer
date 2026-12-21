package indexer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/HJSielcken/seer/internal/release"
)

// EZTV uses the eztv JSON API, which lists a show's torrents by IMDb id.
type EZTV struct {
	BaseURL string
	HTTP    *http.Client
	// MaxPages bounds how many pages of 100 torrents are fetched per show.
	MaxPages int
}

func (e *EZTV) Name() string             { return "EZTV" }
func (e *EZTV) Supports(typ string) bool { return typ == "tv" }

type eztvResponse struct {
	TorrentsCount int `json:"torrents_count"`
	Limit         int `json:"limit"`
	Page          int `json:"page"`
	Torrents      []struct {
		Hash      string `json:"hash"`
		Filename  string `json:"filename"`
		MagnetURL string `json:"magnet_url"`
		Title     string `json:"title"`
		IMDBID    string `json:"imdb_id"`
		Season    string `json:"season"`
		Episode   string `json:"episode"`
		Seeds     int    `json:"seeds"`
		Peers     int    `json:"peers"`
		SizeBytes string `json:"size_bytes"`
	} `json:"torrents"`
}

func (e *EZTV) Search(ctx context.Context, q Query) ([]release.Release, error) {
	if q.IMDBID == "" {
		return nil, nil // the API only supports IMDb lookups
	}
	id := strings.TrimPrefix(strings.ToLower(q.IMDBID), "tt")
	maxPages := e.MaxPages
	if maxPages == 0 {
		maxPages = 10
	}
	var out []release.Release
	for page := 1; page <= maxPages; page++ {
		u := fmt.Sprintf("%s/api/get-torrents?imdb_id=%s&limit=100&page=%d", strings.TrimRight(e.BaseURL, "/"), id, page)
		body, err := getBody(ctx, e.HTTP, u)
		if err != nil {
			return out, err
		}
		var r eztvResponse
		if err := json.Unmarshal(body, &r); err != nil {
			return out, fmt.Errorf("eztv: %w", err)
		}
		for _, t := range r.Torrents {
			sn, _ := strconv.Atoi(t.Season)
			ep, _ := strconv.Atoi(t.Episode)
			if q.Season > 0 && sn != q.Season {
				continue
			}
			if q.Episode > 0 && ep != q.Episode {
				continue
			}
			size, _ := strconv.ParseInt(t.SizeBytes, 10, 64)
			magnet := t.MagnetURL
			if magnet == "" {
				magnet = Magnet(t.Hash, t.Title)
			}
			out = append(out, release.Release{
				Title:    strings.TrimSuffix(t.Title, " EZTV"),
				Indexer:  e.Name(),
				InfoHash: strings.ToLower(t.Hash),
				Magnet:   magnet,
				Size:     size,
				Seeders:  t.Seeds,
				Leechers: t.Peers,
				IMDBID:   "tt" + strings.TrimPrefix(t.IMDBID, "tt"),
				Season:   sn,
				Episode:  ep,
			})
		}
		if len(r.Torrents) == 0 || page*max(r.Limit, 1) >= r.TorrentsCount {
			break
		}
	}
	return out, nil
}
