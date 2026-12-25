package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// checkUpdate asks the repository at base for its latest release, and whether
// current is older.
func (s *Service) checkUpdate(ctx context.Context, base, current string) error {
	var rel struct {
		Tag    string `json:"tag_name"`
		URL    string `json:"html_url"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := getGitHub(ctx, base+"/releases/latest", &rel); err != nil {
		return err
	}
	u := Update{Version: strings.TrimPrefix(rel.Tag, "v"), URL: rel.URL}
	latest, ok := parseVersion(u.Version)
	if !ok {
		return fmt.Errorf("the latest release has no version: %q", rel.Tag)
	}
	for _, a := range rel.Assets {
		if strings.HasSuffix(a.Name, ".apk") {
			u.APK = a.URL
		}
	}
	if now, ok := parseVersion(current); ok {
		u.Server = older(now, latest)
	} else if sha, ok := strings.CutPrefix(current, "sha-"); ok {
		// A build of main: older when the release has commits it lacks.
		var diff struct {
			AheadBy int `json:"ahead_by"`
		}
		if err := getGitHub(ctx, base+"/compare/"+url.PathEscape(sha)+"..."+url.PathEscape(rel.Tag), &diff); err != nil {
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
