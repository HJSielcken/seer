package core

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/webpush"
)

func addUser(t *testing.T, st *store.Store, id string, events []string, perms ...string) {
	t.Helper()
	ctx := context.Background()
	if _, err := st.UpsertUser(ctx, store.User{ID: id, Name: id, Permissions: perms}, false); err != nil {
		t.Fatal(err)
	}
	if events == nil {
		return // the defaults
	}
	if err := st.SetUserPrefs(ctx, id, store.UserPrefs{Email: id + "@example.com", NotifyEvents: events}); err != nil {
		t.Fatal(err)
	}
}

func names(us []store.User) []string {
	out := []string{}
	for _, u := range us {
		out = append(out, u.ID)
	}
	slices.Sort(out)
	return out
}

// hook collects what a webhook gets.
func hook(t *testing.T, svc *Service) chan string {
	t.Helper()
	got := make(chan string, 20)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- string(b)
	}))
	t.Cleanup(srv.Close)
	cfg := svc.Settings()
	cfg.Notify.Webhooks = []config.Webhook{{URL: srv.URL}}
	if err := svc.SaveSettings(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	return got
}

func next(t *testing.T, c chan string) string {
	t.Helper()
	select {
	case s := <-c:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was sent")
		return ""
	}
}

func TestRecipientsOfNewKinds(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx, st := context.Background(), svc.Store
	addUser(t, st, "new", nil, store.PermManageLibrary) // never chose anything
	addUser(t, st, "lib", []string{EventProblem, EventAnswered}, store.PermManageLibrary)
	addUser(t, st, "ann", []string{EventProblem, EventAnswered})
	addUser(t, st, "bob", []string{EventDeclined})
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"ann", "bob", "new"} {
		if err := st.AddRequest(ctx, &store.Request{MediaID: m.ID, UserID: u}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, kind string
		t          telling
		want       []string
	}{
		{"a problem goes to who can solve it and chose it", EventProblem, telling{}, []string{"lib"}},
		{"not to who reported it", EventProblem, telling{except: "lib"}, []string{}},
		{"an answer only to who reported it", EventAnswered, telling{only: "ann"}, []string{"ann"}},
		{"not without choosing it", EventAnswered, telling{only: "bob"}, []string{}},
		{"unless they asked for this one", EventAnswered, telling{only: "bob", asked: true}, []string{"bob"}},
		{"a decline only to whose request it was", EventDeclined, telling{only: "bob"}, []string{"bob"}},
	} {
		if got := names(svc.recipients(ctx, c.kind, m.ID, c.t)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestProblems(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx, st := context.Background(), svc.Store
	got := hook(t, svc)
	m := store.Media{Type: "tv", TMDBID: 1, Title: "The Wire"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: 1, Episode: 2}); err != nil {
		t.Fatal(err)
	}
	one, two, nine := 1, 2, 9
	report := store.Problem{MediaID: m.ID, Season: &one, Episode: &two, Kind: "audio", Text: " It's in German \r\n", UserID: "ann", UserName: "Ann"}
	p, err := svc.ReportProblem(ctx, report)
	if err != nil || p.Text != "It's in German" || p.Status != store.ProblemOpen {
		t.Fatalf("%+v, %v", p, err)
	}
	if msg := next(t, got); !strings.Contains(msg, "Season 1, episode 2: wrong audio. Reported by Ann.") || !strings.Contains(msg, "German") {
		t.Errorf("webhook: %s", msg)
	}
	// What people write is for who solves it, not for everyone's history.
	if ev, _ := st.Events(ctx, m.ID, 10, 0); len(ev) != 1 || strings.Contains(ev[0].Detail, "German") {
		t.Errorf("history: %+v", ev)
	}

	var bad ErrBadInput
	for name, change := range map[string]func(*store.Problem){
		"the same again":     func(*store.Problem) {},
		"an unknown kind":    func(p *store.Problem) { p.Kind = "smell" },
		"a missing episode":  func(p *store.Problem) { p.Episode = &nine },
		"a missing season":   func(p *store.Problem) { p.Season, p.Episode = &nine, nil },
		"other without text": func(p *store.Problem) { p.Kind, p.Text = "other", " " },
		"a very long text":   func(p *store.Problem) { p.Kind, p.Text = "video", strings.Repeat("x", 1001) },
	} {
		q := report
		change(&q)
		if _, err := svc.ReportProblem(ctx, q); !errors.As(err, &bad) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := svc.ReportProblem(ctx, store.Problem{MediaID: 99, Kind: "audio"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown title: %v", err)
	}

	boss := store.User{ID: "boss", Name: "Boss"}
	if p, err = svc.AnswerProblem(ctx, p.ID, "Looking for another one", false, boss); err != nil || p.Status != store.ProblemOpen {
		t.Fatalf("%+v, %v", p, err)
	}
	if msg := next(t, got); !strings.Contains(msg, "Answered by Boss.") || !strings.Contains(msg, "Looking for another one") {
		t.Errorf("webhook: %s", msg)
	}
	if p, err = svc.AnswerProblem(ctx, p.ID, "Replaced", true, boss); err != nil || p.Status != store.ProblemSolved {
		t.Fatalf("%+v, %v", p, err)
	}
	if msg := next(t, got); !strings.Contains(msg, "Solved by Boss.") {
		t.Errorf("webhook: %s", msg)
	}
	if _, err := svc.AnswerProblem(ctx, p.ID, "Replaced", false, boss); err != nil { // open again: nothing to tell
		t.Fatal(err)
	}
	if open, _ := st.Problems(ctx, "ann", store.ProblemOpen, m.ID); len(open) != 1 || open[0].AnsweredBy != "Boss" {
		t.Errorf("open: %+v", open)
	}
	if theirs, _ := st.Problems(ctx, "bob", "", 0); len(theirs) != 0 {
		t.Errorf("Bob's: %+v", theirs)
	}
	if err := st.DeleteMedia(ctx, m.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if left, _ := st.Problems(ctx, "", "", 0); len(left) != 0 {
		t.Errorf("left after removing the title: %+v", left)
	}
	select {
	case msg := <-got:
		t.Errorf("too much was sent: %s", msg)
	default:
	}
}

func TestDeclineReason(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx, st := context.Background(), svc.Store
	got := hook(t, svc)
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	r := store.Request{MediaID: m.ID, UserID: "ann", RequestedBy: "Ann", Status: store.RequestPending}
	if err := st.AddRequest(ctx, &r); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeclineRequest(ctx, r.ID, "Boss", "It's on Netflix"); err != nil {
		t.Fatal(err)
	}
	if msg := next(t, got); !strings.Contains(msg, "declined by Boss") || !strings.Contains(msg, "It's on Netflix") {
		t.Errorf("webhook: %s", msg)
	}
	if back, _ := st.Request(ctx, r.ID); back.Status != store.RequestDeclined || back.Reason != "It's on Netflix" || back.DecidedBy != "Boss" {
		t.Errorf("stored: %+v", back)
	}
	if ev, _ := st.Events(ctx, m.ID, 10, 0); len(ev) != 1 || strings.Contains(ev[0].Detail, "Netflix") {
		t.Errorf("history: %+v", ev)
	}
}

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPush(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx, st := context.Background(), svc.Store
	var err error
	if svc.Push, err = webpush.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 10)
	svc.Push.HTTP = &http.Client{Transport: trip(func(r *http.Request) (*http.Response, error) {
		code := 201
		if r.URL.Path == "/gone" {
			code = 410
		}
		got <- r.URL.Path
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})}
	key, _ := ecdh.P256().GenerateKey(rand.Reader)
	b64 := base64.RawURLEncoding
	sub := func(user, path string) {
		if err := st.SavePush(ctx, store.PushSubscription{Endpoint: "https://push.example.net/" + path, UserID: user,
			P256dh: b64.EncodeToString(key.PublicKey().Bytes()), Auth: b64.EncodeToString(make([]byte, 16))}); err != nil {
			t.Fatal(err)
		}
	}
	// Push doesn't need an email address, and follows the default choice.
	addUser(t, st, "ann", nil)
	addUser(t, st, "bob", nil)
	sub("ann", "phone")
	sub("ann", "gone")
	sub("bob", "laptop")
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	if err := st.AddRequest(ctx, &store.Request{MediaID: m.ID, UserID: "ann"}); err != nil {
		t.Fatal(err)
	}
	svc.event(ctx, EventGrabbed, m, "", "") // not chosen
	svc.event(ctx, EventImported, m, "", strings.Repeat("ü", 3000))
	if a, b := next(t, got), next(t, got); a != "/phone" || b != "/gone" {
		t.Errorf("sent to %s and %s", a, b)
	}
	for range 100 {
		if l, _ := st.PushSubscriptions(ctx, "ann"); len(l) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if l, _ := st.PushSubscriptions(ctx, "ann"); len(l) != 1 || !strings.HasSuffix(l[0].Endpoint, "phone") {
		t.Errorf("devices: %+v", l)
	}

	// Somebody else signs in on Bob's laptop.
	sub("ann", "laptop")
	if l, _ := st.PushSubscriptions(ctx, "bob"); len(l) != 0 {
		t.Errorf("Bob's devices: %+v", l)
	}
	if err := st.DeletePush(ctx, "https://push.example.net/laptop", "bob"); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.PushSubscriptions(ctx, "ann"); len(l) != 2 {
		t.Errorf("Bob switched off Ann's device: %+v", l)
	}
	for i := range 25 {
		sub("ann", strings.Repeat("x", i+1))
	}
	if l, _ := st.PushSubscriptions(ctx, "ann"); len(l) != 20 {
		t.Errorf("%d devices", len(l))
	}
	if err := st.DeleteUser(ctx, "ann"); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.PushSubscriptions(ctx, "ann"); len(l) != 0 {
		t.Errorf("a removed user has devices: %+v", l)
	}
}

func TestPushSubject(t *testing.T) {
	for base, want := range map[string]string{"": "mailto:seer@example.com", "http://192.168.1.2:8484": "mailto:seer@example.com",
		"https://localhost": "mailto:seer@example.com", "seer.example.com/": "https://seer.example.com"} {
		if got := pushSubject(base); got != want {
			t.Errorf("%q: %s", base, got)
		}
	}
}

func TestCollections(t *testing.T) {
	svc, _ := newService(t, nil) // today is 21 December 2026
	ctx, st := context.Background(), svc.Store
	cfg := svc.Settings()
	cfg.TMDB.APIKey = "k"
	if err := svc.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	part := func(id int, date string) obj { return obj{"id": id, "title": "Film", "release_date": date} }
	routes := map[string]any{
		"/movie/1":      obj{"id": 1, "title": "One", "release_date": "2021-01-01", "belongs_to_collection": obj{"id": 7, "name": "Films"}},
		"/movie/3":      obj{"id": 3, "title": "Three", "release_date": "2027-05-01", "belongs_to_collection": obj{"id": 7, "name": "Films"}},
		"/movie/4":      obj{"id": 4, "title": "Four"},
		"/movie/5":      obj{"id": 5, "title": "Alone"},
		"/collection/7": obj{"id": 7, "name": "Films", "parts": list{part(3, "2027-05-01"), part(2, "2024-01-01"), part(1, "2021-01-01")}},
	}
	svc.TMDB().BaseURL = jsonServer(t, routes)

	c, ok, err := svc.MovieCollection(ctx, 1)
	if err != nil || !ok || c.Name != "Films" || c.Parts[0].TMDBID != 1 || c.Parts[2].TMDBID != 3 {
		t.Fatalf("%+v, %v, %v", c, ok, err)
	}
	if _, ok, err := svc.MovieCollection(ctx, 5); ok || err != nil {
		t.Errorf("a film on its own: %v, %v", ok, err)
	}

	// Only what isn't out yet is added; the rest is for you to request.
	who := Requester{ID: "ann", Name: "Ann"}
	if n, err := svc.FollowCollection(ctx, 7, who); err != nil || n != 1 {
		t.Fatalf("added %d, %v", n, err)
	}
	three, err := st.MediaByTMDB(ctx, "movie", 3)
	if err != nil || !three.Monitored {
		t.Fatalf("%+v, %v", three, err)
	}
	if by, _ := st.Requesters(ctx, three.ID); !by["ann"] {
		t.Error("Ann won't hear when it's ready")
	}
	if _, err := st.MediaByTMDB(ctx, "movie", 2); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an old film was added: %v", err)
	}
	if n, err := svc.FollowCollection(ctx, 7, who); err != nil || n != 0 {
		t.Errorf("following twice added %d, %v", n, err)
	}

	// Removed by hand, so it stays away. A new one comes in.
	if err := st.DeleteMedia(ctx, three.ID, "ann"); err != nil {
		t.Fatal(err)
	}
	routes["/collection/7"] = obj{"id": 7, "name": "Films", "parts": list{part(1, "2021-01-01"), part(2, "2024-01-01"), part(3, "2027-05-01"), part(4, "")}}
	svc.CheckCollections(ctx)
	if m, err := st.MediaByTMDB(ctx, "movie", 4); err != nil || !m.Monitored {
		t.Errorf("the new film: %+v, %v", m, err)
	}
	if _, err := st.MediaByTMDB(ctx, "movie", 3); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the removed film is back: %v", err)
	}
	if err := st.DeleteCollection(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.Collections(ctx); len(l) != 0 {
		t.Errorf("still followed: %+v", l)
	}
}

func TestCleanup(t *testing.T) {
	svc, _ := newService(t, nil) // today is 21 December 2026
	ctx, st := context.Background(), svc.Store
	if _, err := svc.Cleanup(ctx, false); err == nil {
		t.Error("no error without Jellyfin")
	}
	movie := func(id, created string) obj {
		return obj{"Id": "m" + id, "Type": "Movie", "ProviderIds": obj{"Tmdb": id}, "DateCreated": created}
	}
	seen := func(id string, played bool, last string) obj {
		o := obj{"Id": id, "Type": "Movie", "UserData": obj{"Played": played}}
		if last != "" {
			o["UserData"] = obj{"Played": played, "LastPlayedDate": last}
		}
		return o
	}
	ep := func(n int, last string) obj {
		return obj{"Id": "e", "Type": "Episode", "SeriesId": "s9", "ParentIndexNumber": 1, "IndexNumber": n, "UserData": obj{"Played": true, "LastPlayedDate": last}}
	}
	const old, recent = "2025-01-01T10:00:00.0000000Z", "2026-12-10T10:00:00" // the second lacks its zone
	answers := map[string]list{
		"Movie//":   {movie("1", old), movie("2", old), movie("3", old), movie("4", old), movie("5", recent), movie("6", old)},
		"Series//":  {obj{"Id": "s9", "Type": "Series", "ProviderIds": obj{"Tmdb": "9"}, "DateCreated": old}},
		"Episode//": {obj{"Id": "e1", "Type": "Episode", "SeriesId": "s9", "DateCreated": old}},
		// 1: both finished. 2: Bob is halfway. 3: seen last week. 4: nobody. 5: new.
		// 6: Ann ticked it as watched, without a date.
		"Movie,Episode/ann/IsPlayed":    {seen("m1", true, old), seen("m2", true, old), seen("m3", true, recent), seen("m6", true, ""), ep(1, old), ep(2, old)},
		"Movie,Episode/bob/IsPlayed":    {seen("m1", true, "2026-06-01T10:00:00Z"), ep(1, "2026-10-01T10:00:00Z")},
		"Movie,Episode/bob/IsResumable": {seen("m2", false, "2026-11-01T10:00:00Z")},
	}
	asked := 0
	jf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Users" {
			writeObj(w, list{obj{"Id": "ann", "Name": "Ann"}, obj{"Id": "bob", "Name": "Bob"}, obj{"Id": "ex", "Name": "Ex", "Policy": obj{"IsDisabled": true}}})
			return
		}
		q := r.URL.Query()
		if q.Get("userId") == "ex" {
			t.Error("asked about a disabled user")
		}
		asked++
		items := answers[q.Get("IncludeItemTypes")+"/"+q.Get("userId")+"/"+q.Get("Filters")]
		writeObj(w, obj{"Items": items, "TotalRecordCount": len(items)})
	}))
	t.Cleanup(jf.Close)
	cfg := svc.Settings()
	cfg.Jellyfin = config.Jellyfin{URL: jf.URL, APIKey: "k"}
	if err := svc.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	ids := map[int64]int64{}
	for id := int64(1); id <= 6; id++ {
		m := store.Media{Type: "movie", TMDBID: id, Title: "Film", HasFile: true}
		if err := st.UpsertMedia(ctx, &m); err != nil {
			t.Fatal(err)
		}
		ids[id] = m.ID
		if err := st.AddFile(ctx, &store.File{MediaID: m.ID, Path: "/f" + m.Title + string(rune('0'+id)), Size: id * 100}); err != nil {
			t.Fatal(err)
		}
	}
	show := store.Media{Type: "tv", TMDBID: 9, Title: "Show"}
	if err := st.UpsertMedia(ctx, &show); err != nil {
		t.Fatal(err)
	}
	for e := 1; e <= 2; e++ {
		if err := st.UpsertEpisode(ctx, &store.Episode{MediaID: show.ID, Season: 1, Episode: e, HasFile: true}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetEpisodeFile(ctx, show.ID, 1, e, true); err != nil {
			t.Fatal(err)
		}
	}
	addUser(t, st, "bob", nil)
	if err := st.AddRequest(ctx, &store.Request{MediaID: ids[4], UserID: "bob"}); err != nil {
		t.Fatal(err)
	}

	reasons := func() map[int64]string {
		t.Helper()
		l, err := svc.Cleanup(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]string{}
		for i, s := range l {
			if s.KeptBy == "" {
				out[s.Media.TMDBID] = s.Reason
			}
			if i > 0 && s.Size > l[i-1].Size {
				t.Error("not the largest first")
			}
			switch s.Media.TMDBID {
			case 1:
				if !slices.Equal(s.WatchedBy, []string{"Ann", "Bob"}) || s.LastWatched == nil || s.LastWatched.Month() != time.June || s.Size != 100 || s.Files != 1 {
					t.Errorf("film 1: %+v", s)
				}
			case 4:
				if !slices.Equal(s.Waiting, []string{"Bob"}) || s.Since == nil {
					t.Errorf("film 4: %+v", s)
				}
			}
		}
		return out
	}
	got := reasons()
	want := map[int64]string{1: CleanupWatched, 4: CleanupUnused, 6: CleanupWatched}
	if len(got) != len(want) || got[1] != want[1] || got[4] != want[4] || got[6] != want[6] {
		t.Errorf("suggested %v, want %v", got, want)
	}
	// Bob catches up with the show.
	n := asked
	reasons()
	if asked != n {
		t.Error("Jellyfin was asked again within the hour")
	}
	answers["Movie,Episode/bob/IsPlayed"] = append(answers["Movie,Episode/bob/IsPlayed"], ep(2, "2026-10-02T10:00:00Z"))
	if _, err := svc.Cleanup(ctx, true); err != nil {
		t.Fatal(err)
	}
	if got := reasons(); got[9] != CleanupWatched {
		t.Errorf("the show: %v", got)
	}

	if err := st.KeepTitle(ctx, ids[4], "Ann", true); err != nil {
		t.Fatal(err)
	}
	if got := reasons(); got[4] != "" {
		t.Error("a kept title is still suggested")
	}
	if err := st.KeepTitle(ctx, ids[4], "Ann", false); err != nil {
		t.Fatal(err)
	}
	if got := reasons(); got[4] != CleanupUnused {
		t.Error("it doesn't come back")
	}
}

func writeObj(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }

// Nobody gets a message about what they do themselves, but they do hear how
// it ends.
func TestNoMessageToYourself(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx, st := context.Background(), svc.Store
	port, got := fakeSMTP(t)
	set := svc.Settings()
	set.Notify.Email = config.Email{Enabled: true, Host: "127.0.0.1", Port: port, From: "seer@example.com", To: []string{"Boss@example.com"}}
	if err := svc.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"boss", "other"} {
		addUser(t, st, id, []string{EventRequested, EventApproved, EventDeclined, EventGrabbed, EventImported}, store.PermManageRequests)
	}
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	to := func(n int) []string {
		t.Helper()
		var out []string
		for range n {
			msg := strings.ToLower(next(t, got))
			_, rest, _ := strings.Cut(msg, "\nto: ")
			who, _, _ := strings.Cut(rest, "@")
			out = append(out, who)
		}
		select {
		case msg := <-got:
			t.Errorf("one email too many:\n%s", msg)
		case <-time.After(100 * time.Millisecond):
		}
		slices.Sort(out)
		return out
	}

	boss := By(ctx, "boss")
	if err := svc.recordRequest(boss, m, 0, Requester{ID: "boss", Name: "boss", Approved: true}); err != nil {
		t.Fatal(err)
	}
	if l := to(1); !slices.Equal(l, []string{"other"}) {
		t.Errorf("the boss added a title: %v", l)
	}
	svc.event(boss, EventGrabbed, m, "", "")
	if l := to(0); len(l) != 0 {
		t.Errorf("the boss picked a download: %v", l)
	}
	req := store.Request{MediaID: m.ID, UserID: "boss", RequestedBy: "boss", Status: store.RequestPending}
	if err := st.AddRequest(ctx, &req); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeclineRequest(boss, req.ID, "boss", ""); err != nil {
		t.Fatal(err)
	}
	if l := to(0); len(l) != 0 {
		t.Errorf("the boss declined their own request: %v", l)
	}

	// In the background, or while the boss looks at the downloads.
	svc.event(ctx, EventGrabbed, m, "", "")
	if l := to(1); !slices.Equal(l, []string{"boss"}) {
		t.Errorf("seer started a download: %v", l)
	}
	svc.event(boss, EventImported, m, "", "")
	if l := to(1); !slices.Equal(l, []string{"boss"}) {
		t.Errorf("ready to watch: %v", l)
	}
}
