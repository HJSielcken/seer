package play

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// The files are from ffmpeg, the way Jellyfin calls it: asked for second 30 it
// starts at the whole picture before that, at 29.17.
func TestTimesOfPieces(t *testing.T) {
	t.Parallel()
	read := func(name string) []byte {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	from := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/main.m3u8":
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-MAP:URI=\"/-1.mp4\"\n#EXTINF:12.5, nodesc\n/0.mp4\n#EXTINF:17.5,\n/1.mp4\n#EXTINF:6,\n/2.mp4\n#EXTINF:6,\n/3.mp4\n")
		case r.URL.Path == "/-1.mp4":
			_, _ = w.Write(read("init.mp4"))
		default:
			_, _ = w.Write(read("piece.mp4"))
		}
	}))
	t.Cleanup(from.Close)
	l, ctx := newLab(t, nil), context.Background()
	l.Jellyfin().BaseURL = from.URL
	s := &session{Playback: Playback{ID: "0123456789abcdef0"}, TV: "TV", Upstream: "/master", pieces: map[string]string{"v0.m3u8": "/main.m3u8"}}
	l.sessions[s.ID] = s
	get := func(part string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		l.ServeTV(w, httptest.NewRequest("GET", "/", nil).WithContext(ctx), s.ID, part)
		return w
	}
	if w := get("times"); w.Code != http.StatusNoContent {
		t.Errorf("without a piece %d", w.Code)
	}
	jumped := func(piece string, planned float64) {
		t.Helper()
		var got Times
		if err := json.Unmarshal(get("times").Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Piece != piece || got.Planned != planned || math.Abs(got.Real-29.1667) > .001 {
			t.Errorf("got %+v", got)
		}
	}
	for _, part := range []string{"v0.m3u8", "v0-init.mp4", "v0-1.mp4", "v0-3.mp4"} {
		if w := get(part); w.Code != http.StatusOK {
			t.Fatalf("%s: %d", part, w.Code)
		}
	}
	jumped("v0-3.mp4", 30)
	get("v0-4.mp4") // goes on
	jumped("v0-3.mp4", 30)
	get("v0-2.mp4") // back
	jumped("v0-2.mp4", 12.5)

	// Nonsense is no reason to stop.
	for _, b := range [][]byte{nil, []byte("moof"), {0, 0, 0, 0, 'm', 'o', 'o', 'f'}, {0, 0, 0, 1, 'm', 'o', 'o', 'f', 1, 2, 3, 4, 5, 6, 7, 8}, read("piece.mp4")[:300]} {
		if s := starts(b); len(s) > 0 {
			t.Errorf("%v: %v", b, s)
		}
		trackTimes(b)
	}
}
