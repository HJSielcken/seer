package play

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

const phoneID, laptopID = "phone00000000001", "laptop0000000001"

// openOn is a phone or browser that has seer open until ctx is over. It gives what it has to play.
func (l *lab) openOn(ctx context.Context, id string) chan *Moving {
	got := make(chan *Moving, 8)
	go func() {
		last := ""
		for ctx.Err() == nil {
			m, err := l.Open(ctx, kid, OpenOn{ID: id, Name: "Firefox on Linux", Got: last, From: From{Session: id}})
			if err == nil && m != nil && m.ID != last {
				last = m.ID
				got <- m
			}
		}
	}()
	return got
}

func (l *lab) here(t *testing.T, more Request) Playback {
	t.Helper()
	more.MediaID, more.Device = l.film, Device{Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac"}}
	p, err := l.Start(context.Background(), kid, more)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (l *lab) goes(t *testing.T, m Moving, to string) Moving {
	t.Helper()
	x := m
	until(t, "the move is "+to, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		x, _ = l.Moved(ctx, kid, m.ID, "")
		return x.State == to
	})
	return x
}

// saved is what Jellyfin hears of a position in the film.
func saved(seconds int) string { return fmt.Sprintf("position kid film %d", seconds) }

func TestMoveToTV(t *testing.T) {
	t.Parallel()
	l, ctx := newLG(t), context.Background()
	app, closeApp := context.WithCancel(ctx)
	defer closeApp()
	l.open(t, app)
	until(t, "the TV in the list", func() bool { return len(l.TVs().Devices) == 1 })
	tv := l.TVs().Devices[0]
	start := 1000.0
	p := l.here(t, Request{Position: &start})
	where, sub := 1500.0, 3
	m, err := l.Move(ctx, kid, MoveRequest{From: Place{Play: p.ID}, To: Place{TV: tv.ID}, Wish: Request{Position: &where, Subtitle: &sub}})
	if err != nil {
		t.Fatal(err)
	}
	if m.To != tv.Name {
		t.Errorf("it goes to %q", m.To)
	}
	l.goes(t, m, moveDone)
	if c := l.cast(); c.State != "playing" || c.Position < 1500 || c.Position > 1510 || c.Playback.Subtitle != 3 {
		t.Errorf("on the TV: %s at %v with subtitle %d", c.State, c.Position, c.Playback.Subtitle)
	}
	// Its stream broke off, and it doesn't start again.
	if _, err := l.Start(ctx, kid, Request{MediaID: l.film, Instead: p.ID}); !errors.Is(err, ErrMoved) {
		t.Errorf("the old player starts again: %v", err)
	}
	// The old player may not say where it is any more, not even as it closes.
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 1234}); !errors.Is(err, ErrMoved) {
		t.Errorf("the old player hears %v", err)
	}
	old := 1234.0
	_ = l.Stop(ctx, kid, p.ID, &old, false)
	if l.jf.has(saved(1234)) {
		t.Error("the old player still saved its position")
	}
}

func TestMoveToTVThatIsOff(t *testing.T) {
	t.Parallel()
	l, ctx := newLG(t), context.Background()
	first, leave := context.WithCancel(ctx)
	time.AfterFunc(50*time.Millisecond, leave)
	_, _ = l.wait(first)
	l.run(t)
	until(t, "the TV in the list", func() bool { return len(l.TVs().Devices) == 1 })
	id := l.TVs().Devices[0].ID
	l.tv.Close()
	p := l.here(t, Request{})
	m, err := l.Move(ctx, kid, MoveRequest{From: Place{Play: p.ID}, To: Place{TV: id}})
	if err != nil {
		t.Fatal(err)
	}
	if x := l.goes(t, m, moveFailed); x.Error == "" {
		t.Error("it doesn't say why")
	}
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 2000}); err != nil {
		t.Errorf("it no longer plays where it was: %v", err)
	}
	if !l.jf.has(saved(2000)) {
		t.Error("and its position isn't saved")
	}
}

func TestMoveFromTVToPhone(t *testing.T) {
	t.Parallel()
	l := newLab(t, nil)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	_, id := l.newTV(t)
	where := 1500.0
	if err := l.Cast(ctx, kid, id, Request{MediaID: l.film, Position: &where}); err != nil {
		t.Fatal(err)
	}
	until(t, "playing", func() bool { return l.cast().State == "playing" })
	got := l.openOn(ctx, phoneID)
	until(t, "the phone in the list", func() bool { return len(l.Screens(kid, laptopID)) == 1 })
	if len(l.Screens(kid, phoneID)) != 0 || len(l.Screens(tvUser, "")) != 0 {
		t.Error("a phone isn't in its own list, nor in that of somebody else")
	}
	m, err := l.Move(ctx, kid, MoveRequest{From: Place{TV: id}, To: Place{Screen: phoneID}})
	if err != nil {
		t.Fatal(err)
	}
	order := <-got
	if order.ID != m.ID || order.MediaID != l.film {
		t.Fatalf("order = %+v", order)
	}
	p := l.here(t, Request{Move: order.ID})
	if p.Position < 1500 || p.Position > 1520 {
		t.Errorf("it starts at %v", p.Position)
	}
	// A browser that first wants a press: the TV waits, paused.
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: p.Position, Paused: true, Tap: true}); err != nil {
		t.Fatal(err)
	}
	l.goes(t, m, moveTap)
	if c := l.cast(); c.State != "paused" {
		t.Errorf("the TV is %s before the phone plays", c.State)
	}
	if err := l.Control(ctx, id, "seek", Control{Position: ptr(1800.0)}); err != nil {
		t.Fatal(err)
	}
	until(t, "further on the TV", func() bool { return l.cast().Position > 1799 })
	said, err := l.Seen(ctx, kid, p.ID, Report{Position: p.Position, Plays: true})
	if err != nil || said.Position < 1799 {
		t.Errorf("the phone hears %+v, %v", said, err)
	}
	l.goes(t, m, moveDone)
	until(t, "the TV stops", func() bool { return len(l.TVs().Casts) == 0 })
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 1850, Paused: true}); err != nil {
		t.Fatal(err)
	}
	if !l.jf.has(saved(1850)) {
		t.Error("the phone doesn't say where it is")
	}
}

func ptr[T any](v T) *T { return &v }

func TestPhoneDoesNotAnswer(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	l.answers = 200 * time.Millisecond
	open, leave := context.WithCancel(ctx)
	got := l.openOn(open, phoneID)
	until(t, "the phone in the list", func() bool { return len(l.Screens(kid, "")) == 1 })
	p := l.here(t, Request{})
	leave()
	time.Sleep(20 * time.Millisecond)
	if _, err := l.Move(ctx, kid, MoveRequest{From: Place{Play: p.ID}, To: Place{Screen: phoneID}}); !errors.Is(err, errNotOpen) {
		t.Errorf("err = %v", err)
	}
	// It is there, and is gone as it gets the video.
	one, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { _, _ = l.Open(one, kid, OpenOn{ID: phoneID, Name: "Pixel", App: true}) }()
	until(t, "the phone in the list", func() bool { return len(l.Screens(kid, "")) == 1 })
	m, err := l.Move(ctx, kid, MoveRequest{From: Place{Play: p.ID}, To: Place{Screen: phoneID}})
	if err != nil {
		t.Fatal(err)
	}
	l.goes(t, m, moveFailed)
	if len(got) != 0 {
		t.Error("the phone that left got it")
	}
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 100}); err != nil {
		t.Errorf("it no longer plays where it was: %v", err)
	}
}

func TestOtherDeviceChosen(t *testing.T) {
	t.Parallel()
	l := newLab(t, nil)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	phone, laptop := l.openOn(ctx, phoneID), l.openOn(ctx, laptopID)
	until(t, "both in the list", func() bool { return len(l.Screens(kid, "")) == 2 })
	p := l.here(t, Request{})
	first, err := l.Move(ctx, kid, MoveRequest{From: Place{Play: p.ID}, To: Place{Screen: phoneID}})
	if err != nil {
		t.Fatal(err)
	}
	onPhone := l.here(t, Request{Move: (<-phone).ID})
	second, err := l.Move(ctx, kid, MoveRequest{From: Place{Play: p.ID}, To: Place{Screen: laptopID}})
	if err != nil {
		t.Fatal(err)
	}
	l.goes(t, first, moveFailed)
	onLaptop := l.here(t, Request{Move: (<-laptop).ID})
	if _, err := l.Seen(ctx, kid, onPhone.ID, Report{Plays: true}); !errors.Is(err, ErrMoved) {
		t.Errorf("the phone plays too: %v", err)
	}
	if _, err := l.Seen(ctx, kid, onLaptop.ID, Report{Plays: true}); err != nil {
		t.Error(err)
	}
	l.goes(t, second, moveDone)
	// Saying it twice, as after an answer that got lost, changes nothing.
	if _, err := l.Seen(ctx, kid, onLaptop.ID, Report{Position: 1, Plays: true}); err != nil {
		t.Error(err)
	}
}

// A player that stands still and closes later doesn't put back where it was.
func TestOldPlayerKeepsQuiet(t *testing.T) {
	t.Parallel()
	l, ctx := newLab(t, nil), context.Background()
	p := l.here(t, Request{})
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 1300, Paused: true}); err != nil {
		t.Fatal(err)
	}
	if !l.jf.has(saved(1300)) {
		t.Fatal("not saved")
	}
	l.jf.mu.Lock()
	l.jf.calls = nil
	l.jf.mu.Unlock()
	if err := l.Stop(ctx, kid, p.ID, ptr(1300.0), false); err != nil {
		t.Fatal(err)
	}
	if l.jf.has(saved(1300)) {
		t.Error("it saved the same position again")
	}
}

// Somebody pressed Play for another phone or browser, and nothing played yet.
func TestStartOnScreen(t *testing.T) {
	t.Parallel()
	l := newLab(t, nil)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	got := l.openOn(ctx, phoneID)
	until(t, "the phone in the list", func() bool { return len(l.Screens(kid, laptopID)) == 1 })
	where := 700.0
	m, err := l.Move(ctx, kid, MoveRequest{To: Place{Screen: phoneID}, Wish: Request{MediaID: l.film, Position: &where}})
	if err != nil {
		t.Fatal(err)
	}
	order := <-got
	p := l.here(t, Request{Move: order.ID})
	if order.MediaID != l.film || p.Position != 700 {
		t.Errorf("it plays %d from %v", order.MediaID, p.Position)
	}
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 701, Plays: true}); err != nil {
		t.Fatal(err)
	}
	l.goes(t, m, moveDone)
	l.here(t, Request{}) // another player still starts
	if _, err := l.Move(ctx, kid, MoveRequest{To: Place{Screen: "laptop0000000009"}, Wish: Request{MediaID: l.film}}); err == nil {
		t.Error("it starts on a browser that isn't there")
	}
}
