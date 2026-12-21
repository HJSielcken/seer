package indexer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/HJSielcken/seer/internal/release"
)

// YTS uses the yts.mx JSON API. Movies only, small x264/x265 encodes.
type YTS struct {
	BaseURL string
	HTTP    *http.Client
}

func (y *YTS) Name() string             { return "YTS" }
func (y *YTS) Supports(typ string) bool { return typ == "movie" }

type ytsResponse struct {
	Status        string `json:"status"`
	StatusMessage string `json:"status_message"`
	Data          struct {
		MovieCount int `json:"movie_count"`
		Movies     []struct {
			IMDBCode string `json:"imdb_code"`
			Title    string `json:"title"`
			Year     int    `json:"year"`
			Torrents []struct {
				Hash      string `json:"hash"`
				Quality   string `json:"quality"`
				Type      string `json:"type"`
				Codec     string `json:"video_codec"`
				Seeds     int    `json:"seeds"`
				Peers     int    `json:"peers"`
				SizeBytes int64  `json:"size_bytes"`
			} `json:"torrents"`
		} `json:"movies"`
	} `json:"data"`
}

func (y *YTS) Search(ctx context.Context, q Query) ([]release.Release, error) {
	term := q.IMDBID
	if term == "" {
		term = cleanTitle(q.Title)
	}
	u := strings.TrimRight(y.BaseURL, "/") + "/api/v2/list_movies.json?limit=50&query_term=" + url.QueryEscape(term)
	body, err := getBody(ctx, y.HTTP, u)
	if err != nil {
		return nil, err
	}
	var r ytsResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("yts: %w", err)
	}
	if r.Status != "ok" {
		return nil, fmt.Errorf("yts: %s", r.StatusMessage)
	}
	var out []release.Release
	for _, m := range r.Data.Movies {
		if q.IMDBID != "" && !strings.EqualFold(m.IMDBCode, q.IMDBID) {
			continue
		}
		for _, t := range m.Torrents {
			res := strings.ToLower(t.Quality)
			if res == "3d" {
				continue
			}
			source := "WEBRip"
			if strings.EqualFold(t.Type, "bluray") {
				source = "BluRay"
			}
			codec := "x264"
			if strings.Contains(strings.ToLower(t.Codec), "265") {
				codec = "x265"
			}
			title := fmt.Sprintf("%s (%d) [%s] [%s] [%s] [YTS]", m.Title, m.Year, t.Quality, source, codec)
			out = append(out, release.Release{
				Title:      title,
				Indexer:    y.Name(),
				InfoHash:   strings.ToLower(t.Hash),
				Magnet:     Magnet(t.Hash, title),
				Size:       t.SizeBytes,
				Seeders:    t.Seeds,
				Leechers:   t.Peers,
				IMDBID:     m.IMDBCode,
				Resolution: res,
			})
		}
	}
	return out, nil
}
