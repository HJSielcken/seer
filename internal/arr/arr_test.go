package arr

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func serve(t *testing.T, routes map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s: only reading is allowed", r.Method, r.URL)
		}
		if r.Header.Get("X-Api-Key") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, ok := routes[strings.TrimPrefix(r.URL.Path, "/api/v3/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return New("Sonarr", srv.URL+"/", " key ")
}

func TestProfileResolutions(t *testing.T) {
	// Shaped like Sonarr's own: worst first, WEB qualities grouped.
	const web = `{"name":"WEB %[1]s","allowed":%[2]t,"items":[
		{"quality":{"name":"WEBRip-%[1]s","resolution":%[3]d},"allowed":%[2]t},
		{"quality":{"name":"WEBDL-%[1]s","resolution":%[3]d},"allowed":%[2]t}]}`
	profile := func(sd, hd, fhd, uhd bool) Profile {
		var p Profile
		body := fmt.Sprintf(`{"id":1,"items":[{"quality":{"name":"SDTV","resolution":480},"allowed":%t},`, sd) +
			fmt.Sprintf(web, "720p", hd, 720) + "," + fmt.Sprintf(web, "1080p", fhd, 1080) + "," + fmt.Sprintf(web, "2160p", uhd, 2160) + `]}`
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, c := range []struct {
		p    Profile
		want []string
	}{
		{profile(false, false, true, false), []string{"1080p"}},
		{profile(false, false, false, true), []string{"2160p"}},
		{profile(false, true, true, false), []string{"1080p", "720p"}},
		{profile(true, true, true, true), []string{"2160p", "1080p", "720p", "480p"}},
	} {
		if got := c.p.Resolutions(); !slices.Equal(got, c.want) {
			t.Errorf("got %v, want %v", got, c.want)
		}
	}
}

func TestBlocklistFindsHashInHistory(t *testing.T) {
	a, b, c := strings.Repeat("A", 40), strings.Repeat("B", 40), strings.Repeat("C", 40)
	cl := serve(t, map[string]string{
		"blocklist": `{"totalRecords":5,"records":[
			{"seriesId":1,"sourceTitle":"Show.S01.1080p","protocol":"torrent","message":"stalled"},
			{"seriesId":1,"sourceTitle":"Show.S01.1080p","protocol":"torrent"},
			{"seriesId":1,"sourceTitle":"Show.S02.1080p","protocol":"torrent"},
			{"seriesId":2,"sourceTitle":"Two.Uploads.S01","protocol":"torrent"},
			{"seriesId":2,"sourceTitle":"Usenet.S01","protocol":"usenet"}]}`,
		"history": `{"totalRecords":4,"records":[
			{"seriesId":1,"sourceTitle":"Show.S01.1080p","downloadId":"` + a + `"},
			{"seriesId":1,"sourceTitle":"Show.S01.1080p","downloadId":"` + a + `"},
			{"seriesId":2,"sourceTitle":"Two.Uploads.S01","downloadId":"` + b + `"},
			{"seriesId":2,"sourceTitle":"Two.Uploads.S01","downloadId":"` + c + `"}]}`,
	})
	got, err := cl.Blocklist(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Blocked{{1, "Show.S01.1080p", strings.ToLower(a), "stalled"}, {1, "Show.S02.1080p", "", ""}, {2, "Two.Uploads.S01", "", ""}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestRecordsReadsEveryPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"totalRecords":3,"records":[{"seriesId":%s}]}`, r.URL.Query().Get("page"))
	}))
	defer srv.Close()
	got, err := New("Sonarr", srv.URL, "key").records(context.Background(), "history", map[string][]string{})
	if err != nil || len(got) != 3 || got[2].SeriesID != 3 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestCheckExplainsWhatIsWrong(t *testing.T) {
	ctx := context.Background()
	cl := serve(t, map[string]string{"system/status": `{"appName":"Radarr","version":"5.1"}`})
	if _, err := cl.Check(ctx); err == nil || !strings.Contains(err.Error(), "Radarr answers") {
		t.Errorf("wrong app: %v", err)
	}
	cl.APIKey = "nope"
	if _, err := cl.Check(ctx); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Errorf("wrong key: %v", err)
	}
	// The key must not travel along with a redirect.
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed the redirect") }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer srv.Close()
	if _, err := New("Sonarr", srv.URL, "key").Check(ctx); err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Errorf("redirect: %v", err)
	}
}
