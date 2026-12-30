package core

import (
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

func TestSentence(t *testing.T) {
	for in, want := range map[string]string{
		"":                              "",
		"this request is closed":        "This request is closed.",
		"seer can't connect":            "seer can't connect.",
		"qBittorrent login failed":      "qBittorrent login failed.",
		"a is out of date. Make a new?": "A is out of date. Make a new?",
		"élan":                          "Élan.",
	} {
		if got := Sentence(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestDownloadTexts(t *testing.T) {
	zero, one := 0, 1
	for _, c := range []struct {
		season   *int
		episodes []int
		title    string
		want     string
	}{
		{nil, nil, "Dune.2021.1080p", ""},
		{&one, []int{5}, "Show.S01E05.1080p", "Season 1, episode 5"},
		{&one, []int{1, 2, 3}, "Show.S01.1080p", "Season 1"},
		{&one, []int{1, 2}, "Show.S01E01E02.1080p", "Season 1, episodes 1 and 2"},
		{&zero, []int{3}, "Show.S00E03.1080p", "Specials, episode 3"},
	} {
		if got := downloadPart(c.season, c.episodes, c.title); got != c.want {
			t.Errorf("%s: got %q, want %q", c.title, got, c.want)
		}
	}
	for _, c := range []struct {
		part, reason string
		again        bool
		want         string
	}{
		{"Season 1, episode 5", "No progress for 15 minutes", true,
			"Season 1, episode 5 made no progress for 15 minutes. Searching for another download."},
		{"Season 1", "Can't add this to the library: no file matches an episode", false,
			"Season 1 can't be added to the library: no file matches an episode."},
		{"Season 1", "Contains no video", false, "Season 1 contains no video."},
		{"Season 1", "qBittorrent can't find the files", false, "Season 1 failed: qBittorrent can't find the files."},
		{"", "No progress for 15 minutes", false, "No progress for 15 minutes."},
	} {
		if got := failedText(c.part, c.reason, c.again); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestRequestTexts(t *testing.T) {
	for _, c := range []struct {
		seasons []int
		choice  string
		want    string
	}{
		{nil, "", "Requested by Anna."},
		{[]int{2}, "", "Anna requests season 2."},
		{nil, MonitorAll, "Anna requests all episodes."},
		{nil, MonitorFirst, "Anna requests the first season."},
	} {
		if got := requestText("Anna", requestPart(c.seasons, c.choice)); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestHeadline(t *testing.T) {
	for _, c := range []struct{ kind, title, want string }{
		{EventBroken, "Jellyfin", "Jellyfin doesn't work"},
		{EventSolved, "Jellyfin", "Jellyfin works again"},
		{EventBroken, diskName + "/movies", "Not enough disk space on /movies"},
		{EventSolved, diskName + "/movies", "Enough disk space on /movies again"},
		{EventGrabbed, "Dune", "Download started: Dune"},
	} {
		if got := subject(headline(store.Event{Kind: c.kind, Title: c.title})); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestTrouble(t *testing.T) {
	for raw, want := range map[string]string{
		"context deadline exceeded":                                                                                   "No answer.",
		"dial tcp: lookup prowlarr on 127.0.0.11:53: no such host":                                                    "The address doesn't exist, or seer can't find it.",
		"dial tcp 10.0.0.2:9696: connect: connection refused":                                                         "seer can't connect.",
		"HTTP 503 Service Unavailable":                                                                                "Has a problem of its own. Usually works again later.",
		`FlareSolverr can't be reached: Post "http://flaresolverr:8191/v1": context deadline exceeded`:                "seer can't reach FlareSolverr.",
		`FlareSolverr was still busy after 55 seconds: Post "http://flaresolverr:8191/v1": context deadline exceeded`: "FlareSolverr took too long to get past the Cloudflare check.",
		"FlareSolverr gave no usable answer: 502 Bad Gateway: invalid character '<'":                                  "FlareSolverr gave no usable answer.",
		"FlareSolverr could not pass the Cloudflare check: Error solving the challenge. Timeout after 45.0 seconds.":  "FlareSolverr can't get past the Cloudflare check.",
		"something else": "",
	} {
		if got := trouble(raw); got != want {
			t.Errorf("%q: got %q, want %q", raw, got, want)
		}
	}
	for d, want := range map[time.Duration]string{
		time.Minute: "1 minute", 15 * time.Minute: "15 minutes", 2 * time.Hour: "2 hours", 72 * time.Hour: "3 days",
	} {
		if got := howLong(d); got != want {
			t.Errorf("%v: got %q, want %q", d, got, want)
		}
	}
}
