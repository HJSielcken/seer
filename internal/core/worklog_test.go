package core

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

func logged() (*Service, *bytes.Buffer) {
	var out bytes.Buffer
	return &Service{Log: slog.New(slog.NewTextHandler(&out, nil))}, &out
}

func TestWhyNot(t *testing.T) {
	got := whyNot([]release.Scored{
		{Release: release.Release{Title: "A"}, Rejected: []string{"too big (12.0 GB per hour)", "wrong year"}},
		{Release: release.Release{Title: "B"}, Rejected: []string{"too big (9.0 GB per hour)"}},
	})
	want := []any{"reasons", "2 too big, 1 wrong year", "closest", "B", "because", "too big (9.0 GB per hour)"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %v, want %v", i, got[i], want[i])
		}
	}
	if whyNot(nil) != nil {
		t.Error("nothing found has no reasons")
	}
}

func TestSkippedOnce(t *testing.T) {
	s, out := logged()
	m := store.Media{ID: 1, Title: "Dune"}
	for _, why := range []string{"a", "a", "b", "", "b"} {
		s.skipped(m, why)
	}
	if n := strings.Count(out.String(), "not searched now"); n != 3 {
		t.Errorf("logged %d times: %s", n, out)
	}
}

func TestChangedSettings(t *testing.T) {
	old := config.Default()
	st := old
	st.TMDB.APIKey, st.MCP.Enabled = "secret", !old.MCP.Enabled
	if got := strings.Join(changedSettings(old, st), " "); got != "tmdb mcp" {
		t.Error(got)
	}
	if got := changedSettings(old, old); got != nil {
		t.Error(got)
	}
}

func TestSlowCallsHideTheQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	s, out := logged()
	c := http.Client{Transport: slowCalls{s, "TMDB", 0}}
	resp, err := c.Get(srv.URL + "/3/movie/1?api_key=secret")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !strings.Contains(out.String(), "path=/3/movie/1") || strings.Contains(out.String(), "secret") {
		t.Error(out)
	}
}
