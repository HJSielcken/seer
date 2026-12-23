package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/webpush"
)

// pushMessage is what the service worker (web/public/sw.js) shows.
type pushMessage struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Page  string `json:"page"` // opened on a tap
}

// pushEvent sends an event to the browsers of users, in the background.
func (s *Service) pushEvent(ctx context.Context, e store.Event, users []store.User, page string, pending int64) {
	if s.Push == nil {
		return
	}
	type to struct {
		sub  store.PushSubscription
		page string
	}
	var list []to
	for _, u := range users {
		subs, err := s.Store.PushSubscriptions(ctx, u.ID)
		if err != nil {
			s.Log.Warn("push", "err", err)
			return
		}
		at := page
		if pending != 0 && u.Can(store.PermManageRequests) {
			at = "requests?show=pending"
		}
		for _, sub := range subs {
			list = append(list, to{sub, at})
		}
	}
	if len(list) == 0 {
		return
	}
	head, about := headline(e)
	go func() {
		for _, x := range list {
			cctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			err := s.SendPush(cctx, x.sub, head, strings.TrimSpace(about+"\n"+e.Detail), x.page)
			cancel()
			if err != nil && !errors.Is(err, webpush.ErrGone) {
				s.Log.Warn("push", "device", x.sub.Device, "err", err)
			}
		}
	}()
}

// SendPush sends one message to one browser, and forgets a browser that no
// longer wants any.
func (s *Service) SendPush(ctx context.Context, sub store.PushSubscription, title, body, page string) error {
	if s.Push == nil {
		return errors.New("push notifications are off. The log says why")
	}
	if r := []rune(body); len(r) > 500 { // fits in a message, whatever the characters
		body = string(r[:500]) + "…"
	}
	b, err := json.Marshal(pushMessage{Title: title, Body: body, Page: page})
	if err != nil {
		return err
	}
	err = s.Push.Send(ctx, webpush.Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, b, pushSubject(s.Settings().Notify.SeerURL))
	if errors.Is(err, webpush.ErrGone) {
		_ = s.Store.DeletePush(ctx, sub.Endpoint, "")
	}
	return err
}

// pushSubject is how a push service could reach this server. They want an
// address, and refuse one that isn't on the internet.
func pushSubject(base string) string {
	if base, err := CleanURL(base); err == nil {
		if u, err := url.Parse(base); err == nil && u.Scheme == "https" && strings.Contains(u.Hostname(), ".") {
			return base
		}
	}
	return "mailto:seer@example.com"
}
