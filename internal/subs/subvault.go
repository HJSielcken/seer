package subs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const SubVaultURL = "https://api.subvault.tv"

// SubVault, called Gestdown until late 2026, has the subtitles of Addic7ed and
// SuperSubtitles. It covers series only and needs no account.
type SubVault struct {
	BaseURL string
	Enabled bool
	HTTP    *http.Client

	busy pause
}

func NewSubVault(enabled bool) *SubVault {
	return &SubVault{BaseURL: SubVaultURL, Enabled: enabled, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (v *SubVault) Name() string     { return NameSubVault }
func (v *SubVault) Configured() bool { return v.Enabled }
func (v *SubVault) Covers(q Query) bool {
	return q.IsEpisode() && q.TVDBID > 0 && languageNames[q.Language] != ""
}

func (v *SubVault) get(ctx context.Context, path string) ([]byte, error) {
	if v.busy.active() {
		return nil, ErrBusy
	}
	data, err := fetch(ctx, v.HTTP, strings.TrimRight(v.BaseURL, "/")+path, "seer v0.1")
	if errors.Is(err, ErrBusy) {
		v.busy.start(time.Minute)
	}
	return data, err
}

type subVaultShows struct {
	Shows []struct {
		ID string `json:"id"`
	} `json:"shows"`
}

func (v *SubVault) shows(ctx context.Context, tvdbID int64) (subVaultShows, error) {
	var r subVaultShows
	data, err := v.get(ctx, fmt.Sprintf("/shows/external/tvdb/%d", tvdbID))
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(data, &r)
}

func (v *SubVault) Search(ctx context.Context, q Query) ([]Subtitle, error) {
	shows, err := v.shows(ctx, q.TVDBID)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Subtitle
	for _, show := range shows.Shows {
		data, err := v.get(ctx, fmt.Sprintf("/subtitles/get/%s/%d/%d/%s",
			url.PathEscape(show.ID), q.Season, q.Episode, url.PathEscape(languageNames[q.Language])))
		if isStatus(err, http.StatusNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		var r struct {
			Subtitles []struct {
				ID            string `json:"subtitleId"`
				Version       string `json:"version"`
				Release       string `json:"release"`
				Completed     bool   `json:"completed"`
				HearingImpair bool   `json:"hearingImpaired"`
				Downloads     int    `json:"downloadCount"`
			} `json:"matchingSubtitles"`
			Episode struct {
				Season int    `json:"season"`
				Number int    `json:"number"`
				Title  string `json:"title"`
			} `json:"episode"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return out, err
		}
		if len(r.Subtitles) == 0 || r.Episode.Season != q.Season || r.Episode.Number != q.Episode {
			continue
		}
		for _, s := range r.Subtitles {
			if !s.Completed || !reSubVaultID.MatchString(s.ID) {
				continue
			}
			release := s.Release
			if release == "" {
				release = s.Version
			}
			out = append(out, Subtitle{ID: s.ID, Release: release, Language: q.Language, HearingImpair: s.HearingImpair,
				Downloads: s.Downloads, Uncertain: !sameEpisode(r.Episode.Title, q.EpisodeTitle)})
		}
	}
	return withWords(out, q), nil
}

var (
	reSubVaultID   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
	reNumberedName = regexp.MustCompile(`(?i)^(?:episode|aflevering|folge|épisode|episodio) \d+$`)
)

// sameEpisode compares the title SubVault has for an episode with ours.
// SubVault answers for any number: an episode it doesn't know is called "N/A"
// and gets a subtitle of another one, and some shows are numbered differently.
func sameEpisode(theirs, ours string) bool {
	switch strings.ToLower(strings.TrimSpace(theirs)) {
	case "", "n/a", "na", "unknown", "tbd", "tba", "-":
		return false
	}
	if ours == "" || reNumberedName.MatchString(strings.TrimSpace(ours)) {
		return true // nothing to compare with
	}
	return plainTitle(theirs) == plainTitle(ours)
}

func plainTitle(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, strings.ReplaceAll(s, "&", "and"))
}

func (v *SubVault) Download(ctx context.Context, sub Subtitle) ([]byte, error) {
	if !reSubVaultID.MatchString(sub.ID) {
		return nil, ErrUnknown
	}
	return v.get(ctx, "/subtitles/download/"+sub.ID)
}

// Check looks up a well-known show.
func (v *SubVault) Check(ctx context.Context) error {
	r, err := v.shows(ctx, 81189) // Breaking Bad
	if err == nil && len(r.Shows) == 0 {
		err = errors.New("found nothing for a show it should have")
	}
	return err
}
