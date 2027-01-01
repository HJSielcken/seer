package play

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// maxText is the largest playlist or subtitle seer reads from Jellyfin.
const maxText = 32 << 20

// Serve sends a part of a playback to the browser of whoever started it.
func (p *Player) Serve(w http.ResponseWriter, r *http.Request, u store.User, id, part string) {
	s, err := p.find(u, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	s.mu.Lock()
	s.seen = time.Now()
	s.mu.Unlock()
	p.serve(w, r, s, part)
}

// ServeTV sends a part to a TV, which can't sign in. The address holds a key
// that is made for one title and works as long as that is on the TV. The player of
// seer's own app on a TV gets one too, see Device.OpenLink.
func (p *Player) ServeTV(w http.ResponseWriter, r *http.Request, id, part string) {
	h := w.Header()
	// Google's player is a web page of its own.
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Headers", "Range, Content-Type, Accept-Encoding")
	h.Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
	h.Set("Cache-Control", "no-store")
	p.mu.Lock()
	s := p.sessions[id]
	p.mu.Unlock()
	switch {
	case s == nil || s.TV == "" && !s.Screen.OpenLink:
		http.Error(w, "not found", http.StatusNotFound)
	case r.Method == http.MethodOptions:
		h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
	default:
		s.mu.Lock()
		s.seen = time.Now()
		s.asked++
		first := s.TV != "" && s.asked <= logAsked
		s.mu.Unlock()
		f := &fetching{ResponseWriter: w, s: s}
		asked := time.Now()
		p.serve(f, r, s, part)
		if first || f.slow(asked) && r.Context().Err() == nil {
			f.log(p.Log, r, part, asked)
		}
	}
}

// logAsked is how many of the things a TV asks for are in the log: enough to see
// what a slow start waits for.
const logAsked = 16

// slowPart is how long a TV may wait for a part before that is in the log as well.
var slowPart = 3 * time.Second

// fetching notes when a TV gets a bit of the video.
type fetching struct {
	http.ResponseWriter
	s     *session
	first time.Time // when it got the first bit of this part
	bytes int64
}

func (f *fetching) Write(b []byte) (int, error) {
	n, err := f.ResponseWriter.Write(b)
	now := time.Now()
	if f.first.IsZero() {
		f.first = now
	}
	f.bytes += int64(n)
	f.s.mu.Lock()
	f.s.fetch = now
	f.s.mu.Unlock()
	return n, err
}

// slow tells whether the TV had to wait for a part, also long after the start.
func (f *fetching) slow(asked time.Time) bool {
	first := f.first
	if first.IsZero() {
		first = time.Now()
	}
	return first.Sub(asked) >= slowPart
}

// log tells how long the TV waited for the first bit of a part and for all of it.
func (f *fetching) log(log *slog.Logger, r *http.Request, part string, asked time.Time) {
	seconds := func(t time.Time) float64 { return math.Round(t.Sub(asked).Seconds()*100) / 100 }
	wait := seconds(time.Now())
	if !f.first.IsZero() {
		wait = seconds(f.first)
	}
	log.Info("the TV asked for", "tv", f.s.On, "part", part, "range", r.Header.Get("Range"), "cloudflare", r.Header.Get("Cf-Ray") != "", "at", asked.UTC().Format("15:04:05.0"),
		"wait", wait, "seconds", seconds(time.Now()), "bytes", f.bytes, "stopped", r.Context().Err() != nil)
}

func (f *fetching) Unwrap() http.ResponseWriter { return f.ResponseWriter }

var subtitlePart = regexp.MustCompile(`^subtitles/(\d+)(?:-\d+)?\.vtt$`)

func (p *Player) serve(w http.ResponseWriter, r *http.Request, s *session, part string) {
	if m := subtitlePart.FindStringSubmatch(part); m != nil {
		index, _ := strconv.Atoi(m[1])
		p.serveSubtitle(w, r, s, index)
		return
	}
	if s.Direct {
		if part != "video.mp4" {
			http.NotFound(w, r)
			return
		}
		if s.stream != nil {
			s.stream.Serve(w, r, s.Type)
			return
		}
		p.pass(w, r, s, s.Upstream, s.Type)
		return
	}
	if part == timesPart && s.TV != "" {
		s.serveTimes(w)
		return
	}
	if s.video != nil {
		p.serveConverted(w, r, s, part)
		return
	}
	address, err := p.piece(r.Context(), s, part)
	switch {
	case err != nil:
		p.failed(w, r, s, err)
	case address == "":
		http.NotFound(w, r)
	case strings.HasSuffix(part, ".m3u8"):
		text, err := p.playlist(r.Context(), s, address)
		if err != nil {
			p.failed(w, r, s, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, text)
	case s.TV != "" && r.Method == http.MethodGet:
		h := &heading{ResponseWriter: w, s: s, part: part}
		p.pass(h, r, s, address, "video/mp4")
		h.read()
	case strings.HasSuffix(part, ".ts"):
		p.pass(w, r, s, address, "video/mp2t")
	default:
		p.pass(w, r, s, address, "video/mp4")
	}
}

func (p *Player) failed(w http.ResponseWriter, r *http.Request, s *session, err error) {
	if r.Context().Err() != nil {
		return // the screen didn't wait for it
	}
	p.mu.Lock()
	gone := p.sessions[s.ID] == nil
	p.mu.Unlock()
	if gone { // stopped, so Jellyfin gave up on the piece it was making
		http.NotFound(w, r)
		return
	}
	p.Log.Warn("can't send the video", "title", s.Title, "err", err)
	http.Error(w, "Jellyfin did not send the video", http.StatusBadGateway)
}

// piece gives the address in Jellyfin of a part of an HLS video. seer hands
// out names of its own, so nobody can ask Jellyfin for something else. After a
// restart it reads the playlists again to know them.
func (p *Player) piece(ctx context.Context, s *session, part string) (string, error) {
	if part == "master.m3u8" {
		return s.Upstream, nil
	}
	known := func() (string, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		a, ok := s.pieces[part]
		return a, ok
	}
	if a, ok := known(); ok {
		return a, nil
	}
	list, rest, _ := strings.Cut(part, "-")
	if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(list, "v"), ".m3u8")); err != nil || n < 0 || n > 20 || !strings.HasPrefix(list, "v") {
		return "", nil
	}
	if _, err := p.playlist(ctx, s, s.Upstream); err != nil {
		return "", err
	}
	if rest != "" {
		s.mu.Lock()
		main := s.pieces[list+".m3u8"]
		s.mu.Unlock()
		if main == "" {
			return "", nil
		}
		if _, err := p.playlist(ctx, s, main); err != nil {
			return "", err
		}
	}
	a, _ := known()
	return a, nil
}

var uriAttribute = regexp.MustCompile(`URI="([^"]*)"`)

// playlist reads a playlist and puts seer's names in it.
func (p *Player) playlist(ctx context.Context, s *session, address string) (string, error) {
	b, err := p.text(ctx, s, address)
	if err != nil {
		return "", err
	}
	base, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	// The names of what is in a playlist start with that of the playlist.
	master := address == s.Upstream
	list := ""
	if !master {
		s.mu.Lock()
		for name, a := range s.pieces {
			if a == address && strings.HasSuffix(name, ".m3u8") {
				list = strings.TrimSuffix(name, ".m3u8")
			}
		}
		s.mu.Unlock()
	}
	found := map[string]string{}
	planned, at, long := map[string]float64{}, 0.0, 0.0
	name := func(uri string, kind string) (string, error) {
		u, err := base.Parse(uri)
		if err != nil {
			return "", err
		}
		a := jellyfin.WithoutKey(u.String())
		if a == "" {
			return "", fmt.Errorf("the playlist leads out of Jellyfin")
		}
		n := ""
		switch {
		case master:
			n = fmt.Sprintf("v%d.m3u8", len(found))
		case kind != "":
			n = list + "-" + kind + ".mp4"
		default:
			n = fmt.Sprintf("%s-%d.mp4", list, len(found))
			if strings.HasSuffix(u.Path, ".ts") { // mpv looks at the name too
				n = strings.TrimSuffix(n, ".mp4") + ".ts"
			}
		}
		found[n] = a
		return n, nil
	}
	var out strings.Builder
	lines := bufio.NewScanner(strings.NewReader(b))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		l := strings.TrimSpace(lines.Text())
		// Next to an HDR video Jellyfin offers one it would convert. This screen
		// said that it can show the first.
		if master && len(found) > 0 {
			break
		}
		switch {
		case strings.HasPrefix(l, "#EXTINF:"):
			length, _, _ := strings.Cut(strings.TrimPrefix(l, "#EXTINF:"), ",")
			long, _ = strconv.ParseFloat(length, 64)
		case l == "" || strings.HasPrefix(l, "#") && !strings.Contains(l, `URI="`):
		case strings.HasPrefix(l, "#EXT-X-MAP:"):
			m := uriAttribute.FindStringSubmatch(l)
			n, err := name(m[1], "init")
			if err != nil {
				return "", err
			}
			l = strings.Replace(l, m[1], n, 1)
		case strings.HasPrefix(l, "#"):
			// Pictures for the time line and subtitles as a list. seer has its own
			// subtitles, and these would lead to Jellyfin.
			continue
		default:
			if l, err = name(l, ""); err != nil {
				return "", err
			}
			planned[l] = at
			at, long = at+long, 0
		}
		out.WriteString(l + "\n")
	}
	if err := lines.Err(); err != nil {
		return "", err
	}
	s.mu.Lock()
	if s.pieces == nil {
		s.pieces = map[string]string{}
	}
	for n, a := range found {
		s.pieces[n] = a
	}
	if !master {
		s.planned = planned
	}
	s.mu.Unlock()
	return out.String(), nil
}

// text reads a small file from Jellyfin.
func (p *Player) text(ctx context.Context, s *session, address string) (string, error) {
	resp, err := p.Jellyfin().Open(ctx, s.device(), address, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("Jellyfin answered " + resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxText))
	return string(b), err
}

// pass hands on a file from Jellyfin, or the part of it that is asked for.
func (p *Player) pass(w http.ResponseWriter, r *http.Request, s *session, address, kind string) {
	ask := http.Header{}
	for _, k := range []string{"Range", "If-Range"} {
		if v := r.Header.Get(k); v != "" {
			ask.Set(k, v)
		}
	}
	resp, err := p.Jellyfin().Open(r.Context(), s.device(), address, ask)
	if err != nil {
		p.failed(w, r, s, err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		p.failed(w, r, s, errors.New("Jellyfin answered "+resp.Status))
		return
	}
	h := w.Header()
	for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	h.Set("Content-Type", kind)
	h.Set("X-Accel-Buffering", "no") // nginx would first save it
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, resp.Body)
	}
}

// subtitle reads a subtitle once.
func (p *Player) subtitle(ctx context.Context, s *session, index int) ([]cue, error) {
	if s.stream != nil {
		t, _ := byIndex(s.subtitles(), index)
		list, err := s.stream.Text(ctx, t.Key)
		return readCues(list), err
	}
	s.mu.Lock()
	cues, ok := s.cues[index]
	s.mu.Unlock()
	if ok {
		return cues, nil
	}
	var b string
	var err error
	t, _ := byIndex(s.subtitles(), index)
	read := false
	if t.Key != "" && p.Files != nil {
		// Jellyfin may still have the text of a file from before it changed. For a
		// track in the video it first reads all of it, which takes minutes for a large
		// one, so seer looks itself where that is quick.
		var list []subs.Cue
		list, err = p.Files.PlayingText(ctx, s.File, t.Key)
		cues = readCues(list)
		read = err == nil && !t.isFile() // also when nothing is in it
	}
	if index >= ownFrom || read || len(cues) > 0 {
		// Jellyfin doesn't have it, or isn't needed.
	} else if b, err = p.text(ctx, s, fmt.Sprintf("/Videos/%s/%s/Subtitles/%d/0/Stream.vtt", url.PathEscape(s.Item), url.PathEscape(s.Source), index)); err == nil {
		cues = readVTT(b)
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.cues == nil {
		s.cues = map[int][]cue{}
	}
	if now, _ := byIndex(s.Subtitles, index); now.URL == t.URL { // or it changed again
		s.cues[index] = cues
	}
	s.mu.Unlock()
	return cues, nil
}

// serveSubtitle sends a subtitle as text. A TV gets one that says where the
// lines go and has the delay in it: ?position=&size=&delay=, see tvTracks.
func (p *Player) serveSubtitle(w http.ResponseWriter, r *http.Request, s *session, index int) {
	if t, ok := byIndex(s.subtitles(), index); !ok || t.Image {
		http.NotFound(w, r)
		return
	}
	cues, err := p.subtitle(r.Context(), s, index)
	if err != nil {
		p.failed(w, r, s, err)
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	if s.TV == "" || !q.Has("position") {
		_, _ = io.WriteString(w, writeVTT(cues, func(int) string { return "" }))
		return
	}
	position, _ := strconv.Atoi(q.Get("position"))
	size, _ := strconv.Atoi(q.Get("size"))
	delay, _ := strconv.ParseFloat(q.Get("delay"), 64)
	style := Style{Size: size, Position: position}.clean()
	_, _ = io.WriteString(w, tvVTT(delayed(cues, cleanDelay(delay)), style, s.Bars.onScreen(s.Width, s.Height)))
}
