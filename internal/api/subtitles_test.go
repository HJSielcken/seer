package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

type fakeSite struct{ name string }

func (p fakeSite) Name() string           { return p.name }
func (p fakeSite) Configured() bool       { return true }
func (p fakeSite) Covers(subs.Query) bool { return true }
func (p fakeSite) Search(_ context.Context, q subs.Query) ([]subs.Subtitle, error) {
	if p.name == "down" {
		return nil, subs.ErrBusy
	}
	return []subs.Subtitle{{ID: "1", Release: "Alien.1979.1080p.BluRay.x264-" + q.Words}}, nil
}
func (p fakeSite) Download(context.Context, subs.Subtitle) ([]byte, error) { return nil, nil }

// Every site that is done gives a line, and the words reach the sites.
func TestFindSubtitlesInParts(t *testing.T) {
	m := newMCP(t)
	ctx := context.Background()
	m.svc.NewSubs = func(config.Settings) core.SubtitleSearcher { return subs.Providers{fakeSite{"up"}, fakeSite{"down"}} }
	if err := m.svc.SaveSettings(ctx, m.svc.Settings()); err != nil {
		t.Fatal(err)
	}
	media := store.Media{Type: "movie", TMDBID: 348, Title: "Alien", Year: 1979}
	if err := m.svc.Store.UpsertMedia(ctx, &media); err != nil {
		t.Fatal(err)
	}
	f := store.File{MediaID: media.ID, Path: "/x/Alien.mkv"}
	if err := m.svc.Store.AddFile(ctx, &f); err != nil {
		t.Fatal(err)
	}
	get := func(path string) (int, string) {
		req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/files/%d/subtitles/%s", m.url, f.ID, path), nil)
		req.SetBasicAuth("admin", "fallback")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, strings.TrimSpace(string(b))
	}
	code, body := get("en?q=GRP")
	lines := strings.Split(body, "\n")
	if code != 200 || len(lines) != 2 {
		t.Fatalf("%d %s", code, body)
	}
	var got core.SubtitleSearch
	if err := json.Unmarshal([]byte(lines[1]), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Subtitles) != 1 || got.Subtitles[0].Group != "GRP" || len(got.Errors) != 1 || !strings.HasPrefix(got.Errors[0], "down: ") || got.Sites != 2 || got.Waiting == nil || len(got.Waiting) != 0 {
		t.Errorf("%s", lines[1])
	}
	if code, body := get("qq"); code != http.StatusBadRequest {
		t.Errorf("unknown language: %d %s", code, body)
	}
}
