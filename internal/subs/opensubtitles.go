package subs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const OpenSubtitlesURL = "https://api.opensubtitles.com/api/v1"

// ErrQuota is returned when the daily download quota is used up.
var ErrQuota = errors.New("opensubtitles: daily download quota reached")

// OpenSubtitles is a client for the OpenSubtitles.com REST API.
type OpenSubtitles struct {
	BaseURL  string
	APIKey   string
	Username string
	Password string
	HTTP     *http.Client

	mu          sync.Mutex
	token       string
	tokenAt     time.Time
	quotaResets time.Time
}

func NewOpenSubtitles(apiKey, user, pass string) *OpenSubtitles {
	return &OpenSubtitles{BaseURL: OpenSubtitlesURL, APIKey: apiKey, Username: user, Password: pass,
		HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (o *OpenSubtitles) Name() string      { return NameOpenSubtitles }
func (o *OpenSubtitles) Configured() bool  { return o.APIKey != "" }
func (o *OpenSubtitles) Covers(Query) bool { return true }

func (o *OpenSubtitles) do(ctx context.Context, method, path string, q url.Values, body, out any, auth bool) (*http.Response, error) {
	u := strings.TrimRight(o.BaseURL, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Api-Key", o.APIKey)
	req.Header.Set("User-Agent", "seer v0.1")
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth && o.token != "" {
		req.Header.Set("Authorization", "Bearer "+o.token)
	}
	resp, err := o.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode/100 != 2 {
		return resp, fmt.Errorf("opensubtitles %s: %s %s", path, resp.Status, strings.TrimSpace(string(data[:min(len(data), 300)])))
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return resp, fmt.Errorf("opensubtitles %s: %w", path, err)
		}
	}
	return resp, nil
}

// login gets a user token (needed for more than the anonymous quota).
func (o *OpenSubtitles) login(ctx context.Context) error {
	if o.Username == "" || (o.token != "" && time.Since(o.tokenAt) < 12*time.Hour) {
		return nil
	}
	var r struct {
		Token   string `json:"token"`
		BaseURL string `json:"base_url"`
	}
	if _, err := o.do(ctx, http.MethodPost, "/login", nil, map[string]string{"username": o.Username, "password": o.Password}, &r, false); err != nil {
		return err
	}
	o.token, o.tokenAt = r.Token, time.Now()
	return nil
}

// Query describes the video we want subtitles for.
type Query struct {
	Language string // ISO 639-1, e.g. "en"
	Hash     string
	IMDBID   string // movie, or the show for episodes
	TMDBID   int64
	TVDBID   int64 // the show, for episodes
	Season   int
	Episode  int
	// EpisodeTitle is compared with the title a provider has for the episode.
	EpisodeTitle string
	// Words are someone's own search words. OpenSubtitles searches with them
	// instead of the ids; the other sites only list what they have for the
	// title, and leave out what doesn't have them.
	Words  string
	Titles []string // names of the movie or show, which the words may repeat
}

// reNamesEpisode finds words that say themselves which episode is meant.
var reNamesEpisode = regexp.MustCompile(`(?i)\b(?:s\d{1,2}[ ._-]?e\d{1,3}|\d{1,2}x\d{2,3})\b`)

// IsEpisode reports whether the video is an episode rather than a movie.
func (q Query) IsEpisode() bool { return q.Season > 0 || q.Episode > 0 }

type Subtitle struct {
	Provider      string  `json:"provider"`
	ID            string  `json:"id"` // the provider's own id
	Release       string  `json:"release"`
	Language      string  `json:"language"`
	HearingImpair bool    `json:"hearingImpaired"`
	HashMatch     bool    `json:"hashMatch"`
	Rating        float64 `json:"rating"` // 0-10, 0 without votes
	Votes         int     `json:"votes"`
	Downloads     int     `json:"downloads"`
	Trusted       bool    `json:"trusted"`
	MachineMade   bool    `json:"machineMade"`
	Uncertain     bool    `json:"uncertain"` // may be for another movie or episode
	Forced        bool    `json:"forced"`    // only the lines in another language
	PageURL       string  `json:"pageUrl"`   // about it on the site, "" when there is none
	Score         float64 `json:"score"`     // how well it matches the video, 0-100
	Blocked       bool    `json:"blocked"`   // blacklisted by hand
}

type searchResp struct {
	Data []struct {
		Attributes struct {
			Language          string  `json:"language"`
			Release           string  `json:"release"`
			HearingImpaired   bool    `json:"hearing_impaired"`
			MovieHashMatch    bool    `json:"moviehash_match"`
			Ratings           float64 `json:"ratings"`
			Votes             int     `json:"votes"`
			DownloadCount     int     `json:"download_count"`
			FromTrusted       bool    `json:"from_trusted"`
			AITranslated      bool    `json:"ai_translated"`
			MachineTranslated bool    `json:"machine_translated"`
			ForeignPartsOnly  bool    `json:"foreign_parts_only"`
			URL               string  `json:"url"`
			Feature           feature `json:"feature_details"`
			Files             []struct {
				FileID   int64  `json:"file_id"`
				FileName string `json:"file_name"`
			} `json:"files"`
		} `json:"attributes"`
	} `json:"data"`
}

// feature is the movie or episode a subtitle is for.
type feature struct {
	IMDBID       int64 `json:"imdb_id"`
	TMDBID       int64 `json:"tmdb_id"`
	ParentIMDBID int64 `json:"parent_imdb_id"`
	ParentTMDBID int64 `json:"parent_tmdb_id"`
	Season       int   `json:"season_number"`
	Episode      int   `json:"episode_number"`
}

// matches reports whether this is surely what the query is about.
func (d feature) matches(q Query, imdb string) bool {
	id, tmdb := d.IMDBID, d.TMDBID
	if q.IsEpisode() {
		if d.Season != q.Season || d.Episode != q.Episode {
			return false
		}
		id, tmdb = d.ParentIMDBID, d.ParentTMDBID
	}
	return id > 0 && strconv.FormatInt(id, 10) == imdb || tmdb > 0 && tmdb == q.TMDBID
}

// Search returns candidate subtitles, unscored; see Rank and Pick.
func (o *OpenSubtitles) Search(ctx context.Context, q Query) ([]Subtitle, error) {
	v := url.Values{"languages": {q.Language}}
	words := strings.ToLower(strings.Join(strings.Fields(q.Words), " "))
	if q.Hash != "" && words == "" {
		v.Set("moviehash", q.Hash)
	}
	imdb := strings.TrimPrefix(strings.ToLower(q.IMDBID), "tt")
	imdb = strings.TrimLeft(imdb, "0")
	if words != "" {
		v.Set("query", words)
		if !q.IsEpisode() {
			v.Set("type", "movie")
		} else if v.Set("type", "episode"); !reNamesEpisode.MatchString(words) {
			v.Set("season_number", strconv.Itoa(q.Season))
			v.Set("episode_number", strconv.Itoa(q.Episode))
		}
	} else if q.IsEpisode() {
		v.Set("type", "episode")
		if imdb != "" {
			v.Set("parent_imdb_id", imdb)
		} else if q.TMDBID > 0 {
			v.Set("parent_tmdb_id", strconv.FormatInt(q.TMDBID, 10))
		}
		v.Set("season_number", strconv.Itoa(q.Season))
		v.Set("episode_number", strconv.Itoa(q.Episode))
	} else {
		v.Set("type", "movie")
		if imdb != "" {
			v.Set("imdb_id", imdb)
		} else if q.TMDBID > 0 {
			v.Set("tmdb_id", strconv.FormatInt(q.TMDBID, 10))
		}
	}
	var r searchResp
	if _, err := o.do(ctx, http.MethodGet, "/subtitles", v, nil, &r, false); err != nil {
		return nil, err
	}
	var out []Subtitle
	for _, d := range r.Data {
		a := d.Attributes
		if len(a.Files) == 0 {
			continue
		}
		release := a.Release
		if release == "" {
			release = a.Files[0].FileName
		}
		out = append(out, Subtitle{ID: strconv.FormatInt(a.Files[0].FileID, 10), Release: release, Language: a.Language,
			HearingImpair: a.HearingImpaired, HashMatch: a.MovieHashMatch,
			Rating: a.Ratings, Votes: a.Votes, Downloads: a.DownloadCount,
			Trusted: a.FromTrusted, MachineMade: a.AITranslated || a.MachineTranslated,
			Uncertain: words != "" && !a.Feature.matches(q, imdb), Forced: a.ForeignPartsOnly, PageURL: webPage(a.URL)})
	}
	return out, nil
}

// webPage is u if it can be linked to.
func webPage(u string) string {
	if strings.HasPrefix(u, "https://") {
		return u
	}
	return ""
}

// Download fetches the subtitle file. It returns ErrQuota when the daily
// quota is exhausted (and until it resets).
func (o *OpenSubtitles) Download(ctx context.Context, sub Subtitle) ([]byte, error) {
	fileID, err := strconv.ParseInt(sub.ID, 10, 64)
	if err != nil || fileID <= 0 {
		return nil, ErrUnknown
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if time.Now().Before(o.quotaResets) {
		return nil, ErrQuota
	}
	if err := o.login(ctx); err != nil {
		return nil, err
	}
	var r struct {
		Link      string `json:"link"`
		Remaining int    `json:"remaining"`
		ResetTime string `json:"reset_time_utc"`
	}
	resp, err := o.do(ctx, http.MethodPost, "/download", nil, map[string]any{"file_id": fileID}, &r, true)
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusNotAcceptable || resp.StatusCode == http.StatusTooManyRequests) {
			o.quotaResets = time.Now().Add(6 * time.Hour)
			return nil, ErrQuota
		}
		return nil, err
	}
	if r.Remaining <= 0 {
		if t, err := time.Parse(time.RFC3339, r.ResetTime); err == nil {
			o.quotaResets = t
		} else {
			o.quotaResets = time.Now().Add(6 * time.Hour)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.Link, nil)
	if err != nil {
		return nil, err
	}
	fr, err := o.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer fr.Body.Close()
	if fr.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("opensubtitles file: %s", fr.Status)
	}
	return io.ReadAll(io.LimitReader(fr.Body, 4<<20))
}

// Account is what OpenSubtitles says about the configured account.
type Account struct {
	LoggedIn  bool
	Level     string
	Allowed   int
	Remaining int
}

// Check verifies the API key (and login, when set) and reports the quota.
func (o *OpenSubtitles) Check(ctx context.Context) (Account, error) {
	if o.Username == "" {
		// Without an account only the key can be checked, with a search.
		_, err := o.Search(ctx, Query{Language: "en", IMDBID: "tt0133093"})
		return Account{}, err
	}
	if err := o.login(ctx); err != nil {
		return Account{}, err
	}
	var r struct {
		Data struct {
			Level              string `json:"level"`
			AllowedDownloads   int    `json:"allowed_downloads"`
			RemainingDownloads int    `json:"remaining_downloads"`
		} `json:"data"`
	}
	if _, err := o.do(ctx, http.MethodGet, "/infos/user", nil, nil, &r, true); err != nil {
		return Account{}, err
	}
	return Account{LoggedIn: true, Level: r.Data.Level, Allowed: r.Data.AllowedDownloads, Remaining: r.Data.RemainingDownloads}, nil
}
