package play

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/cast"
	"github.com/HJSielcken/seer/internal/cast/fakecast"
	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
)

const secret = "the-api-key"

// fakeJellyfin has a movie and a series of three episodes, all H.264 with
// E-AC-3 in an MKV.
type fakeJellyfin struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string // what changes something, and what was asked of the video
	lost  bool     // it forgot the series
	seen  string   // when the first episode was watched
	mp4   bool     // its files are MP4, which every TV plays
}

func (f *fakeJellyfin) forget() { f.mu.Lock(); f.lost = true; f.mu.Unlock() }

func (f *fakeJellyfin) add(format string, a ...any) {
	f.mu.Lock()
	f.calls = append(f.calls, fmt.Sprintf(format, a...))
	f.mu.Unlock()
}

func (f *fakeJellyfin) has(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.calls, func(c string) bool { return strings.Contains(c, call) })
}

func newJellyfin(t *testing.T) *fakeJellyfin {
	f := &fakeJellyfin{seen: "2026-12-01T20:00:00Z"}
	episode := func(n int, more string) string {
		return fmt.Sprintf(`{"Id":"e%d","Name":"file name %d","Type":"Episode","Path":"/media/e%d.mkv","SeriesId":"show","SeasonId":"s1","ParentIndexNumber":1,"IndexNumber":%d,"RunTimeTicks":600000000,"UserData":{%s}}`, n, n, n, n, more)
	}
	watched := `"Played":true,"LastPlayedDate":"2026-12-01T20:00:00Z"`
	mux := http.NewServeMux()
	mux.HandleFunc("GET /Items", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		lost := f.lost
		f.mu.Unlock()
		if lost && r.URL.Query().Get("ParentId") == "show" {
			http.Error(w, "", http.StatusBadRequest) // as Jellyfin does
			return
		}
		if lost && r.URL.Query().Get("Ids") == "show" {
			fmt.Fprint(w, `{"Items":[],"TotalRecordCount":0}`)
			return
		}
		if r.URL.Query().Get("Filters") == "IsFavorite" {
			if r.URL.Query().Get("userId") != "kid" {
				fmt.Fprint(w, `{"Items":[],"TotalRecordCount":0}`)
				return
			}
			// The series has another id than seer knows, and one isn't in seer.
			fmt.Fprint(w, `{"Items":[{"Id":"film","Type":"Movie"},{"Id":"new","Type":"Series","ProviderIds":{"Tmdb":"2"}},{"Id":"x","Type":"Movie","ProviderIds":{"Tmdb":"2"}}],"TotalRecordCount":3}`)
			return
		}
		if r.URL.Query().Get("Filters") == "IsPlayed" {
			f.mu.Lock()
			defer f.mu.Unlock()
			fmt.Fprintf(w, `{"Items":[%s]}`, episode(1, `"Played":true,"LastPlayedDate":"`+f.seen+`"`))
			return
		}
		if r.URL.Query().Get("ParentId") == "show" {
			fmt.Fprintf(w, `{"Items":[%s,%s,%s],"TotalRecordCount":3}`, episode(1, watched), episode(2, ""), episode(3, ""))
			return
		}
		fmt.Fprint(w, `{"Items":[{"Id":"film","Type":"Movie","RunTimeTicks":60000000000,"UserData":{"PlaybackPositionTicks":12000000000,"LastPlayedDate":"2026-12-02T20:00:00Z"}}],"TotalRecordCount":1}`)
	})
	mux.HandleFunc("GET /UserItems/Resume", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Items":[{"Id":"film","Type":"Movie","RunTimeTicks":60000000000,"UserData":{"PlaybackPositionTicks":12000000000,"LastPlayedDate":"2026-12-02T20:00:00Z"}},{"Id":"other","Type":"Movie"}]}`)
	})
	mux.HandleFunc("GET /Shows/NextUp", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"Items":[%s]}`, episode(2, ""))
	})
	mux.HandleFunc("POST /Items/{id}/PlaybackInfo", func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			UserID  string `json:"UserId"`
			Audio   *int   `json:"AudioStreamIndex"`
			Source  string `json:"MediaSourceId"`
			Profile struct {
				Transcoding []struct{ AudioCodec string } `json:"TranscodingProfiles"`
				Direct      []struct{ Container string }  `json:"DirectPlayProfiles"`
			} `json:"DeviceProfile"`
		}
		_ = json.NewDecoder(r.Body).Decode(&ask)
		if ask.UserID == "blocked" {
			http.Error(w, "", http.StatusNotFound)
			return
		}
		audio := 1
		if ask.Audio != nil && ask.Source == "src" { // as Jellyfin does: without the file it ignores the track
			audio = *ask.Audio
		}
		id, length := r.PathValue("id"), 60*jellyfin.Ticks
		if id == "film" {
			length *= 100
		}
		kind, direct, why := "mkv", false, "ContainerNotSupported,AudioCodecNotSupported"
		if f.mp4 {
			kind, direct, why = "mp4", strings.Contains(ask.Profile.Direct[0].Container, "mp4"), "ContainerNotSupported"
			if audio != 1 { // only the first track plays from the whole file
				direct, why = false, "SecondaryAudioNotSupported"
			}
		}
		fmt.Fprintf(w, `{"PlaySessionId":"ps","MediaSources":[{"Id":"src","Path":"/media/film.mkv","Container":"%s","SupportsDirectPlay":%t,"Bitrate":5000000,"RunTimeTicks":%d,"DefaultAudioStreamIndex":1,
			"TranscodingUrl":"/videos/%s/master.m3u8?AudioCodec=%s&AudioStreamIndex=%d&SegmentContainer=mp4&ApiKey=%s&TranscodeReasons=%s",
			"MediaStreams":[
				{"Index":0,"Type":"Video","Codec":"h264","Width":1920,"Height":800,"VideoRangeType":"SDR","RealFrameRate":23.976024,"BitRate":4000000},
				{"Index":1,"Type":"Audio","Codec":"eac3","Language":"eng","Channels":6,"DisplayTitle":"English - Dolby Digital+ - 5.1 - Default"},
				{"Index":2,"Type":"Audio","Codec":"eac3","Language":"fre","Channels":6,"DisplayTitle":"French"},
				{"Index":3,"Type":"Subtitle","Codec":"subrip","Language":"eng","DisplayTitle":"English - SUBRIP","IsTextSubtitleStream":true},
				{"Index":4,"Type":"Subtitle","Codec":"pgssub","Language":"dut","DisplayTitle":"Dutch - PGSSUB"}]}]}`, kind, direct, length, id, ask.Profile.Transcoding[0].AudioCodec, audio, secret, why)
	})
	mux.HandleFunc("GET /Videos/{id}/stream.mp4", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader("the whole file"))
	})
	mux.HandleFunc("GET /videos/{id}/master.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-MEDIA:TYPE=SUBTITLES,URI=\"subs.m3u8?ApiKey=%s\"\n#EXT-X-STREAM-INF:CODECS=\"avc1,%s\"\nmain.m3u8?x=1&ApiKey=%s\n#EXT-X-STREAM-INF:CODECS=\"sdr\"\nother.m3u8?ApiKey=%s\n", secret, r.URL.Query().Get("AudioCodec"), secret, secret)
	})
	mux.HandleFunc("GET /videos/{id}/main.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-MAP:URI=\"hls1/main/-1.mp4?ApiKey=%s\"\n#EXTINF:6,\nhls1/main/0.mp4?ApiKey=%s\n#EXTINF:6,\nhls1/main/1.mp4?ApiKey=%s\n#EXT-X-ENDLIST\n", secret, secret, secret)
	})
	mux.HandleFunc("GET /videos/{id}/hls1/main/{piece}", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), secret) || r.URL.Query().Has("ApiKey") {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader("piece "+r.PathValue("piece")))
	})
	mux.HandleFunc("GET /Videos/{id}/src/Subtitles/3/0/Stream.vtt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "WEBVTT\n\n00:01.000 --> 00:02.000 line:90%\nHello\nthere\n")
	})
	mux.HandleFunc("GET /MediaSegments/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "e2" {
			http.Error(w, "", http.StatusNotFound)
			return
		}
		fmt.Fprint(w, `{"Items":[{"Type":"Outro","StartTicks":450000000,"EndTicks":590000000},{"Type":"Intro","StartTicks":50000000,"EndTicks":150000000}],"TotalRecordCount":2}`)
	})
	mux.HandleFunc("DELETE /Videos/ActiveEncodings", func(w http.ResponseWriter, r *http.Request) {
		f.add("stop %s", r.URL.Query().Get("deviceId"))
	})
	mux.HandleFunc("POST /UserItems/{id}/UserData", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ PlaybackPositionTicks int64 }
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.add("position %s %s %d", r.URL.Query().Get("userId"), r.PathValue("id"), b.PlaybackPositionTicks/jellyfin.Ticks)
	})
	mux.HandleFunc("/UserPlayedItems/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.add("%s played %s %s", r.Method, r.URL.Query().Get("userId"), r.PathValue("id"))
	})
	mux.HandleFunc("/UserFavoriteItems/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.add("%s favorite %s %s", r.Method, r.URL.Query().Get("userId"), r.PathValue("id"))
	})
	mux.HandleFunc("GET /Users", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"Id":"boss","Name":"boss","Policy":{"IsAdministrator":true}}]`)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

type lab struct {
	*Player
	jf          *fakeJellyfin
	film, shown int64
	settings    *config.Settings
	web         *httptest.Server
}

var kid = store.User{ID: "kid", Name: "kid", Permissions: []string{store.PermWatch, store.PermCast}}

// newLab makes a player. With st it goes on where another left off.
func newLab(t *testing.T, st *store.Store) *lab {
	t.Helper()
	ctx := context.Background()
	if st == nil {
		var err error
		if st, err = store.Open(":memory:"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
	}
	film := &store.Media{Type: "movie", TMDBID: 1, Title: "Film", HasFile: true}
	show := &store.Media{Type: "tv", TMDBID: 2, Title: "Show", BackdropPath: "/wide.jpg"}
	for _, m := range []*store.Media{film, show} {
		if err := st.UpsertMedia(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.SetMediaFile(ctx, film.ID, true, "film")
	_ = st.SetMediaFile(ctx, show.ID, true, "show")
	_ = st.UpsertEpisode(ctx, &store.Episode{MediaID: show.ID, Season: 1, Episode: 2, Title: "Second"})
	l := &lab{jf: newJellyfin(t), film: film.ID, shown: show.ID, settings: &config.Settings{}}
	l.settings.Play.Enabled, l.settings.Play.Cast = true, true
	jf := &jellyfin.Client{BaseURL: l.jf.URL, APIKey: secret, HTTP: http.DefaultClient}
	l.Player = New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), func() config.Settings { return *l.settings },
		func() *jellyfin.Client { return jf }, func(context.Context, *store.Media) {}, ":0")
	l.web = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/play/"), "/", 2)
		l.ServeTV(w, r, parts[0], parts[1])
	}))
	t.Cleanup(l.web.Close)
	l.Listen = l.web.Listener.Addr().String()
	l.settings.Notify.SeerURL = l.web.URL
	return l
}

func (l *lab) get(u store.User, id, part, ranges string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/", nil)
	if ranges != "" {
		r.Header.Set("Range", ranges)
	}
	w := httptest.NewRecorder()
	l.Serve(w, r, u, id, part)
	return w
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("waited too long: %s", what)
}

func TestWhereYouAre(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	i, err := l.Info(ctx, kid, l.film)
	if err != nil || i.Next == nil || i.Next.Position != 1200 || !i.Own {
		t.Fatalf("film = %+v %v", i, err)
	}
	i, err = l.Info(ctx, kid, l.shown)
	if err != nil || len(i.Items) != 3 || !i.Items[0].Played || i.Next.Episode != 2 {
		t.Fatalf("show = %+v %v", i, err)
	}
	// The local account has nowhere to remember it.
	if i, err = l.Info(ctx, store.User{ID: "local"}, l.film); err != nil || i.Own || i.Next.Position != 0 {
		t.Fatalf("local = %+v %v", i, err)
	}
	list, err := l.Continue(ctx, kid)
	if err != nil || len(list) != 2 || list[0].MediaID != l.film || list[0].Position != 1200 || list[1].Line != "S01E02 Second" {
		t.Fatalf("continue = %+v %v", list, err)
	}
	// A series watched later than the movie goes before it.
	l.jf.mu.Lock()
	l.jf.seen = "2026-12-03T20:00:00Z"
	l.jf.mu.Unlock()
	if list, err = l.Continue(ctx, kid); err != nil || len(list) != 2 || list[0].Line != "S01E02 Second" || list[0].Position != 0 || list[1].MediaID != l.film {
		t.Fatalf("continue, series last = %+v %v", list, err)
	}
	one, two := 1, 2
	for _, x := range []struct {
		m    Mark
		call string
	}{
		{Mark{MediaID: l.shown, Watched: true}, "POST played kid show"},
		{Mark{MediaID: l.shown, Season: &one, Watched: true}, "POST played kid s1"},
		{Mark{MediaID: l.shown, Season: &one, Episode: &two}, "DELETE played kid e2"},
		{Mark{MediaID: l.film, Watched: true}, "POST played kid film"},
	} {
		if err := l.SetWatched(ctx, kid, x.m); err != nil || !l.jf.has(x.call) {
			t.Errorf("%s: %v %v", x.call, err, l.jf.calls)
		}
	}
	if err := l.SetWatched(ctx, store.User{ID: "local"}, Mark{MediaID: l.film}); !errors.Is(err, ErrNotOwn) {
		t.Errorf("local mark = %v", err)
	}
	if err := l.SetWatched(ctx, kid, Mark{MediaID: l.shown, Season: &two}); !errors.Is(err, ErrNoFile) {
		t.Errorf("no such season = %v", err)
	}
}

func TestFavorites(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	l.settings.Play.Enabled = false // it has nothing to do with playing in seer
	local := store.User{ID: "local"}
	f, err := l.Favorites(ctx, kid)
	slices.Sort(f.MediaIDs)
	if err != nil || !f.Own || !slices.Equal(f.MediaIDs, []int64{l.film, l.shown}) {
		t.Fatalf("favorites = %+v %v", f, err)
	}
	if f, err = l.Favorites(ctx, store.User{ID: "other"}); err != nil || !f.Own || len(f.MediaIDs) != 0 {
		t.Errorf("of somebody else = %+v %v", f, err)
	}
	if f, err = l.Favorites(ctx, local); err != nil || f.Own {
		t.Errorf("local = %+v %v", f, err)
	}
	if err := l.SetFavorite(ctx, kid, l.film, true); err != nil || !l.jf.has("POST favorite kid film") {
		t.Errorf("add: %v %v", err, l.jf.calls)
	}
	if err := l.SetFavorite(ctx, kid, l.shown, false); err != nil || !l.jf.has("DELETE favorite kid show") {
		t.Errorf("remove: %v %v", err, l.jf.calls)
	}
	if err := l.SetFavorite(ctx, local, l.film, true); !errors.Is(err, ErrNoFavorites) {
		t.Errorf("local add = %v", err)
	}
}

func TestPlayInBrowser(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	french, zero := "fre", 0.0
	p, err := l.Start(ctx, kid, Request{MediaID: l.shown, Season: 1, Episode: 2, AudioLang: &french, Position: &zero, Device: Device{Name: " Firefox\n on  Linux ", Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac"}}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Audio != 2 || p.Converts != "sound" || p.Next.Episode != 3 || p.Subtitle != -1 || p.Resolution != "1080p" || p.Line != "S01E02 Second" {
		t.Errorf("playback = %+v", p)
	}
	if got := p.Subtitles[0]; got.Name != "English" || got.URL != "/api/play/"+p.ID+"/subtitles/3.vtt" || !p.Subtitles[1].Image {
		t.Errorf("subtitles = %+v", p.Subtitles)
	}
	want := Details{File: Format{"MKV", "H.264, 1920 × 800, SDR, 23.976 fps", "Dolby Digital Plus, 5.1", 5000000}, Reasons: []Reason{
		{"ContainerNotSupported", "Firefox on Linux doesn't play MKV files"}, {"AudioCodecNotSupported", "Firefox on Linux can't play this kind of sound"}}}
	if p.Details.File != want.File || !slices.Equal(p.Details.Reasons, want.Reasons) || p.Details.Sent.Audio != "AAC, 5.1" || p.Details.Sent.Video != want.File.Video {
		t.Errorf("details = %+v", p.Details)
	}

	master := l.get(kid, p.ID, "master.m3u8", "").Body.String()
	list := l.get(kid, p.ID, "v0.m3u8", "").Body.String()
	all, _ := json.Marshal(p)
	if text := master + list + string(all); strings.Contains(text, secret) || strings.Contains(text, "ApiKey") || strings.Contains(text, "other") || strings.Contains(text, "URI=\"subs") {
		t.Errorf("leaks:\n%s", text)
	}
	if !strings.Contains(master, "\nv0.m3u8\n") || !strings.Contains(list, `URI="v0-init.mp4"`) || !strings.Contains(list, "\nv0-1.mp4\n") {
		t.Errorf("playlists:\n%s\n%s", master, list)
	}
	if w := l.get(kid, p.ID, "v0-1.mp4", "bytes=0-4"); w.Code != http.StatusPartialContent || w.Body.String() != "piece" {
		t.Errorf("piece = %d %q", w.Code, w.Body)
	}
	if w := l.get(kid, p.ID, "subtitles/3.vtt", ""); !strings.Contains(w.Body.String(), "00:00:01.000 --> 00:00:02.000\nHello\nthere") {
		t.Errorf("subtitle = %q", w.Body)
	}
	for _, part := range []string{"v1.m3u8", "v0-99.mp4", "x", "../../Users", "subtitles/4.vtt"} {
		if w := l.get(kid, p.ID, part, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s = %d", part, w.Code)
		}
	}
	// Nobody else can follow the address, a TV neither.
	if w := l.get(store.User{ID: "other"}, p.ID, "master.m3u8", ""); w.Code == http.StatusOK {
		t.Error("somebody else can watch along")
	}
	if resp, _ := http.Get(l.web.URL + "/play/" + p.ID + "/master.m3u8"); resp.StatusCode != http.StatusNotFound {
		t.Error("the address of a browser works without signing in")
	}
	if _, err := l.Seen(ctx, store.User{ID: "other"}, p.ID, Report{}); !errors.Is(err, ErrNoPlay) {
		t.Errorf("somebody else = %v", err)
	}

	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 30}); err != nil || !l.jf.has("position kid e2 30") {
		t.Errorf("position not saved: %v %v", err, l.jf.calls)
	}
	at := 57.0
	if err := l.Stop(ctx, kid, p.ID, &at, false); err != nil || !l.jf.has("POST played kid e2") {
		t.Errorf("not marked as watched: %v %v", err, l.jf.calls)
	}
	until(t, "stop converting", func() bool { return l.jf.has("stop seer-" + p.ID[:16]) })
	if _, err := l.Seen(ctx, kid, p.ID, Report{}); !errors.Is(err, ErrNoPlay) {
		t.Errorf("after stopping = %v", err)
	}

	// Somebody who manages seer ends it.
	p, _ = l.Start(ctx, kid, Request{MediaID: l.film})
	if w := l.Watching(From{}); len(w) != 1 || w[0].User != "kid" || w[0].Position != 1200 {
		t.Errorf("watching = %+v", w)
	}
	if err := l.End(ctx, l.Watching(From{})[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Seen(ctx, kid, p.ID, Report{}); !errors.Is(err, ErrStopped) {
		t.Errorf("ended = %v", err)
	}
	if _, err := l.Start(ctx, store.User{ID: "blocked"}, Request{MediaID: l.film}); !errors.Is(err, jellyfin.ErrNotVisible) {
		t.Errorf("without access = %v", err)
	}
	l.settings.Play.Enabled = false
	if _, err := l.Start(ctx, kid, Request{MediaID: l.film}); !errors.Is(err, ErrOff) {
		t.Errorf("turned off = %v", err)
	}
}

func TestSubtitleDelay(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	start := func(u store.User, episode int) Playback {
		t.Helper()
		p, err := l.Start(ctx, u, Request{MediaID: l.shown, Season: 1, Episode: episode})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := start(kid, 2)
	if err := l.SetDelay(ctx, kid, p.ID, Delay{3, -1.32}); err != nil {
		t.Fatal(err)
	}
	if err := l.SetDelay(ctx, kid, p.ID, Delay{p.Subtitles[1].Index, 1}); err == nil {
		t.Error("a subtitle of pictures can't have a delay")
	}
	if err := l.SetDelay(ctx, store.User{ID: "local"}, p.ID, Delay{3, 1}); !errors.Is(err, ErrNoPlay) {
		t.Errorf("somebody else's = %v", err)
	}
	// The next time this file has it still, another file doesn't.
	if d := start(kid, 2).Subtitles[0].Delay; d != -1.3 {
		t.Errorf("kept %v", d)
	}
	if d := start(kid, 3).Subtitles[0].Delay; d != 0 {
		t.Errorf("another episode has %v", d)
	}
	if err := l.SetDelay(ctx, kid, p.ID, Delay{3, 0}); err != nil {
		t.Fatal(err)
	}
	if d := start(kid, 2).Subtitles[0].Delay; d != 0 {
		t.Errorf("back to normal is %v", d)
	}
}

// A TV gets every tenth of a second around the delay there is, and nothing past the most.
func TestDelaysForTheTV(t *testing.T) {
	for delay, want := range map[float64]int{0: 2 * delaySteps, 59.9: delaySteps + 1} {
		s := &session{Playback: Playback{Subtitle: 3, Subtitles: []Track{{Index: 3, Delay: delay}}}}
		got, seen := 0, map[int]bool{}
		for _, track := range tvTracks(s, usualStyle) {
			if seen[track.ID] || track.ID < 100 || track.ID > 199 {
				t.Errorf("track %d is there twice, or is of another subtitle", track.ID)
			}
			seen[track.ID] = true
			if track.ID < 152 {
				continue
			}
			got++
			d := cleanDelay(delay + float64(track.ID-152-delaySteps)/delaysASecond)
			if !strings.HasSuffix(track.URL, fmt.Sprintf("&delay=%g", d)) || len(fmt.Sprintf("%g", d)) > 5 {
				t.Errorf("track %d is %s, not %v later", track.ID, track.URL, d)
			}
		}
		if got != want {
			t.Errorf("%d delays around %v, not %d", got, delay, want)
		}
	}
}

func TestDelayedText(t *testing.T) {
	cues := readVTT("WEBVTT\n\n00:01.000 --> 00:02.000 line:90%\nOne\n\n1:00:00.500 --> 1:00:03.000\nTwo")
	for delay, want := range map[float64]string{
		0:    "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nOne\n\n01:00:00.500 --> 01:00:03.000\nTwo\n",
		.25:  "WEBVTT\n\n00:00:01.250 --> 00:00:02.250\nOne\n\n01:00:00.750 --> 01:00:03.250\nTwo\n",
		-1.5: "WEBVTT\n\n00:00:00.000 --> 00:00:00.500\nOne\n\n00:59:59.000 --> 01:00:01.500\nTwo\n",
		-2:   "WEBVTT\n\n00:59:58.500 --> 01:00:01.000\nTwo\n",
	} {
		if got := writeVTT(delayed(cues, delay), func(int) string { return "" }); got != want {
			t.Errorf("%v seconds:\n%s", delay, got)
		}
	}
}

// newTV starts a fake TV and lets the player find it.
func (l *lab) newTV(t *testing.T) (*fakecast.TV, string) {
	t.Helper()
	tv, err := fakecast.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tv.Close)
	l.settings.Play.Chromecasts = []string{tv.Address()}
	l.run(t)
	until(t, "find the TV", func() bool { return len(l.TVs().Devices) == 1 })
	return tv, l.TVs().Devices[0].ID
}

func (l *lab) run(t *testing.T) context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go l.Run(ctx)
	return cancel
}

func (l *lab) cast() Cast {
	if c := l.TVs().Casts; len(c) > 0 {
		return c[0]
	}
	return Cast{}
}

// With an amplifier behind it a TV says yes and keeps its volume.
func TestVolumeThatStays(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	tv, id := l.newTV(t)
	if err := l.Cast(ctx, kid, id, Request{MediaID: l.film}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	set := func(level float64) {
		t.Helper()
		if err := l.Control(ctx, id, "volume", Control{Volume: &level}); err != nil {
			t.Fatal(err)
		}
	}
	if set(.6); l.cast().Fixed || l.cast().Volume != .6 {
		t.Errorf("a volume that changes: %+v", l.cast())
	}
	tv.KeepVolume(true)
	if set(.62); l.cast().Fixed {
		t.Error("too small a step to tell")
	}
	if set(.9); !l.cast().Fixed || l.cast().Volume != .6 {
		t.Errorf("a volume that stays: %+v", l.cast())
	}
	// It moved after all, as with the TV's own remote.
	tv.KeepVolume(false)
	if set(.3); l.cast().Fixed {
		t.Error("still fixed")
	}
}

func TestPlayOnTV(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	tv, id := l.newTV(t)
	english := "eng"
	if err := l.Cast(ctx, kid, id, Request{MediaID: l.shown, Season: 1, Episode: 2, SubtitleLang: &english}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	c := l.cast()
	if c.User != "kid" || c.Playback.Line != "S01E02 Second" || c.Playback.Subtitle != 3 {
		t.Errorf("cast = %+v %+v", c, c.Playback)
	}
	do := func(action string, v Control) {
		t.Helper()
		if err := l.Control(ctx, id, action, v); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	do("pause", Control{})
	until(t, "paused", func() bool { return l.cast().State == "paused" })
	at, loud := 30.0, .6
	do("seek", Control{Position: &at})
	do("volume", Control{Volume: &loud})
	until(t, "seek and volume", func() bool { c := l.cast(); return c.Position == 30 && c.Volume == .6 })
	do("play", Control{})

	// Moving the subtitles doesn't load the video again.
	do("style", Control{Style: &Style{Size: 150, Position: 20}})
	until(t, "subtitles moved", func() bool { return len(tv.Edits()) > 0 })
	if n := len(tv.Loads()); n != 1 {
		t.Errorf("%d loads for moving the subtitles", n)
	}
	if s := l.Style(ctx, "kid"); s.Size != 150 || s.Position != 20 {
		t.Errorf("style not kept: %+v", s)
	}

	// Nor does another look. An older app only sends the size and place, which leaves it.
	edits := len(tv.Edits())
	do("style", Control{Style: &Style{Size: 150, Position: 20, Look: Look{Font: "serif", Colour: "yellow", Outline: "none", Background: "half"}}})
	until(t, "another look", func() bool { return len(tv.Edits()) > edits })
	do("style", Control{Style: &Style{Size: 150, Position: 22}})
	until(t, "subtitles moved again", func() bool { return len(tv.Edits()) > edits+1 })
	look := tv.Edits()[edits+1]["textTrackStyle"].(map[string]any)
	if look["fontGenericFamily"] != "SERIF" || look["foregroundColor"] != "#FFE24AFF" || look["edgeType"] != "DROP_SHADOW" || look["backgroundColor"] != "#00000099" || len(tv.Loads()) != 1 {
		t.Errorf("the TV draws %v, %d loads", look, len(tv.Loads()))
	}
	if s := l.Style(ctx, "kid"); s.Look != (Look{"serif", "yellow", "none", "soft", "half"}) {
		t.Errorf("look not kept: %+v", s)
	}

	// Nor does a delay, within what the TV has: it goes on with another file.
	do("style", Control{Style: &usualStyle})
	three, later := 3, .8
	edits = len(tv.Edits())
	do("delay", Control{Subtitle: &three, Delay: &later})
	until(t, "subtitles later", func() bool { return len(tv.Edits()) > edits })
	list := tv.Edits()
	if ids, _ := list[len(list)-1]["activeTrackIds"].([]any); len(ids) != 1 || ids[0] != 183.0 || len(tv.Loads()) != 1 {
		t.Errorf("a delay turns on %v, %d loads", ids, len(tv.Loads()))
	}
	if d := l.cast().Playback.Subtitles[0].Delay; d != .8 {
		t.Errorf("delay on the TV = %v", d)
	}
	much := 20.0
	do("delay", Control{Subtitle: &three, Delay: &much})
	until(t, "a load for a long delay", func() bool { return len(tv.Loads()) == 2 && l.cast().State == "playing" })

	// The end of an episode starts the next one.
	tv.End("FINISHED")
	until(t, "next episode", func() bool {
		c := l.cast()
		return c.Playback != nil && c.Playback.Episode == 3 && c.State == "playing"
	})
	if !l.jf.has("POST played kid e2") {
		t.Errorf("not marked as watched: %v", l.jf.calls)
	}
	do("stop", Control{})
	until(t, "stopped", func() bool { return len(l.TVs().Casts) == 0 && !tv.Running() })
}

func TestTVRefusesDolby(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	tv, id := l.newTV(t)
	tv.Refuses = func(playlist string) bool { return strings.Contains(playlist, "ac3") }
	if err := l.Cast(ctx, kid, id, Request{MediaID: l.film}); err != nil {
		t.Fatal(err)
	}
	until(t, "a simpler version", func() bool { return l.cast().State == "playing" })
	if r := l.cast().Playback.Details.Reasons; len(tv.Loads()) != 2 || r[0].Code != "TVRefused" {
		t.Errorf("loads %d, reasons %+v", len(tv.Loads()), r)
	}
}

// A TV may take long to open a file, so it gets pieces, and the file when it
// doesn't play those.
func TestTVGetsPieces(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		model, part, reason string
		refuses             bool
		loads               int
	}{
		{"", "/master.m3u8", startsFaster, false, 1},
		{"OLED55B56LA", "/video.mp4", "", true, 2},
		{"Chromecast Ultra", "/video.mp4", "", false, 1},
	} {
		l, ctx := newLab(t, nil), context.Background()
		l.jf.mp4 = true
		tv, id := l.newTV(t)
		tv.Refuses = func(string) bool { return x.refuses }
		c := l.newCasting(cast.Device{ID: id, Name: "TV", Model: x.model}.At("127.0.0.1", portOf(t, tv.Address())), kid, Request{MediaID: l.film})
		if err := c.connect(ctx); err != nil {
			t.Fatal(err)
		}
		c.load(ctx, true)
		s := c.current()
		if len(tv.Loads()) != x.loads || !strings.HasSuffix(tv.Content(), x.part) || c.state().State != "playing" {
			t.Errorf("%q: %d loads, the last of %s, %+v", x.model, len(tv.Loads()), tv.Content(), c.state())
		}
		if r := s.Details.Reasons; x.reason == "" && len(r) > 0 || x.reason != "" && (len(r) != 1 || r[0].Code != x.reason) {
			t.Errorf("%q: reasons %+v", x.model, r)
		}
		if err := c.stop(ctx); err != nil {
			t.Error(err)
		}
	}
	if w := nextWay(sendBest, &session{}); w != sendStereo {
		t.Errorf("after the file comes %d", w)
	}
}

// The log tells what a TV asked for first and how long that took, not every
// piece of a whole film.
func TestLogsWhatTVAsksFor(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	l := newLab(t, nil)
	l.Log = slog.New(slog.NewTextHandler(&out, nil))
	l.sessions["x"] = &session{Playback: Playback{ID: "x"}, TV: "TV"}
	for range logAsked + 5 {
		w := httptest.NewRecorder()
		l.ServeTV(w, httptest.NewRequest("GET", "/", nil), "x", "nothing")
	}
	if n := strings.Count(out.String(), "the TV asked for"); n != logAsked || !strings.Contains(out.String(), "part=nothing") {
		t.Errorf("%d lines: %s", n, out.String())
	}
	if f := (&fetching{}); f.slow(time.Now()) || !f.slow(time.Now().Add(-slowPart)) {
		t.Error("only a part that takes long is slow")
	}
}

// The sound somebody picks is what they hear, also when their screen could play
// the file as it is.
func TestPicksSound(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	l.jf.mp4 = true
	device := Device{Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac", "eac3"}}
	for _, x := range []struct {
		pick, plays int
		direct      bool
	}{{1, 1, true}, {2, 2, false}, {9, 1, true}} {
		p, err := l.Start(ctx, kid, Request{MediaID: l.film, Audio: &x.pick, Device: device})
		if err != nil {
			t.Fatal(err)
		}
		if p.Audio != x.plays || p.Direct != x.direct {
			t.Errorf("picked %d: plays %d, direct %v", x.pick, p.Audio, p.Direct)
		}
		if s, _ := l.find(kid, p.ID); !x.direct && !strings.Contains(s.Upstream, fmt.Sprintf("AudioStreamIndex=%d&", x.plays)) {
			t.Errorf("picked %d: asks Jellyfin for %s", x.pick, s.Upstream)
		}
	}
}

// A page on a TV tells why its video stopped, for the log.
func TestLogsWhatHappens(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	l, ctx := newLab(t, nil), context.Background()
	l.Log = slog.New(slog.NewTextHandler(&out, nil))
	pb, err := l.Start(ctx, kid, Request{MediaID: l.film, Device: Device{Name: "LG TV", OpenLink: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Seen(ctx, kid, pb.ID, Report{Position: 5, Happened: "stands still\nat 0:05"}); err != nil {
		t.Fatal(err)
	}
	if pb, err = l.Start(ctx, kid, Request{MediaID: l.film, Device: Device{Name: "Chrome on Windows"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Seen(ctx, kid, pb.ID, Report{Position: 5, Happened: "no picture"}); err != nil {
		t.Fatal(err)
	}
	c := l.newCasting(cast.Device{Name: "Living room"}, kid, Request{})
	c.said(json.RawMessage(`{"type":"HAPPENED","what":"paused by the phone"}`))
	for _, want := range []string{"on=webos", `tv="LG TV"`, "stands still", "level=WARN", `on="Chrome on Windows"`, "no picture", `tv="Living room"`, "paused by the phone"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %s in %s", want, out.String())
		}
	}
}

func portOf(t *testing.T, address string) int {
	t.Helper()
	_, p, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(p)
	return n
}

func TestTVsOff(t *testing.T) {
	t.Parallel()
	l := newLab(t, nil)
	if l.TVs().Off {
		t.Error("TVs are off without a reason")
	}
	l.settings.Play.Cast = false
	if !l.TVs().Off {
		t.Error("TVs are offered while the settings don't allow them")
	}
}

func TestTVAfterRestart(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	tv, err := fakecast.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tv.Close)
	l.settings.Play.Chromecasts = []string{tv.Address()}
	stop := l.run(t)
	until(t, "find the TV", func() bool { return len(l.TVs().Devices) == 1 })
	if err := l.Cast(ctx, kid, l.TVs().Devices[0].ID, Request{MediaID: l.film}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	old := l.cast().Playback.ID
	stop()

	again := newLab(t, l.Store)
	again.run(t)
	until(t, "found again", func() bool { return again.cast().State == "playing" })
	if c := again.cast(); c.Playback.ID != old || len(tv.Loads()) != 1 {
		t.Errorf("playback %s, was %s, %d loads", c.Playback.ID, old, len(tv.Loads()))
	}
}

func TestSubtitlesStayInThePicture(t *testing.T) {
	bars := Bars{Top: 12, Bottom: 12}
	for at := 0; at <= 90; at++ {
		for _, height := range []float64{5, 10, 15, 30} {
			if b := (Style{Position: at}).place(height, bars); b < bars.Bottom || b+height > 100-bars.Top {
				t.Fatalf("height %v at %d%% comes at %v", height, at, b)
			}
		}
	}
	if b := (Style{Position: 20}).place(6, Bars{}); b != 20 {
		t.Errorf("without bars at %v", b)
	}
	if b := (Style{Position: 20}).place(6, bars); b < 27.19 || b > 27.21 {
		t.Errorf("20%% of the picture between bars is at %v", b)
	}
	if b := (Bars{}).onScreen(2400, 1000); b.Bottom < 12.9 || b.Bottom > 13 {
		t.Errorf("bars around a wide picture = %+v", b)
	}
}

func TestDevices(t *testing.T) {
	for model, want := range map[string]Device{
		"OLED65B56LA":       {HDR: true, DolbyVision: true},
		"Chromecast Ultra":  {HDR: true, DolbyVision: true},
		"Chromecast":        {MaxHeight: 1080},
		"Google Nest Hub":   {MaxHeight: 1080},
		"Some unknown TV 9": {HDR: true},
	} {
		if d := tvDevice(model, sendBest); d.HDR != want.HDR || d.DolbyVision != want.DolbyVision || d.MaxHeight != want.MaxHeight {
			t.Errorf("%s = %+v", model, d)
		}
	}
	if d := tvDevice("OLED65B56LA", sendStereo); !d.HDR || slices.Contains(d.Audio, "eac3") {
		t.Errorf("second way = %+v", d)
	}
}

// ownTV is a browser or app with a TV of its own.
type ownTV struct {
	t   *testing.T
	l   *lab
	key string
	// user is who is signed in there, and takesAll a TV that plays the first version.
	user     store.User
	takesAll bool
	mu       sync.Mutex
	st       RelayStatus
	got      []map[string]any
}

func (o *ownTV) tell(a Answer) {
	o.mu.Lock()
	st := o.st
	o.mu.Unlock()
	a.Status = &st
	_ = o.l.Answered(o.who(), o.key, a)
}

func (o *ownTV) who() store.User {
	if o.user.ID == "" {
		return kid
	}
	return o.user
}

func (o *ownTV) content() string { o.mu.Lock(); defer o.mu.Unlock(); return o.st.Content }

// listen does what seer says, until ctx is over.
func (o *ownTV) listen(ctx context.Context) {
	var last int64
	for {
		list, err := o.l.Orders(ctx, o.who(), o.key, last)
		if err != nil {
			return
		}
		for _, x := range list {
			last = x.ID
			o.mu.Lock()
			o.got = append(o.got, x.Message)
			why := ""
			switch x.Message["type"] {
			case "LOAD":
				url := x.Message["media"].(map[string]any)["contentId"].(string)
				if len(o.got) == 1 && !o.takesAll { // it only takes the second version
					why = "load_media_failed"
				} else {
					o.st = RelayStatus{Player: "PLAYING", Position: x.Message["currentTime"].(float64), Content: url}
				}
			case "PAUSE":
				o.st.Player = "PAUSED"
			case "PLAY":
				o.st.Player = "PLAYING"
			}
			o.mu.Unlock()
			o.tell(Answer{Done: x.ID, Error: why})
		}
	}
}

func (o *ownTV) loads() (n int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, m := range o.got {
		if m["type"] == "LOAD" {
			n++
		}
	}
	return n
}

func TestBrowserCasts(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	l.settings.Notify.SeerURL = "https://seer.example.com"
	link, err := l.CastThrough(ctx, kid, Link{Name: "Far away", Address: "https://other.example.com/"}, Request{MediaID: l.shown, Season: 1, Episode: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Orders(ctx, store.User{ID: "other"}, link.Key, 0); !errors.Is(err, ErrNoPlay) {
		t.Errorf("somebody else gets the orders: %v", err)
	}
	o := &ownTV{t: t, l: l, key: link.Key}
	open, leave := context.WithCancel(ctx)
	defer leave()
	go o.listen(open)
	until(t, "playing a simpler version", func() bool { return l.cast().State == "playing" })
	if n, url := o.loads(), o.got[1]["media"].(map[string]any)["contentId"].(string); n != 2 || !strings.HasPrefix(url, "https://seer.example.com/play/") {
		t.Errorf("%d loads, the last of %s", n, url)
	}
	if err := l.Control(ctx, link.Device, "pause", Control{}); err != nil {
		t.Fatal(err)
	}
	until(t, "paused", func() bool { return l.cast().State == "paused" })

	// The end of an episode starts the next one.
	o.mu.Lock()
	o.st.Player, o.st.Ended = "IDLE", "FINISHED"
	o.mu.Unlock()
	o.tell(Answer{})
	until(t, "next episode", func() bool { c := l.cast(); return c.State == "playing" && c.Playback.Episode == 3 })

	// The page can be closed, and seer started again, while the TV goes on.
	leave()
	again := newLab(t, l.Store)
	again.run(t)
	until(t, "kept", func() bool { return again.cast().Playback != nil })
	o.l = again
	open, leave = context.WithCancel(ctx)
	defer leave()
	go o.listen(open)
	o.tell(Answer{})
	until(t, "playing after a restart", func() bool { return again.cast().State == "playing" })
	_ = again.Answered(kid, link.Key, Answer{Gone: true})
	until(t, "gone", func() bool { return len(again.TVs().Casts) == 0 })
}

func TestWatchingInTheApp(t *testing.T) {
	l := newLab(t, nil)
	if _, err := l.Start(context.Background(), kid, Request{MediaID: l.film, App: true}); err != nil {
		t.Fatal(err)
	}
	if w := l.Watching(From{}); len(w) != 1 || !w[0].App {
		t.Errorf("watching = %+v", w)
	}
}

func TestAddressForTV(t *testing.T) {
	l := newLab(t, nil)
	l.settings.Notify.SeerURL = "https://seer.example.com/"
	for tv, want := range map[string]string{"127.0.0.1": l.web.URL, "203.0.113.9": "https://seer.example.com", "": "https://seer.example.com"} {
		if got, err := l.address(tv); got != want || err != nil {
			t.Errorf("address for %q = %q, %v", tv, got, err)
		}
	}
	for address, want := range map[string]string{"https://a.example/x": "https://a.example", "http://localhost:8484": "", "http://127.0.0.1": "", "javascript:1": ""} {
		if got := outside(address); got != want {
			t.Errorf("outside(%q) = %q", address, got)
		}
	}
}
