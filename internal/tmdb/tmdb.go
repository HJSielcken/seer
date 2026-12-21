// Package tmdb is a small client for The Movie Database v3 API.
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.themoviedb.org/3"

var ErrNoKey = errors.New("tmdb: no API key configured")

type Client struct {
	BaseURL  string
	APIKey   string // v3 key or v4 read access token
	Language string
	Region   string
	HTTP     *http.Client
}

func New(apiKey, language, region string) *Client {
	return &Client{BaseURL: DefaultBaseURL, APIKey: apiKey, Language: language, Region: region,
		HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	if c.APIKey == "" {
		return ErrNoKey
	}
	if q == nil {
		q = url.Values{}
	}
	if c.Language != "" {
		q.Set("language", c.Language)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	// v4 read access tokens are JWTs; v3 keys are 32 hex chars.
	if strings.Count(c.APIKey, ".") == 2 {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	} else {
		q.Set("api_key", c.APIKey)
	}
	req.URL.RawQuery = q.Encode()
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			StatusMessage string `json:"status_message"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("tmdb %s: %s %s", path, resp.Status, e.StatusMessage)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Result is a search or trending hit, normalised across movies and shows.
type Result struct {
	Type         string  `json:"type"` // movie | tv
	TMDBID       int64   `json:"tmdbId"`
	Title        string  `json:"title"`
	Year         int     `json:"year"`
	Overview     string  `json:"overview"`
	PosterPath   string  `json:"posterPath"`
	BackdropPath string  `json:"backdropPath"`
	Popularity   float64 `json:"popularity"`
	VoteAverage  float64 `json:"voteAverage"`
}

type rawResult struct {
	ID           int64   `json:"id"`
	MediaType    string  `json:"media_type"`
	Title        string  `json:"title"`
	Name         string  `json:"name"`
	ReleaseDate  string  `json:"release_date"`
	FirstAirDate string  `json:"first_air_date"`
	Overview     string  `json:"overview"`
	PosterPath   string  `json:"poster_path"`
	BackdropPath string  `json:"backdrop_path"`
	Popularity   float64 `json:"popularity"`
	VoteAverage  float64 `json:"vote_average"`
}

func (r rawResult) normalise(defType string) Result {
	t := r.MediaType
	if t == "" {
		t = defType
	}
	out := Result{Type: t, TMDBID: r.ID, Overview: r.Overview, PosterPath: r.PosterPath,
		BackdropPath: r.BackdropPath, Popularity: r.Popularity, VoteAverage: r.VoteAverage}
	if t == "movie" {
		out.Title, out.Year = r.Title, year(r.ReleaseDate)
	} else {
		out.Title, out.Year = r.Name, year(r.FirstAirDate)
	}
	return out
}

type page struct {
	Page         int         `json:"page"`
	TotalPages   int         `json:"total_pages"`
	TotalResults int         `json:"total_results"`
	Results      []rawResult `json:"results"`
}

func (p page) results(defType string) []Result {
	out := []Result{}
	for _, r := range p.Results {
		if r.MediaType == "person" {
			continue
		}
		out = append(out, r.normalise(defType))
	}
	return out
}

// Search searches movies and TV shows.
func (c *Client) Search(ctx context.Context, query string, pageNo int) ([]Result, int, error) {
	q := url.Values{"query": {query}, "page": {strconv.Itoa(max(pageNo, 1))}, "include_adult": {"false"}}
	var p page
	if err := c.get(ctx, "/search/multi", q, &p); err != nil {
		return nil, 0, err
	}
	return p.results(""), p.TotalPages, nil
}

// Trending returns this week's trending movies and shows.
func (c *Client) Trending(ctx context.Context, pageNo int) ([]Result, int, error) {
	var p page
	q := url.Values{"page": {strconv.Itoa(max(pageNo, 1))}}
	if err := c.get(ctx, "/trending/all/week", q, &p); err != nil {
		return nil, 0, err
	}
	return p.results(""), p.TotalPages, nil
}

type Genre struct {
	Name string `json:"name"`
}

type externalIDs struct {
	IMDBID string `json:"imdb_id"`
	TVDBID int64  `json:"tvdb_id"`
}

type Movie struct {
	ID            int64       `json:"id"`
	Title         string      `json:"title"`
	OriginalTitle string      `json:"original_title"`
	Overview      string      `json:"overview"`
	ReleaseDate   string      `json:"release_date"`
	Runtime       int         `json:"runtime"`
	PosterPath    string      `json:"poster_path"`
	BackdropPath  string      `json:"backdrop_path"`
	IMDBID        string      `json:"imdb_id"`
	Status        string      `json:"status"`
	VoteAverage   float64     `json:"vote_average"`
	Genres        []Genre     `json:"genres"`
	ExternalIDs   externalIDs `json:"external_ids"`
}

func (m Movie) Year() int { return year(m.ReleaseDate) }

func (c *Client) Movie(ctx context.Context, id int64) (Movie, error) {
	var m Movie
	err := c.get(ctx, "/movie/"+strconv.FormatInt(id, 10), url.Values{"append_to_response": {"external_ids"}}, &m)
	if m.IMDBID == "" {
		m.IMDBID = m.ExternalIDs.IMDBID
	}
	return m, err
}

type SeasonSummary struct {
	SeasonNumber int    `json:"season_number"`
	Name         string `json:"name"`
	EpisodeCount int    `json:"episode_count"`
	AirDate      string `json:"air_date"`
	PosterPath   string `json:"poster_path"`
}

type Show struct {
	ID               int64           `json:"id"`
	Name             string          `json:"name"`
	OriginalName     string          `json:"original_name"`
	Overview         string          `json:"overview"`
	FirstAirDate     string          `json:"first_air_date"`
	PosterPath       string          `json:"poster_path"`
	BackdropPath     string          `json:"backdrop_path"`
	Status           string          `json:"status"`
	VoteAverage      float64         `json:"vote_average"`
	Genres           []Genre         `json:"genres"`
	NumberOfSeasons  int             `json:"number_of_seasons"`
	NumberOfEpisodes int             `json:"number_of_episodes"`
	Seasons          []SeasonSummary `json:"seasons"`
	ExternalIDs      externalIDs     `json:"external_ids"`
}

func (s Show) Year() int { return year(s.FirstAirDate) }

func (c *Client) Show(ctx context.Context, id int64) (Show, error) {
	var s Show
	err := c.get(ctx, "/tv/"+strconv.FormatInt(id, 10), url.Values{"append_to_response": {"external_ids"}}, &s)
	return s, err
}

type Episode struct {
	SeasonNumber  int    `json:"season_number"`
	EpisodeNumber int    `json:"episode_number"`
	Name          string `json:"name"`
	AirDate       string `json:"air_date"`
	Overview      string `json:"overview"`
}

type Season struct {
	SeasonNumber int       `json:"season_number"`
	Name         string    `json:"name"`
	Episodes     []Episode `json:"episodes"`
}

func (c *Client) Season(ctx context.Context, showID int64, season int) (Season, error) {
	var s Season
	err := c.get(ctx, fmt.Sprintf("/tv/%d/season/%d", showID, season), nil, &s)
	return s, err
}

func year(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}
