package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
)

func TestRedact(t *testing.T) {
	r := newRedactor([]string{"tmdbkey123", `p&ss "word"`, "abc", ""})
	for in, want := range map[string]string{
		`get "https://api/3?api_key=tmdbkey123&x=1"`:            `get "https://api/3?api_key=[hidden]&x=1"`,
		`logging in with p&ss "word" failed`:                    `logging in with [hidden] failed`,
		`post pass=p%26ss+%22word%22`:                           `post pass=[hidden]`,
		`the abc is wrong, abcdef is not`:                       `the [hidden] is wrong, abcdef is not`,
		`https://site/dl?id=5&passkey=0123456789abcdef&t=1`:     `https://site/dl?id=5&passkey=[hidden]&t=1`,
		`https://u:pw@host/x`:                                   `https://[hidden]@host/x`,
		"Cookie: bb_session=1-2; cf_clearance=x\nnext":          "Cookie: [hidden]\nnext",
		`set cf_clearance=abc.def-1;`:                           `set cf_clearance=[hidden];`,
		`Authorization: Bearer eyJhbGciOiJIUzI1NiJ9`:            `Authorization: [hidden]`,
		`MediaBrowser Token="deadbeefdeadbeef"`:                 `MediaBrowser Token="[hidden]"`,
		`magnet:?xt=urn:btih:123&tr=https://t/ann?passkey=1 ok`: `magnet:[hidden] ok`,
		`Alien.1979.1080p.BluRay.x264-GROUP seeders=4 took=3s`:  `Alien.1979.1080p.BluRay.x264-GROUP seeders=4 took=3s`,
		`/media/Movies/The Secret (2006)/The Secret (2006).mkv`: `/media/Movies/The Secret (2006)/The Secret (2006).mkv`,
		`https://www.themoviedb.org/movie/550`:                  `https://www.themoviedb.org/movie/550`,
	} {
		if got := r.text(in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
	// It stays JSON, also with quotes in what is hidden.
	text, err := r.json(map[string]any{"a": `x p&ss "word" y`, "tmdbkey123": []string{"Token=\"zzz\"", "a <b>"}, "n": 3})
	var back map[string]any
	if err != nil || json.Unmarshal([]byte(text), &back) != nil {
		t.Fatalf("not JSON: %s %v", text, err)
	}
	if strings.Contains(text, "word") || strings.Contains(text, "tmdbkey") || strings.Contains(text, "zzz") || back["a"] != "x [hidden] y" || !strings.Contains(text, "a <b>") {
		t.Error(text)
	}
}

func TestMaskedSettings(t *testing.T) {
	st := config.Settings{}
	st.TMDB.APIKey, st.QBittorrent.Password = "tmdbkey", "hunter2"
	st.Indexers.Torznab = []config.Torznab{{Name: "p", URL: "http://prowlarr/1", APIKey: "torz"}}
	st.Notify.Webhooks = []config.Webhook{{URL: "https://discord.com/api/webhooks/1/verysecret", Token: "tok"}}
	v, err := maskedSettings(st)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	for _, secret := range []string{"tmdbkey", "hunter2", "torz\"", "verysecret", `"tok"`} {
		if strings.Contains(string(b), secret) {
			t.Errorf("%s is in %s", secret, b)
		}
	}
	if !strings.Contains(string(b), `"url":"discord.com"`) || !strings.Contains(string(b), `"apiKey":"[set]"`) || !strings.Contains(string(b), "http://prowlarr/1") {
		t.Error(string(b))
	}
}

func TestRedirectAllowed(t *testing.T) {
	for u, want := range map[string]bool{
		"https://claude.ai/api/mcp/auth_callback": true, "https://claude.com/api/mcp/auth_callback": true,
		"http://localhost:4312/callback": true, "http://127.0.0.1/callback": true, "http://[::1]:9/cb": true,
		"http://claude.ai/x": false, "https://claude.ai.evil.example/x": false, "https://evil.example/claude.ai": false, "https://claude.ai@evil.example/": false,
		"https://claude.ai:8443/x": false, "javascript:alert(1)": false, "http://localhost.evil.example/": false, "": false, "https://claude.ai/x#frag": false,
	} {
		if redirectAllowed(u) != want {
			t.Errorf("%s: %v", u, !want)
		}
	}
	if !sameRedirect("http://localhost/cb", "http://localhost:5555/cb") || sameRedirect("http://localhost/cb", "http://localhost:5555/other") || sameRedirect("https://claude.ai/a", "https://claude.ai/b") {
		t.Error("sameRedirect")
	}
}

// Every component is there, and is for tools that exist.
func TestComponents(t *testing.T) {
	names := map[string]bool{}
	for _, c := range components {
		names[c.name] = true
		if page := componentPage(c.name, c.title); !strings.Contains(page, "start(show)") || !strings.Contains(page, "ui/initialize") {
			t.Errorf("%s is not complete", c.name)
		}
	}
	for tool, c := range componentOf {
		if !names[c] {
			t.Errorf("%s has no page %s", tool, c)
		}
	}
}
