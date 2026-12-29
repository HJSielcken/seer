// Package tmdb is a small client for The Movie Database v3 API.
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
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

	recommended recommendedCache
	movies      recentCache[Movie]
	shows       recentCache[Show]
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
	if c.Language != "" && !q.Has("language") {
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

// Raw returns TMDB's own answer to a GET, for looking into what it has.
func (c *Client) Raw(ctx context.Context, path string, q url.Values) (json.RawMessage, error) {
	var out json.RawMessage
	err := c.get(ctx, path, q, &out)
	return out, err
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

// Search searches movies ("movie"), shows ("tv") or both ("").
func (c *Client) Search(ctx context.Context, query, typ string, pageNo int) ([]Result, int, error) {
	q := url.Values{"query": {query}, "page": {strconv.Itoa(max(pageNo, 1))}, "include_adult": {"false"}}
	path := "/search/multi"
	if typ == "movie" || typ == "tv" {
		path = "/search/" + typ
	}
	var p page
	if err := c.get(ctx, path, q, &p); err != nil {
		return nil, 0, err
	}
	return p.results(typ), p.TotalPages, nil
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

// recommendedCache keeps the recommendations per title for a day.
type recommendedCache struct {
	mu sync.Mutex
	m  map[string]recommendedEntry
}

type recommendedEntry struct {
	results []Result
	at      time.Time
}

// Recommendations returns what TMDB recommends to people who like a title.
// The answer is kept for a day and shared, so don't change it.
func (c *Client) Recommendations(ctx context.Context, typ string, id int64) ([]Result, error) {
	path := fmt.Sprintf("/%s/%d/recommendations", typ, id)
	c.recommended.mu.Lock()
	e, ok := c.recommended.m[path]
	c.recommended.mu.Unlock()
	if ok && time.Since(e.at) < 24*time.Hour {
		return e.results, nil
	}
	var p page
	if err := c.get(ctx, path, nil, &p); err != nil {
		return nil, err
	}
	e = recommendedEntry{results: p.results(typ), at: time.Now()}
	c.recommended.mu.Lock()
	if c.recommended.m == nil {
		c.recommended.m = map[string]recommendedEntry{}
	}
	c.recommended.m[path] = e
	c.recommended.mu.Unlock()
	return e.results, nil
}

// AlternativeTitles returns the other titles of a movie or show in the United
// States, in the countries it is from and in other English-speaking countries,
// in that order.
func (c *Client) AlternativeTitles(ctx context.Context, typ string, id int64) ([]string, error) {
	type title struct {
		Country string `json:"iso_3166_1"`
		Title   string `json:"title"`
	}
	var d struct {
		Origin    []string `json:"origin_country"`
		Producers []struct {
			Country string `json:"iso_3166_1"`
		} `json:"production_countries"`
		Alternative struct {
			Titles  []title `json:"titles"`  // of a movie
			Results []title `json:"results"` // of a show
		} `json:"alternative_titles"`
	}
	q := url.Values{"append_to_response": {"alternative_titles"}}
	if err := c.get(ctx, fmt.Sprintf("/%s/%d", typ, id), q, &d); err != nil {
		return nil, err
	}
	if len(d.Origin) == 0 {
		for _, p := range d.Producers {
			d.Origin = append(d.Origin, p.Country)
		}
	}
	countries := append(append([]string{"US"}, d.Origin...), "GB", "CA", "AU", "NZ", "IE")
	var out []string
	for _, country := range countries {
		for _, t := range append(d.Alternative.Titles, d.Alternative.Results...) {
			if name := strings.TrimSpace(t.Title); t.Country == country && name != "" && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out, nil
}

type Genre struct {
	Name string `json:"name"`
}

type Cast struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	ProfilePath string `json:"profile_path"`
}

type Crew struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Job  string `json:"job"`
}

type Credits struct {
	Cast []Cast `json:"cast"`
	Crew []Crew `json:"crew"`
}

type Video struct {
	Key      string `json:"key"`
	Site     string `json:"site"`
	Type     string `json:"type"`
	Official bool   `json:"official"`
	Name     string `json:"name"`
}

type Provider struct {
	Name     string `json:"provider_name"`
	LogoPath string `json:"logo_path"`
}

type RegionProviders struct {
	Link     string     `json:"link"`
	Flatrate []Provider `json:"flatrate"`
}

// Extras are the appended sub-resources shared by movies and shows.
type Extras struct {
	Credits Credits `json:"credits"`
	Videos  struct {
		Results []Video `json:"results"`
	} `json:"videos"`
	WatchProviders struct {
		Results map[string]RegionProviders `json:"results"`
	} `json:"watch/providers"`
	Recommendations page `json:"recommendations"`
	Similar         page `json:"similar"`
}

// Rich is the extra information shown on the detail page.
type Rich struct {
	Cast            []Cast           `json:"cast"`
	Directors       []string         `json:"directors"` // for apps from before DirectedBy
	DirectedBy      []PersonRef      `json:"directedBy"`
	Trailer         string           `json:"trailer"` // YouTube key
	Providers       *RegionProviders `json:"providers"`
	Certification   string           `json:"certification"`
	Recommendations []Result         `json:"recommendations"`
	Similar         []Result         `json:"similar"`
}

func (e Extras) rich(defType, region string) Rich {
	r := Rich{Recommendations: e.Recommendations.results(defType), Similar: e.Similar.results(defType)}
	if len(e.Credits.Cast) > 12 {
		r.Cast = e.Credits.Cast[:12]
	} else {
		r.Cast = e.Credits.Cast
	}
	for _, c := range e.Credits.Crew {
		if c.Job == "Director" {
			r.Directors = append(r.Directors, c.Name)
			r.DirectedBy = append(r.DirectedBy, PersonRef{ID: c.ID, Name: c.Name})
		}
	}
	best := -1
	for _, v := range e.Videos.Results {
		if v.Site != "YouTube" {
			continue
		}
		score := 0
		if v.Type == "Trailer" {
			score += 2
		}
		if v.Official {
			score++
		}
		if score > best {
			best, r.Trailer = score, v.Key
		}
	}
	if region == "" {
		region = "NL"
	}
	if p, ok := e.WatchProviders.Results[strings.ToUpper(region)]; ok {
		r.Providers = &p
	}
	return r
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
	VoteCount     int         `json:"vote_count"`
	Tagline       string      `json:"tagline"`
	Budget        int64       `json:"budget"`
	Revenue       int64       `json:"revenue"`
	OriginalLang  string      `json:"original_language"`
	// Collection is the series of films it belongs to, or nil.
	Collection *CollectionRef `json:"belongs_to_collection"`
	Extras
	ReleaseDates struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Dates   []struct {
				Certification string `json:"certification"`
				Type          int    `json:"type"`
				ReleaseDate   string `json:"release_date"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`
	Rich Rich `json:"rich"`
	// First digital and first disc release anywhere, YYYY-MM-DD or empty.
	DigitalRelease  string `json:"digitalRelease"`
	PhysicalRelease string `json:"physicalRelease"`
}

// HomeRelease is when a movie can first be watched at home: its digital or
// disc release, whichever comes first.
func (m Movie) HomeRelease() string {
	if m.DigitalRelease == "" || m.PhysicalRelease != "" && m.PhysicalRelease < m.DigitalRelease {
		return m.PhysicalRelease
	}
	return m.DigitalRelease
}

func (m Movie) Year() int { return year(m.ReleaseDate) }

func (c *Client) Movie(ctx context.Context, id int64) (Movie, error) {
	var m Movie
	err := c.get(ctx, "/movie/"+strconv.FormatInt(id, 10), url.Values{"append_to_response": {
		"external_ids,credits,videos,watch/providers,recommendations,similar,release_dates"}}, &m)
	if m.IMDBID == "" {
		m.IMDBID = m.ExternalIDs.IMDBID
	}
	m.Rich = m.Extras.rich("movie", c.Region)
	region := strings.ToUpper(c.Region)
	if region == "" {
		region = "NL"
	}
	for _, r := range m.ReleaseDates.Results {
		for _, d := range r.Dates {
			if (r.Country == region || r.Country == "US") && d.Certification != "" && (m.Rich.Certification == "" || r.Country == region) {
				m.Rich.Certification = d.Certification
			}
			first := map[int]*string{4: &m.DigitalRelease, 5: &m.PhysicalRelease}[d.Type]
			if first != nil && len(d.ReleaseDate) >= 10 && (*first == "" || d.ReleaseDate[:10] < *first) {
				*first = d.ReleaseDate[:10]
			}
		}
	}
	m.Extras = Extras{} // already summarised in Rich
	m.ReleaseDates.Results = nil
	return m, err
}

// Find looks up a TMDB id by an id from elsewhere; source is "tvdb_id" or
// "imdb_id". It returns 0 when TMDB does not know the id.
func (c *Client) Find(ctx context.Context, typ, source, id string) (int64, error) {
	var res struct {
		Movies []rawResult `json:"movie_results"`
		Shows  []rawResult `json:"tv_results"`
	}
	if err := c.get(ctx, "/find/"+url.PathEscape(id), url.Values{"external_source": {source}}, &res); err != nil {
		return 0, err
	}
	list := res.Movies
	if typ == "tv" {
		list = res.Shows
	}
	if len(list) == 0 {
		return 0, nil
	}
	return list[0].ID, nil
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
	OriginalLang     string          `json:"original_language"`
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
	VoteCount        int             `json:"vote_count"`
	Tagline          string          `json:"tagline"`
	EpisodeRunTime   []int           `json:"episode_run_time"`
	Networks         []struct {
		Name string `json:"name"`
	} `json:"networks"`
	NextEpisode *struct {
		AirDate       string `json:"air_date"`
		SeasonNumber  int    `json:"season_number"`
		EpisodeNumber int    `json:"episode_number"`
		Name          string `json:"name"`
	} `json:"next_episode_to_air"`
	Extras
	ContentRatings struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Rating  string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`
	Rich Rich `json:"rich"`
}

func (s Show) Year() int { return year(s.FirstAirDate) }

func (c *Client) Show(ctx context.Context, id int64) (Show, error) {
	var s Show
	err := c.get(ctx, "/tv/"+strconv.FormatInt(id, 10), url.Values{"append_to_response": {
		"external_ids,credits,videos,watch/providers,recommendations,similar,content_ratings"}}, &s)
	s.Rich = s.Extras.rich("tv", c.Region)
	region := strings.ToUpper(c.Region)
	if region == "" {
		region = "NL"
	}
	for _, r := range s.ContentRatings.Results {
		if r.Rating != "" && (r.Country == region || (r.Country == "US" && s.Rich.Certification == "")) {
			s.Rich.Certification = r.Rating
		}
	}
	s.Extras = Extras{}
	s.ContentRatings.Results = nil
	return s, err
}

// Lists available on the Discover page.
var lists = map[string]struct{ path, typ string }{
	"trending":        {"/trending/all/week", ""},
	"trending-movies": {"/trending/movie/week", "movie"},
	"trending-tv":     {"/trending/tv/week", "tv"},
	"popular-movies":  {"/movie/popular", "movie"},
	"upcoming":        {"/movie/upcoming", "movie"},
	"now-playing":     {"/movie/now_playing", "movie"},
	"top-movies":      {"/movie/top_rated", "movie"},
	"popular-tv":      {"/tv/popular", "tv"},
	"airing":          {"/tv/on_the_air", "tv"},
	"top-tv":          {"/tv/top_rated", "tv"},
}

// List returns one page of a named Discover list.
func (c *Client) List(ctx context.Context, name string, pageNo int) ([]Result, int, error) {
	l, ok := lists[name]
	if !ok {
		return nil, 0, fmt.Errorf("unknown list %q", name)
	}
	q := url.Values{"page": {strconv.Itoa(max(pageNo, 1))}}
	if c.Region != "" {
		q.Set("region", c.Region)
	}
	var p page
	if err := c.get(ctx, l.path, q, &p); err != nil {
		return nil, 0, err
	}
	return p.results(l.typ), p.TotalPages, nil
}

type Episode struct {
	SeasonNumber  int    `json:"season_number"`
	EpisodeNumber int    `json:"episode_number"`
	Name          string `json:"name"`
	AirDate       string `json:"air_date"`
	Overview      string `json:"overview"`
	Runtime       int    `json:"runtime"` // minutes, 0 when unknown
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

// Row is one Discover row.
type Row struct {
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	Results []Result `json:"results"`
}

type rowSpec struct {
	key, title, path string
	query            func(today time.Time) url.Values
}

func homeRows(typ, region string) []rowSpec {
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	if typ == "tv" {
		// Talk shows, news, reality and soaps crowd out actual series.
		const noFiller = "10763|10764|10766|10767"
		return []rowSpec{
			{"trending", "Trending this week", "/trending/tv/week", nil},
			{"new", "New series", "/discover/tv", func(t time.Time) url.Values {
				return url.Values{"first_air_date.gte": {day(t.AddDate(0, -4, 0))}, "first_air_date.lte": {day(t)},
					"sort_by": {"popularity.desc"}, "vote_count.gte": {"30"}, "without_genres": {noFiller}}
			}},
			{"airing", "New episodes this week", "/discover/tv", func(t time.Time) url.Values {
				return url.Values{"air_date.gte": {day(t.AddDate(0, 0, -7))}, "air_date.lte": {day(t.AddDate(0, 0, 7))},
					"sort_by": {"popularity.desc"}, "vote_count.gte": {"200"}, "without_genres": {noFiller + "|16|10762"}}
			}},
			{"top", "All-time favourites", "/discover/tv", func(time.Time) url.Values {
				return url.Values{"sort_by": {"vote_average.desc"}, "vote_count.gte": {"3000"}, "without_genres": {noFiller + "|16"}}
			}},
		}
	}
	return []rowSpec{
		{"trending", "Trending this week", "/trending/movie/week", nil},
		{"digital", "New to stream or buy", "/discover/movie", func(t time.Time) url.Values {
			// Digital (4) or physical (5) release in the last two months of
			// a film that premiered within the last year (no re-releases):
			// the movies you can actually download now.
			return url.Values{"with_release_type": {"4|5"}, "release_date.gte": {day(t.AddDate(0, -3, 0))},
				"release_date.lte": {day(t)}, "primary_release_date.gte": {day(t.AddDate(-1, 0, 0))},
				"sort_by": {"popularity.desc"}, "vote_count.gte": {"10"}}
		}},
		{"soon", "Coming to digital soon", "/discover/movie", func(t time.Time) url.Values {
			return url.Values{"with_release_type": {"4|5"}, "release_date.gte": {day(t.AddDate(0, 0, 1))},
				"release_date.lte": {day(t.AddDate(0, 2, 0))}, "primary_release_date.gte": {day(t.AddDate(0, -8, 0))},
				"sort_by": {"popularity.desc"}}
		}},
		{"top", "All-time favourites", "/discover/movie", func(time.Time) url.Values {
			return url.Values{"sort_by": {"vote_average.desc"}, "vote_count.gte": {"10000"}}
		}},
	}
}

// Home returns the Discover rows for movies or tv. Items already shown in
// an earlier row are left out of later rows.
func (c *Client) Home(ctx context.Context, typ string) ([]Row, error) {
	region := strings.ToUpper(c.Region)
	if region == "" {
		region = "NL"
	}
	specs := homeRows(typ, region)
	rows := make([]Row, len(specs))
	errs := make([]error, len(specs))
	var wg sync.WaitGroup
	for i, sp := range specs {
		wg.Add(1)
		go func(i int, sp rowSpec) {
			defer wg.Done()
			q := url.Values{}
			if sp.query != nil {
				q = sp.query(time.Now())
			}
			var p page
			if err := c.get(ctx, sp.path, q, &p); err != nil {
				errs[i] = err
				return
			}
			res := p.results(typ)
			// Discover rows lose titles to the rows above them (deduped
			// below), so take a second page to keep them full.
			if sp.query != nil && p.TotalPages > 1 {
				q.Set("page", "2")
				var p2 page
				if c.get(ctx, sp.path, q, &p2) == nil {
					res = append(res, p2.results(typ)...)
				}
			}
			rows[i] = Row{Key: sp.key, Title: sp.title, Results: res}
		}(i, sp)
	}
	wg.Wait()
	seen := map[int64]bool{}
	out := []Row{}
	for i, r := range rows {
		if errs[i] != nil {
			if i == 0 {
				return nil, errs[i]
			}
			continue
		}
		var keep []Result
		for _, x := range r.Results {
			if !seen[x.TMDBID] {
				seen[x.TMDBID] = true
				keep = append(keep, x)
			}
		}
		if len(keep) > 20 {
			keep = keep[:20]
		}
		r.Results = keep
		if len(keep) > 0 {
			out = append(out, r)
		}
	}
	return out, nil
}
