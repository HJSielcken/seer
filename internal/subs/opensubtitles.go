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
	"sort"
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

func (o *OpenSubtitles) Configured() bool { return o.APIKey != "" }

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
	Season   int
	Episode  int
	Release  string // release / file name for matching
	ByRating bool   // best rated first, instead of OpenSubtitles' own order
}

type Subtitle struct {
	FileID        int64   `json:"fileId"`
	Release       string  `json:"release"`
	Language      string  `json:"language"`
	HearingImpair bool    `json:"hearingImpaired"`
	HashMatch     bool    `json:"hashMatch"`
	Rating        float64 `json:"rating"` // 0-10, 0 without votes
	Votes         int     `json:"votes"`
	Downloads     int     `json:"downloads"`
	Trusted       bool    `json:"trusted"`
	MachineMade   bool    `json:"machineMade"`
	Score         float64 `json:"score"`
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
			Files             []struct {
				FileID   int64  `json:"file_id"`
				FileName string `json:"file_name"`
			} `json:"files"`
		} `json:"attributes"`
	} `json:"data"`
}

// Search returns candidate subtitles, unscored.
func (o *OpenSubtitles) Search(ctx context.Context, q Query) ([]Subtitle, error) {
	v := url.Values{"languages": {q.Language}}
	if q.Hash != "" {
		v.Set("moviehash", q.Hash)
	}
	imdb := strings.TrimPrefix(strings.ToLower(q.IMDBID), "tt")
	imdb = strings.TrimLeft(imdb, "0")
	if q.Season > 0 || q.Episode > 0 {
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
	if q.ByRating {
		v.Set("order_by", "ratings")
		v.Set("order_direction", "desc")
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
		out = append(out, Subtitle{FileID: a.Files[0].FileID, Release: release, Language: a.Language,
			HearingImpair: a.HearingImpaired, HashMatch: a.MovieHashMatch,
			Rating: a.Ratings, Votes: a.Votes, Downloads: a.DownloadCount,
			Trusted: a.FromTrusted, MachineMade: a.AITranslated || a.MachineTranslated})
	}
	if q.ByRating {
		sort.SliceStable(out, func(i, j int) bool {
			a, b := out[i], out[j]
			if a.Rating != b.Rating {
				return a.Rating > b.Rating
			}
			if a.Votes != b.Votes {
				return a.Votes > b.Votes
			}
			return a.Downloads > b.Downloads
		})
	}
	return out, nil
}

// Download fetches the subtitle file. It returns ErrQuota when the daily
// quota is exhausted (and until it resets).
func (o *OpenSubtitles) Download(ctx context.Context, fileID int64) ([]byte, error) {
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

// Pick scores candidates and returns the best one, or false. Hash matches
// win; then release-name similarity; non-HI is preferred when preferNonHI.
// Machine translations are skipped.
func Pick(cands []Subtitle, release string, preferNonHI bool) (Subtitle, bool) {
	want := tokens(release)
	best, ok := Subtitle{}, false
	for _, c := range cands {
		if c.MachineMade {
			continue
		}
		s := 0.0
		if c.HashMatch {
			s += 100
		}
		s += 40 * overlap(want, tokens(c.Release))
		if c.Trusted {
			s += 5
		}
		if preferNonHI && !c.HearingImpair {
			s += 10
		}
		s += min(5, float64(c.Downloads)/1000)
		c.Score = s
		if !ok || s > best.Score {
			best, ok = c, true
		}
	}
	return best, ok
}

func tokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		out[f] = true
	}
	return out
}

func overlap(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	n := 0
	for k := range a {
		if b[k] {
			n++
		}
	}
	return float64(n) / float64(len(a))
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
