package core

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
)

// fakeSMTP accepts messages without TLS or auth and returns their data.
func fakeSMTP(t *testing.T) (port int, got chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = make(chan string, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSMTP(c, got)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, got
}

func serveSMTP(c net.Conn, got chan<- string) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { c.Write([]byte(s + "\r\n")) }
	say("220 fake")
	var data strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			say("250 fake")
		case cmd == "DATA":
			say("354 go")
			for {
				l, _ := r.ReadString('\n')
				if l == ".\r\n" {
					break
				}
				data.WriteString(l)
			}
			say("250 ok")
		case cmd == "QUIT":
			say("221 bye")
			got <- data.String()
			return
		default:
			say("250 ok")
		}
	}
}

func TestSendMail(t *testing.T) {
	port, got := fakeSMTP(t)
	c := config.Email{Enabled: true, Host: "127.0.0.1", Port: port, From: "seer <seer@example.com>"}
	err := SendMail(context.Background(), c, Mail{To: []string{"you@example.com"}, Subject: "Ready to watch: Dune (2021)",
		Text: "Dune.2021.1080p", Link: "http://seer/#/media/1"})
	if err != nil {
		t.Fatal(err)
	}
	msg := <-got
	for _, want := range []string{"From: \"seer\" <seer@example.com>", "To: you@example.com", "Dune.2021.1080p", "http://seer/#/media/1", "text/html"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
}

func TestMailHTML(t *testing.T) {
	page, err := mailHTML(Mail{Subject: "Download failed: <Dune> (2021)", Kind: EventFailed, Title: "<Dune> (2021)",
		Text: "one\n\ntwo", Poster: "https://image.tmdb.org/t/p/w342/a.jpg", Link: "http://seer/#/media/1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`class="bad"`, ">Download failed</span>", ">&lt;Dune&gt; (2021)</h1>", ">one</p>", ">two</p>",
		`src="https://image.tmdb.org/t/p/w342/a.jpg"`, `href="http://seer/#/media/1"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "ZgotmplZ") {
		t.Error("the template turned a value down")
	}
	// SMTP allows at most 998 characters a line.
	for _, l := range strings.Split(page, "\n") {
		if len(l) > 998 {
			t.Errorf("line of %d characters", len(l))
		}
	}

	page, err = mailHTML(Mail{Subject: "Requested: Dune", Kind: EventRequested, Actions: decideActions("https://seer.example.com", 12)})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`href="https://seer.example.com/#/requests?approve=12"`, `href="https://seer.example.com/#/requests?decline=12"`, ">Approve</a>", ">Decline</a>"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}
	if decideActions("", 12) != nil {
		t.Error("no buttons without a public URL")
	}

	page, err = mailHTML(Mail{Subject: "Test from seer", Text: "It works"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page, ">Test from seer</h1>") || strings.Contains(page, "<img") || strings.Contains(page, "<span") || strings.Contains(page, "<a ") {
		t.Errorf("a message without an event has only its subject and text:\n%s", page)
	}
}

// Only who can decide gets the buttons, and nobody can decide twice.
func TestRequestMail(t *testing.T) {
	svc, _ := newService(t, nil)
	ctx, st := context.Background(), svc.Store
	port, got := fakeSMTP(t)
	set := svc.Settings()
	set.Notify.SeerURL = "https://seer.example.com"
	set.Notify.Email = config.Email{Enabled: true, Host: "127.0.0.1", Port: port, From: "seer@example.com"}
	if err := svc.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	for id, perms := range map[string][]string{"boss": {store.PermManageRequests}, "ann": {"request"}} {
		if _, err := st.UpsertUser(ctx, store.User{ID: id, Name: id, Permissions: perms}, false); err != nil {
			t.Fatal(err)
		}
		if err := st.SetUserPrefs(ctx, id, store.UserPrefs{Email: id + "@example.com", NotifyEvents: []string{EventRequested, EventDeclined}}); err != nil {
			t.Fatal(err)
		}
	}
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	req := store.Request{MediaID: m.ID, UserID: "ann", RequestedBy: "ann", Status: store.RequestPending}
	if err := st.AddRequest(ctx, &req); err != nil {
		t.Fatal(err)
	}
	receive := func() string {
		select {
		case msg := <-got:
			return msg
		case <-time.After(5 * time.Second):
			t.Fatal("no email")
			return ""
		}
	}

	svc.tell(ctx, EventRequested, m, "by ann", telling{text: "Requested by ann.", pending: req.ID})
	for range 2 {
		msg := receive()
		if boss, buttons := strings.Contains(msg, "To: boss@example.com"), strings.Contains(msg, "requests?approve="); boss != buttons {
			t.Errorf("buttons: %v in\n%s", buttons, msg)
		}
	}
	if _, err := svc.DecideRequest(ctx, req.ID, false, "boss"); err != nil {
		t.Fatal(err)
	}
	if msg := receive(); !strings.Contains(msg, "To: ann@example.com") || !strings.Contains(msg, "Request declined") {
		t.Errorf("declined:\n%s", msg)
	}
	if _, err := svc.DecideRequest(ctx, req.ID, true, "boss"); !errors.Is(err, ErrDecided) {
		t.Errorf("deciding again: %v", err)
	}
}
