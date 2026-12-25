package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	releasesURL = "https://api.github.com/repos/HJSielcken/seer"
	updateEvery = 6 * time.Hour
	updateRetry = 15 * time.Minute // after GitHub didn't answer
)

// Update is the latest release of seer. Without a Version none is known.
type Update struct {
	Version string `json:"version"`
	URL     string `json:"url"` // what is new in it
	APK     string `json:"apk"` // the Android app of it
	Current string `json:"current"`
	// Server means this server is older. The app waits for the server: they
	// are released together, and a newer app may ask what this one can't do.
	Server bool `json:"server"`
	// Releases are those up to Current, the newest first: what is new for a
	// page that is still of an older version.
	Releases []Release `json:"releases"`
}

// Release is a version of seer with what changed in it.
type Release struct {
	Version string   `json:"version"`
	Changes []string `json:"changes"`
}

type updateCheck struct {
	mu     sync.Mutex
	latest Update
}

// Update is what the last look at GitHub found.
func (s *Service) Update() Update {
	s.update.mu.Lock()
	defer s.update.mu.Unlock()
	u := s.update.latest
	u.Current = Version
	return u
}

func (s *Service) watchUpdates(ctx context.Context) {
	for {
		wait := updateEvery
		if err := s.checkUpdate(ctx, releasesURL, Version); err != nil && ctx.Err() == nil {
			s.Log.Info("can't look for a new version of seer", "err", err)
			wait = updateRetry
		} else if now, ok := parseVersion(Version); ok && !s.Update().knows(now) {
			wait = updateRetry // the image is there a moment before the release
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// knows tells whether the release of a version was found.
func (u Update) knows(v [3]int) bool {
	return slices.ContainsFunc(u.Releases, func(r Release) bool { x, _ := parseVersion(r.Version); return x == v })
}

// checkUpdate asks the repository at base for its releases, and whether current
// is older than the latest.
func (s *Service) checkUpdate(ctx context.Context, base, current string) error {
	var found []struct {
		Tag        string `json:"tag_name"`
		URL        string `json:"html_url"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := getGitHub(ctx, base+"/releases?per_page=30", &found); err != nil {
		return err
	}
	u := Update{Releases: []Release{}}
	var latest [3]int
	tag := ""
	for _, rel := range found {
		name, tagged := strings.CutPrefix(rel.Tag, "v")
		v, ok := parseVersion(name)
		if !tagged || !ok || rel.Draft || rel.Prerelease {
			continue
		}
		if now, ok := parseVersion(current); ok && !older(now, v) {
			u.Releases = append(u.Releases, Release{Version: name, Changes: changesIn(rel.Body)})
		}
		if tag != "" && !older(latest, v) {
			continue
		}
		latest, tag = v, rel.Tag
		u.Version, u.URL, u.APK = name, rel.URL, ""
		for _, a := range rel.Assets {
			if strings.HasSuffix(a.Name, ".apk") {
				u.APK = a.URL
			}
		}
	}
	if tag == "" {
		return errors.New("GitHub has no release of seer")
	}
	slices.SortStableFunc(u.Releases, func(a, b Release) int {
		x, _ := parseVersion(a.Version)
		y, _ := parseVersion(b.Version)
		return slices.Compare(y[:], x[:])
	})
	if now, ok := parseVersion(current); ok {
		u.Server = older(now, latest)
	} else if sha, ok := strings.CutPrefix(current, "sha-"); ok {
		// A build of main: older when the release has commits it lacks.
		var diff struct {
			AheadBy int `json:"ahead_by"`
		}
		if err := getGitHub(ctx, base+"/compare/"+url.PathEscape(sha)+"..."+url.PathEscape(tag), &diff); err != nil {
			return err
		}
		u.Server = diff.AheadBy > 0
	}
	s.update.mu.Lock()
	defer s.update.mu.Unlock()
	if u.Server && s.update.latest.Version != u.Version {
		s.Log.Info("a new version of seer is out", "version", u.Version, "current", current)
	}
	s.update.latest = u
	return nil
}

// A line of the notes GitHub writes for a release: a pull request.
var changeLine = regexp.MustCompile(`(?m)^\* (.+) by @\S+ in https://\S+\s*$`)

func changesIn(notes string) []string {
	out := []string{}
	for _, m := range changeLine.FindAllStringSubmatch(notes, -1) {
		out = append(out, m[1])
	}
	return out
}

func getGitHub(ctx context.Context, u string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "seer")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub answered %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(into)
}

// parseVersion reads a version such as 0.2.0. Other builds have none.
func parseVersion(v string) (out [3]int, ok bool) {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func older(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
