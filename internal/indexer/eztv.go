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
		ID         int    `json:"id"`
		Hash       string `json:"hash"`
		EpisodeURL string `json:"episode_url"`
		Filename   string `json:"filename"`
		MagnetURL  string `json:"magnet_url"`
		Title      string `json:"title"`
		IMDBID     string `json:"imdb_id"`
		Season     string `json:"season"`
		Episode    string `json:"episode"`
		Seeds      int    `json:"seeds"`
		Peers      int    `json:"peers"`
		SizeBytes  string `json:"size_bytes"`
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
		found, more, err := e.page(ctx, "imdb_id="+id+"&", page)
		if err != nil {
			return out, err
		}
		for _, r := range found {
			if (q.Season == 0 || r.Season == q.Season) && (q.Episode == 0 || r.Episode == q.Episode) {
				out = append(out, r)
			}
		}
		if !more {
			break
		}
	}
	return out, nil
}

// Latest lists the episodes of all shows that were added last.
func (e *EZTV) Latest(ctx context.Context) ([]release.Release, error) {
	out, _, err := e.page(ctx, "", 1)
	return out, err
}

// page fetches 100 torrents, and tells whether there are more after them.
func (e *EZTV) page(ctx context.Context, query string, page int) ([]release.Release, bool, error) {
	u := fmt.Sprintf("%s/api/get-torrents?%slimit=100&page=%d", strings.TrimRight(e.BaseURL, "/"), query, page)
	body, err := getBody(ctx, e.HTTP, u)
	if err != nil {
		return nil, false, err
	}
	var r eztvResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, false, fmt.Errorf("eztv: %w", err)
	}
	var out []release.Release
	for _, t := range r.Torrents {
		sn, _ := strconv.Atoi(t.Season)
		ep, _ := strconv.Atoi(t.Episode)
		size, _ := strconv.ParseInt(t.SizeBytes, 10, 64)
		magnet := t.MagnetURL
		if magnet == "" {
			magnet = Magnet(t.Hash, t.Title)
		}
		// The address in the answer can be of a domain they no longer have.
		path := ""
		if at, err := url.Parse(t.EpisodeURL); err == nil && strings.HasPrefix(at.Path, "/ep/") {
			path = at.EscapedPath()
		} else if t.ID > 0 {
			path = fmt.Sprintf("/ep/%d/%s/", t.ID, strings.ToLower(strings.ReplaceAll(cleanTitle(t.Title), " ", "-")))
		}
		link := ""
		if path != "" {
			link = webPage(strings.TrimRight(e.BaseURL, "/") + path)
		}
		out = append(out, release.Release{
			InfoURL:  link,
			Title:    strings.TrimSuffix(t.Title, " EZTV"),
			Indexer:  e.Name(),
			InfoHash: strings.ToLower(t.Hash),
			Magnet:   magnet,
			Size:     size,
			Seeders:  t.Seeds,
			Leechers: t.Peers,
			IMDBID:   imdbID(t.IMDBID),
			Season:   sn,
			Episode:  ep,
		})
	}
	return out, len(r.Torrents) > 0 && page*max(r.Limit, 1) < r.TorrentsCount, nil
}

// imdbID writes an id as IMDb does. EZTV has 0 for a show it doesn't know.
func imdbID(id string) string {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "tt"))
	if err != nil || n == 0 {
		return ""
	}
	return fmt.Sprintf("tt%07d", n)
}
