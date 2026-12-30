package play

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// Jellyfin needs a while to see a subtitle that was just downloaded or cleaned.
// seer knows its own files, so it adds those Jellyfin doesn't list yet and
// leaves out those that are gone.

// Files is what seer knows about the files that play (core.Service).
type Files interface {
	// Gone tells whether files that Jellyfin still lists were deleted.
	Gone(jellyfinPaths []string) bool
	PlayingFile(ctx context.Context, mediaID int64, jellyfinPath string) (int64, bool)
	PlayingSubtitles(ctx context.Context, file int64) ([]subs.Playing, error)
	PlayingText(ctx context.Context, file int64, key string) ([]subs.Cue, error)
}

// ownFrom is where the numbers of subtitles that Jellyfin doesn't list start.
const ownFrom = 1000

// ownIndex numbers a file by its name, so it is the same in the next playback.
func ownIndex(key string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return ownFrom + int(h.Sum32()%1_000_000)
}

// isFile tells whether it is a file next to the video that seer knows.
func (t Track) isFile() bool { return t.Key != "" && !strings.HasPrefix(t.Key, "track:") }

// byRequest finds the subtitle a screen asks for. Jellyfin may list by now what
// was seer's own in the playback before.
func byRequest(l []Track, index int) (Track, bool) {
	if t, ok := byIndex(l, index); ok || index < ownFrom {
		return t, ok
	}
	i := slices.IndexFunc(l, func(t Track) bool { return t.isFile() && ownIndex(t.Key) == index })
	if i < 0 {
		return Track{}, false
	}
	return l[i], true
}

// withFiles ties the subtitles Jellyfin lists to what seer knows of the file.
func (p *Player) withFiles(ctx context.Context, s *session, src jellyfin.Source, list []Track) []Track {
	if p.Files == nil || src.Path == "" {
		return list
	}
	id, ok := p.Files.PlayingFile(ctx, s.MediaID, src.Path)
	if !ok {
		return list
	}
	found, err := p.Files.PlayingSubtitles(ctx, id)
	if err != nil {
		p.Log.Warn("list the subtitles of what plays", "title", s.Title, "err", err)
		return list
	}
	s.File = id
	// Windows has other slashes, and path only knows these.
	slashes := func(s string) string { return strings.ReplaceAll(s, `\`, "/") }
	video := slashes(src.Path)
	name := strings.TrimSuffix(path.Base(video), path.Ext(video))
	s.Video = name
	inside := slices.DeleteFunc(slices.Clone(found), func(f subs.Playing) bool { return !f.Embedded })
	var tracks []int // in list
	for _, x := range src.Streams {
		i := slices.IndexFunc(list, func(t Track) bool { return t.Index == x.Index })
		if x.Type != "Subtitle" || i < 0 {
			continue
		}
		if !x.External {
			tracks = append(tracks, i)
		} else if at := slashes(x.Path); path.Dir(at) == path.Dir(video) && strings.EqualFold(path.Ext(at), ".srt") && strings.HasPrefix(path.Base(at), name+".") {
			list[i].Key = path.Base(at)
		}
	}
	// Both list the tracks in the order of the file.
	if len(tracks) == len(inside) {
		for n, i := range tracks {
			list[i].Key = inside[n].Key
		}
	}
	return merge(list, found)
}

// merge brings a list of subtitles up to date with the files there are now.
func merge(list []Track, found []subs.Playing) []Track {
	var own, rest []Track
	listed := map[string]bool{}
	for _, t := range list {
		i := slices.IndexFunc(found, func(f subs.Playing) bool { return f.Key == t.Key })
		if i < 0 && t.isFile() || t.Index >= ownFrom {
			continue // it is gone, or made again below
		}
		if i >= 0 {
			t.Tags, t.Label, t.Source, t.rank, t.version = found[i].Tags, found[i].Label, found[i].Source, found[i].Rank, found[i].Version
			listed[t.Key] = true
		}
		rest = append(rest, t)
	}
	for _, f := range found {
		if !f.Embedded && !listed[f.Key] {
			own = append(own, Track{Index: ownIndex(f.Key), Name: f.Name, Label: f.Label, Source: f.Source, Lang: f.Lang, Forced: f.Forced, Key: f.Key, Tags: f.Tags, rank: f.Rank, version: f.Version})
		}
	}
	return append(append([]Track{}, own...), rest...)
}

// complete fills in the addresses and delays of the subtitles of a playback.
func (p *Player) complete(ctx context.Context, s *session, list []Track) {
	delays := p.delays(ctx, s)
	base := s.URL[:strings.LastIndex(s.URL, "/")]
	for i, t := range list {
		if t.Image {
			continue
		}
		list[i].Delay = cleanDelay(cmp.Or(delays[delayKey(t)], delays[trackDelayKey(t)]))
		// Another address after the file changed, so a screen reads it again.
		list[i].URL = fmt.Sprintf("%s/subtitles/%d.vtt", base, t.Index)
		if t.version != 0 {
			list[i].URL = fmt.Sprintf("%s/subtitles/%d-%d.vtt", base, t.Index, t.version)
		}
	}
}

// Changed tells that the subtitles of what plays changed.
type Changed struct {
	// Key is the one to show now. Without it the one that was on stays, or
	// what came in its place.
	Key string `json:"key"`
	// Same says that it is the one that was on, with or without its tags.
	Same bool `json:"same"`
	// Subtitle is the one that was on.
	Subtitle int `json:"subtitle"`
}

// Subtitles are those of a playback now, and which one to show.
type Subtitles struct {
	Subtitle  int     `json:"subtitle"`
	Subtitles []Track `json:"subtitles"`
}

// SubtitlesChanged looks again which subtitles there are.
func (p *Player) SubtitlesChanged(ctx context.Context, u store.User, id string, c Changed) (Subtitles, error) {
	s, err := p.find(u, id)
	if err != nil {
		return Subtitles{}, err
	}
	return p.changed(ctx, s, c)
}

func (p *Player) changed(ctx context.Context, s *session, c Changed) (Subtitles, error) {
	if s.stream == nil && (p.Files == nil || s.File == 0) {
		return Subtitles{}, errors.New("seer doesn't know the file that plays")
	}
	s.mu.Lock()
	old, edits := s.Subtitles, s.edits
	s.edits = nil
	s.mu.Unlock()
	var found []subs.Playing
	var err error
	if s.stream != nil {
		found = streamSubtitles(s.stream)
	} else if found, err = p.Files.PlayingSubtitles(ctx, s.File); err != nil {
		s.mu.Lock()
		s.edits = append(edits, s.edits...)
		s.mu.Unlock()
		return Subtitles{}, err
	}
	list := merge(old, found)
	if s.stream != nil {
		tagTracks(s.stream, list)
	}
	p.complete(ctx, s, list)
	was, _ := byIndex(old, c.Subtitle)
	if key, ok := after(edits, was.Key); ok && c.Key == "" {
		c.Key, c.Same = key, true
	}
	out := Subtitles{Subtitle: -1, Subtitles: list}
	if i := slices.IndexFunc(list, func(t Track) bool { return c.Key != "" && t.Key == c.Key }); i >= 0 {
		out.Subtitle = list[i].Index
	} else if t, ok := byIndex(list, c.Subtitle); ok {
		out.Subtitle = t.Index
	} else if was.Lang != "" && c.Same {
		// Its original came back: a file that wasn't there, or else a track.
		fresh := slices.DeleteFunc(slices.Clone(list), func(t Track) bool {
			return slices.ContainsFunc(old, func(o Track) bool { return o.Index == t.Index })
		})
		if t, ok := byLang(fresh, was.Lang); ok {
			out.Subtitle = t.Index
		} else if t, ok := byLang(list, was.Lang); ok {
			out.Subtitle = t.Index
		}
	}
	s.mu.Lock()
	s.Subtitles = list
	for _, t := range old {
		if now, ok := byIndex(list, t.Index); !ok || now.URL != t.URL {
			delete(s.cues, t.Index)
		}
	}
	s.mu.Unlock()
	if out.Subtitle != c.Subtitle {
		p.swap(ctx, s, out.Subtitle)
	}
	if now, ok := byIndex(list, out.Subtitle); ok && c.Same && !now.Image && now.Delay != was.Delay {
		if err := p.setDelay(ctx, s, Delay{now.Index, was.Delay}); err != nil {
			return out, err
		}
		out.Subtitles = s.subtitles()
	}
	return out, nil
}

// edit is a change to the text of a subtitle by somebody who doesn't watch, such as
// Claude: which one it was and which one it is now, "" for a track in the video.
type edit struct{ was, now string }

// edited tells whether its screen doesn't know yet that a subtitle changed.
func (s *session) edited() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.edits) > 0 }

// after is what a subtitle became. ok is false when it didn't change.
func after(edits []edit, key string) (now string, ok bool) {
	for _, e := range edits {
		if key != "" && e.was == key {
			key, ok = e.now, true
		}
	}
	return key, ok
}

// SubtitleEdited has every screen that plays a file show the new text of a
// subtitle. A TV hears it right away, a browser or phone the next time it tells
// where it is.
func (p *Player) SubtitleEdited(file int64, was, now string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.sessions {
		if s.File == file {
			s.mu.Lock()
			s.edits = append(s.edits, edit{was, now})
			s.mu.Unlock()
		}
	}
	for _, c := range p.casts {
		go c.edited()
	}
}

// settle is how long Google's player waits for more edits, as it loads the video
// again for them.
var settle = 2 * time.Second

// edited shows on the TV what somebody changed in the text of the subtitles.
func (c *casting) edited() {
	wait := time.Duration(0)
	if conn, _ := c.link(); conn != nil && !conn.Own() {
		wait = settle
	}
	for range 60 { // the video may still load
		select {
		case <-c.over:
			return
		case <-time.After(wait):
		}
		c.mu.Lock()
		conn, s, loading, failed := c.conn, c.s, c.loading, c.error != ""
		c.mu.Unlock()
		if loading {
			wait = time.Second
			continue
		}
		if conn == nil || s == nil || failed {
			return
		}
		s.mu.Lock()
		on, _ := byIndex(s.Subtitles, s.Subtitle)
		_, shows := after(s.edits, on.Key)
		some := len(s.edits) > 0
		s.mu.Unlock()
		// Google's player gets one that is not on when somebody picks it, see tracks.
		if !some || !conn.Own() && !shows {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := c.resubtitle(ctx, Changed{}); err != nil {
			c.p.Log.Warn("can't show the changed subtitle on the TV", "tv", c.tv.Name, "err", err)
		}
		return
	}
}

// resubtitle shows on the TV what changed in the subtitles.
func (c *casting) resubtitle(ctx context.Context, ch Changed) error {
	conn, s := c.link()
	s.mu.Lock()
	ch.Subtitle = s.Subtitle
	s.mu.Unlock()
	old := s.subtitles()
	was, _ := byIndex(old, ch.Subtitle)
	out, err := c.p.changed(ctx, s, ch)
	if err != nil {
		return err
	}
	now, _ := byIndex(out.Subtitles, out.Subtitle)
	if out.Subtitle == ch.Subtitle && slices.EqualFunc(old, out.Subtitles, func(a, b Track) bool { return a.Index == b.Index && a.URL == b.URL && a.Tags == b.Tags }) {
		return nil
	}
	// Google's player only takes files along with a video, and pictures go into it.
	if !conn.Own() || was.Image != now.Image {
		c.again(func(r *Request) { r.Subtitle = &out.Subtitle })
		return nil
	}
	s.mu.Lock()
	s.Subtitle = out.Subtitle
	s.mu.Unlock()
	if err := s.show(ctx, conn); err != nil {
		return err
	}
	c.p.keepCasts()
	return nil
}

var styling = regexp.MustCompile(`\{\\[^}\n]*\}|(?i:</?font[^>]*>)`)

// readCues takes over the text of a file.
func readCues(list []subs.Cue) []cue {
	var out []cue
	for _, c := range list {
		from, to, ok := strings.Cut(c.Timing, "-->")
		end := strings.Fields(to) // where it stands can come after it
		text := strings.TrimSpace(styling.ReplaceAllString(c.Text, ""))
		if !ok || len(end) == 0 || text == "" {
			continue
		}
		at := func(s string) string { return strings.Replace(strings.TrimSpace(s), ",", ".", 1) }
		// An empty line would end it.
		lines := slices.DeleteFunc(strings.Split(text, "\n"), func(l string) bool { return strings.TrimSpace(l) == "" })
		out = append(out, cue{vttTime(at(from)), vttTime(at(end[0])), strings.Join(lines, "\n")})
	}
	return out
}
