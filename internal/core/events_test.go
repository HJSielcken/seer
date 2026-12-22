package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
)

func TestSeerLink(t *testing.T) {
	for base, want := range map[string]string{
		"":                           "",
		"https://seer.example.com":   "https://seer.example.com/#/media/1",
		" https://example.com/seer/": "https://example.com/seer/#/media/1",
		"seer.example.com":           "https://seer.example.com/#/media/1",
		"http://192.168.1.2:8484":    "http://192.168.1.2:8484/#/media/1",
		"javascript://x":             "",
		"https://":                   "",
	} {
		if got := SeerLink(base, "media/1"); got != want {
			t.Errorf("SeerLink(%q) = %q, want %q", base, got, want)
		}
	}
}

func TestWebhookLink(t *testing.T) {
	const link = "https://seer.example.com/#/media/1"
	for _, format := range []string{"json", "discord", "ntfy", "gotify"} {
		var got string
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			got = string(b) + r.Header.Get("Click")
		}))
		err := SendWebhook(context.Background(), config.Webhook{URL: srv.URL, Format: format},
			store.Event{Kind: EventImported, Title: "Dune (2021)"}, "", link)
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, link) {
			t.Errorf("%s lacks the link: %s", format, got)
		}
	}
}
