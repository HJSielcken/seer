package play

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/webos/fakewebos"
)

var tvUser = store.User{ID: "family", Name: "family"} // who is signed in on the TV

// lgLab is a lab with an LG TV, and seer's app on it.
type lgLab struct {
	*lab
	tv      *fakewebos.TV
	watcher atomic.Pointer[ownTV] // what the app plays
}

const lgID = "abcdefgh12345678"

func newLG(t *testing.T) *lgLab {
	l := &lgLab{lab: newLab(t, nil), tv: fakewebos.Start()}
	t.Cleanup(l.tv.Close)
	l.lg.port = l.tv.Address()[strings.LastIndex(l.tv.Address(), ":")+1:]
	return l
}

func (l *lgLab) wait(ctx context.Context) (string, error) {
	return l.AppOpen(ctx, tvUser, AppOnTV{ID: lgID, Addresses: []string{"", "127.0.0.1"}, Model: "OLED55C34LA",
		Device: Device{Containers: []string{"mp4", "mkv"}, Video: []string{"h264"}, Audio: []string{"aac", "eac3"}}}, "")
}

// open is the app on the TV until ctx is over: it waits, and plays what it gets.
func (l *lgLab) open(t *testing.T, ctx context.Context) {
	go func() {
		for ctx.Err() == nil {
			key, err := l.wait(ctx)
			if err != nil || key == "" {
				continue
			}
			o := &ownTV{t: t, l: l.lab, key: key, user: tvUser, takesAll: true}
			l.watcher.Store(o)
			o.listen(ctx)
		}
	}()
}

func TestAppOnLGThatIsOpen(t *testing.T) {
	t.Parallel()
	l := newLG(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	l.open(t, ctx)
	until(t, "the TV in the list", func() bool { return len(l.TVs().Devices) == 1 })
	id := l.TVs().Devices[0].ID
	if err := l.Cast(ctx, kid, id, Request{MediaID: l.shown, Season: 1, Episode: 2}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	c := l.cast()
	if w := l.Watching(From{}); len(w) != 1 || w[0].Kind != WebOS || w[0].On != lgName || c.TV.Kind != WebOS || c.TV.Model != "OLED55C34LA" {
		t.Errorf("watching = %+v on %+v", w, c.TV)
	}
	if c.User != "kid" || !c.Playback.Direct && c.Playback.Converts == "picture" || !c.Fixed {
		t.Errorf("cast = %+v %+v", c, c.Playback)
	}
	if o := l.watcher.Load(); !strings.HasPrefix(o.content(), "/play/") {
		t.Errorf("the page plays %q", o.content())
	}
	if n := len(l.TVs().Devices); n != 1 {
		t.Errorf("%d TVs while one plays", n)
	}
	if l.tv.Asked() != 0 || len(l.tv.Calls()) != 0 {
		t.Error("an app that is open needs no permission")
	}
	if _, err := l.Orders(ctx, kid, l.watcher.Load().key, 0); err == nil {
		t.Error("only who is signed in on the TV gets the orders")
	}
	if err := l.Control(ctx, id, "stop", Control{}); err != nil {
		t.Fatal(err)
	}
	until(t, "stopped", func() bool { return len(l.TVs().Casts) == 0 })
}

func TestOpensAppOnLG(t *testing.T) {
	t.Parallel()
	l, all := newLG(t), context.Background()
	// The app was open once, so seer knows the TV has it.
	first, leave := context.WithCancel(all)
	time.AfterFunc(50*time.Millisecond, leave)
	_, _ = l.wait(first)
	l.run(t)
	until(t, "the TV in the list", func() bool { return len(l.TVs().Devices) == 1 })
	id := l.TVs().Devices[0].ID
	open, closeApp := context.WithCancel(all)
	l.tv.Off = true
	l.tv.OnLaunch = func(app string) {
		if app == lgApp {
			l.open(t, open)
		}
	}
	if err := l.Cast(all, kid, id, Request{MediaID: l.film}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	if !slices.Contains(l.tv.Calls(), "ssap://system/turnOn") {
		t.Errorf("the TV was off: %v", l.tv.Calls())
	}
	until(t, "the volume of the TV", func() bool { c := l.cast(); return c.Volume == .2 && !c.Fixed })
	loud := .5
	if err := l.Control(all, id, "volume", Control{Volume: &loud}); err != nil || l.cast().Volume != .5 {
		t.Errorf("volume = %+v, %v", l.cast().Volume, err)
	}
	// With its sound on the optical output it says no, which is no error but a fixed volume.
	l.tv.KeepVolume(true)
	louder, muted := .52, true
	for action, v := range map[string]Control{"volume": {Volume: &louder}, "mute": {Muted: &muted}} {
		l.stuck.Clear()
		if err := l.Control(all, id, action, v); err != nil || !l.cast().Fixed || l.cast().Volume != .5 {
			t.Errorf("%s that the TV refuses = %+v, %v", action, l.cast(), err)
		}
	}
	l.tv.KeepVolume(false)
	if err := l.Control(all, id, "volume", Control{Volume: &louder}); err != nil {
		t.Errorf("a volume that changes again = %v", err)
	}
	// seer doesn't wait for so small a step: it hears of it from the TV a moment later.
	until(t, "a volume that changes again", func() bool { c := l.cast(); return c.Volume == .52 && !c.Fixed })

	// Another app comes in front of it, and Play on the phone brings it back.
	o := l.watcher.Load()
	o.mu.Lock()
	o.st.Player, o.st.Hidden, o.st.Position = "PAUSED", true, 1500
	o.mu.Unlock()
	o.tell(Answer{})
	until(t, "paused", func() bool { return l.cast().State == "paused" })
	closeApp()
	open, closeApp = context.WithCancel(all)
	defer closeApp()
	if err := l.Control(all, id, "play", Control{}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing again", func() bool { return l.cast().State == "playing" })
	if at := l.cast().Position; at < 1500 || at > 1510 || l.tv.Asked() != 1 {
		t.Errorf("goes on at %v, asked %d times", at, l.tv.Asked())
	}

	// Somebody presses Back on the TV.
	l.watcher.Load().tell(Answer{Gone: true})
	until(t, "gone", func() bool { return len(l.TVs().Casts) == 0 })
	if !l.jf.has("150") {
		t.Errorf("Jellyfin doesn't know where it was: %v", l.jf.calls)
	}
}

// A TV with Google Cast is there once, and casting is what is left when the app
// can't open.
func TestLGIsOneTV(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*lgLab){
		"not installed": func(l *lgLab) { l.tv.Installed = false },
		"refused":       func(l *lgLab) { l.tv.Allow = false },
	} {
		t.Run(name, func(t *testing.T) {
			l, ctx := newLG(t), context.Background()
			set(l)
			tv, id := l.newTV(t)
			first, leave := context.WithTimeout(ctx, 50*time.Millisecond)
			defer leave()
			_, _ = l.wait(first)
			if d := l.TVs().Devices; len(d) != 1 || d[0].ID != id {
				t.Fatalf("devices = %+v", d)
			}
			for range 2 {
				if err := l.Cast(ctx, kid, id, Request{MediaID: l.film}); err != nil {
					t.Fatal(err)
				}
				until(t, "casting", func() bool { return l.cast().State == "playing" })
				_ = l.Control(ctx, id, "stop", Control{})
				until(t, "stopped", func() bool { return len(l.TVs().Casts) == 0 })
			}
			if l.tv.Asked() != 1 {
				t.Errorf("asked %d times", l.tv.Asked())
			}
			_ = tv
		})
	}
}

func TestLGAfterRestart(t *testing.T) {
	t.Parallel()
	l := newLG(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	l.open(t, ctx)
	until(t, "the TV in the list", func() bool { return len(l.TVs().Devices) == 1 })
	if err := l.Cast(ctx, kid, l.TVs().Devices[0].ID, Request{MediaID: l.film}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	again := newLab(t, l.Store)
	again.run(t)
	until(t, "kept", func() bool { return again.cast().Playback != nil })
	o := &ownTV{t: t, l: again, key: l.watcher.Load().key, user: tvUser, takesAll: true, st: l.watcher.Load().st}
	go o.listen(ctx)
	o.tell(Answer{})
	until(t, "playing after a restart", func() bool { return again.cast().State == "playing" })
	if n := len(again.TVs().Devices); n != 1 {
		t.Errorf("%d TVs", n)
	}
}

func TestAppNeedsAnAddress(t *testing.T) {
	l := newLab(t, nil)
	for _, a := range []AppOnTV{{ID: lgID}, {ID: lgID, Addresses: []string{"8.8.8.8", "x"}}, {ID: "../x", Addresses: []string{"192.168.1.2"}}} {
		if _, err := l.AppOpen(context.Background(), tvUser, a, "172.17.0.1"); err == nil {
			t.Errorf("%+v is taken", a)
		}
	}
}

func (l *lgLab) plays(t *testing.T, r Request) *ownTV {
	t.Helper()
	key, err := l.AppPlays(context.Background(), tvUser, AppOnTV{ID: lgID, Addresses: []string{"127.0.0.1"}, Model: "OLED55C34LA",
		Device: Device{Containers: []string{"mp4", "mkv"}, Video: []string{"h264"}, Audio: []string{"aac", "eac3"}}}, "", r)
	if err != nil {
		t.Fatal(err)
	}
	return &ownTV{t: t, l: l.lab, key: key, user: tvUser, takesAll: true}
}

// What somebody starts on the TV itself is there for every phone to steer.
func TestSteersWhatTheTVStarted(t *testing.T) {
	t.Parallel()
	l := newLG(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	at := 20.0
	o := l.plays(t, Request{MediaID: l.shown, Season: 1, Episode: 2, Position: &at})
	go o.listen(ctx)
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	c, all := l.cast(), l.TVs()
	if !c.ByTV || c.User != tvUser.Name || c.Position < 20 || len(all.Devices) != 1 || all.Devices[0].ID != c.TV.ID {
		t.Errorf("cast = %+v, devices = %+v", c, all.Devices)
	}
	if err := l.Control(ctx, c.TV.ID, "pause", Control{}); err != nil {
		t.Fatal(err)
	}
	until(t, "paused", func() bool { return l.cast().State == "paused" })

	// Playing something else there takes its place, and only that is there.
	second := l.plays(t, Request{MediaID: l.film})
	go second.listen(ctx)
	until(t, "the movie", func() bool { c := l.cast(); return c.State == "playing" && c.Playback.MediaID == l.film })
	if _, err := l.Orders(ctx, tvUser, o.key, 0); err == nil {
		t.Error("the first video is still there")
	}

	// A phone sends something: the same page plays it, and now it is of the phone.
	if err := l.Cast(ctx, kid, c.TV.ID, Request{MediaID: l.shown, Season: 1, Episode: 1}); err != nil {
		t.Fatal(err)
	}
	until(t, "the episode", func() bool { return second.loads() == 2 && l.cast().State == "playing" })
	if c := l.cast(); c.ByTV || c.User != kid.Name || len(l.TVs().Casts) != 1 {
		t.Errorf("cast = %+v", c)
	}
}

func TestTVHearsWhyItFails(t *testing.T) {
	t.Parallel()
	l := newLG(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	o := l.plays(t, Request{MediaID: l.shown, Season: 9, Episode: 9})
	go o.listen(ctx)
	until(t, "the reason", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		for _, m := range o.got {
			if v, ok := m["message"].(map[string]any); ok && v["type"] == "FAILED" && v["error"] == ErrNoFile.Error() && v["season"] == 9 {
				return true
			}
		}
		return false
	})
}

// The network of the TV goes away for longer than seer needs to call it gone.
func TestTVIsAwayForAMoment(t *testing.T) {
	t.Parallel()
	l := newLG(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	o := l.plays(t, Request{MediaID: l.film})
	time.Sleep(awayAfter + 2*time.Second)
	if c := l.cast(); c.Error != "" {
		t.Fatalf("it gave up: %s", c.Error)
	}
	go o.listen(ctx)
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	if o.loads() != 1 {
		t.Errorf("%d loads", o.loads())
	}
}

func TestTVGoesOnAfterRestart(t *testing.T) {
	t.Parallel()
	l := newLG(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	o := l.plays(t, Request{MediaID: l.film})
	go o.listen(ctx)
	until(t, "kept", func() bool {
		var list []keptCast
		_ = l.Store.PlayState(ctx, "casts", &list)
		return len(list) == 1
	})
	again := newLab(t, l.Store)
	again.Resume(ctx)
	// The first thing the TV asks is answered.
	if err := again.Answered(tvUser, o.key, Answer{Status: &o.st}); err != nil {
		t.Fatal(err)
	}
	if c := again.cast(); !c.ByTV || c.State != "playing" {
		t.Errorf("cast = %+v", c)
	}
}
