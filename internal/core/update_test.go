package core

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckUpdate(t *testing.T) {
	down := false
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case down:
			http.Error(w, "rate limit", http.StatusForbidden)
		case r.URL.Path == "/releases/latest":
			io.WriteString(w, `{"tag_name":"v0.10.0","html_url":"https://example.com/new","assets":[{"name":"seer-lg.ipk","browser_download_url":"https://example.com/lg"},{"name":"seer-0.10.0.apk","browser_download_url":"https://example.com/apk"}]}`)
		case r.URL.Path == "/compare/aaaaaaa...v0.10.0":
			io.WriteString(w, `{"status":"ahead","ahead_by":2}`)
		case r.URL.Path == "/compare/bbbbbbb...v0.10.0":
			io.WriteString(w, `{"status":"behind","ahead_by":0,"behind_by":3}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	s := &Service{Log: slog.New(slog.DiscardHandler)}
	for current, server := range map[string]bool{
		"0.9.1": true, "0.10.0": false, "0.11.0": false, "1.0.0": false,
		"sha-aaaaaaa": true, "sha-bbbbbbb": false, "dev": false,
	} {
		if err := s.checkUpdate(t.Context(), gh.URL, current); err != nil {
			t.Fatal(current, err)
		}
		u := s.Update()
		if u.Version != "0.10.0" || u.URL != "https://example.com/new" || u.APK != "https://example.com/apk" || u.Server != server {
			t.Errorf("%s: %+v", current, u)
		}
	}
	// What was found stays while GitHub is away.
	down = true
	if err := s.checkUpdate(t.Context(), gh.URL, "0.9.1"); err == nil || s.Update().Version != "0.10.0" {
		t.Errorf("GitHub away: %v, %+v", err, s.Update())
	}
}
