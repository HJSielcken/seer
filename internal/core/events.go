package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
)

// Event kinds written to history and sent to webhooks.
const (
	EventRequested = "requested"
	EventApproved  = "approved"
	EventDeclined  = "declined"
	EventGrabbed   = "grabbed"
	EventImported  = "imported"
	EventFailed    = "failed"
	EventRemoved   = "removed"
	EventSubtitle  = "subtitle"
	EventDeleted   = "deleted"
)

// EventKinds lists every kind, for the settings UI.
var EventKinds = []string{EventRequested, EventApproved, EventDeclined, EventGrabbed, EventImported, EventFailed, EventRemoved, EventSubtitle, EventDeleted}

var eventTitles = map[string]string{
	EventRequested: "Requested",
	EventApproved:  "Request approved",
	EventDeclined:  "Request declined",
	EventGrabbed:   "Downloading",
	EventImported:  "Ready to watch",
	EventFailed:    "Download failed",
	EventRemoved:   "Download removed",
	EventSubtitle:  "Subtitle added",
	EventDeleted:   "Removed from library",
}

// Removed records that someone removed an item from the library. The
// event keeps the title; the media id no longer resolves.
func (s *Service) Removed(ctx context.Context, m store.Media, by string) {
	s.event(ctx, EventDeleted, m, "by "+by)
}

// event records history and notifies webhooks in the background.
func (s *Service) event(ctx context.Context, kind string, m store.Media, detail string) {
	title := m.Title
	if m.Year > 0 {
		title = fmt.Sprintf("%s (%d)", m.Title, m.Year)
	}
	e := store.Event{At: s.Now().UTC(), Kind: kind, MediaID: m.ID, Title: title, Detail: detail}
	if err := s.Store.AddEvent(ctx, &e); err != nil {
		s.Log.Warn("history", "err", err)
	}
	n := s.Settings().Notify
	poster := ""
	if m.PosterPath != "" {
		poster = "https://image.tmdb.org/t/p/w342" + m.PosterPath
	}
	if n.Email.Enabled {
		s.mailEvent(ctx, n, e, poster)
	}
	hooks := n.Webhooks
	if len(hooks) == 0 {
		return
	}
	go func() {
		for _, h := range hooks {
			if h.URL == "" || (len(h.Events) > 0 && !slices.Contains(h.Events, kind)) {
				continue
			}
			cctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			if err := SendWebhook(cctx, h, e, poster); err != nil {
				s.Log.Warn("webhook", "name", h.Name, "err", err)
			}
			cancel()
		}
	}()
}

// SendWebhook posts one event in the webhook's format.
func SendWebhook(ctx context.Context, h config.Webhook, e store.Event, poster string) error {
	head := eventTitles[e.Kind]
	if head == "" {
		head = e.Kind
	}
	text := e.Title
	if e.Detail != "" {
		text += "\n" + e.Detail
	}
	var (
		body []byte
		ct   = "application/json"
	)
	headers := map[string]string{}
	switch strings.ToLower(h.Format) {
	case "discord":
		embed := map[string]any{"title": head + ": " + e.Title, "description": e.Detail, "timestamp": e.At.Format(time.RFC3339)}
		if poster != "" {
			embed["thumbnail"] = map[string]string{"url": poster}
		}
		body, _ = json.Marshal(map[string]any{"username": "seer", "embeds": []any{embed}})
	case "ntfy":
		body, ct = []byte(text), "text/plain; charset=utf-8"
		headers["Title"] = head
		headers["Tags"] = map[string]string{EventImported: "tv", EventFailed: "warning", EventGrabbed: "arrow_down"}[e.Kind]
		if poster != "" {
			headers["Attach"] = poster
		}
		if h.Token != "" {
			headers["Authorization"] = "Bearer " + h.Token
		}
	case "gotify":
		body, _ = json.Marshal(map[string]any{"title": head, "message": text, "priority": 5})
		if h.Token != "" {
			headers["X-Gotify-Key"] = h.Token
		}
	default:
		body, _ = json.Marshal(map[string]any{"event": e.Kind, "title": head, "media": e.Title, "mediaId": e.MediaID,
			"detail": e.Detail, "at": e.At, "poster": poster})
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", ct)
	req.Header.Set("User-Agent", "seer")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s: HTTP %d", h.URL, resp.StatusCode)
	}
	return nil
}

// userEvents are mailed to the people who requested the item.
var userEvents = map[string]bool{EventApproved: true, EventDeclined: true, EventImported: true}

func (s *Service) mailEvent(ctx context.Context, n config.Notify, e store.Event, poster string) {
	seen := map[string]bool{}
	var to []string
	add := func(a string) {
		a = strings.TrimSpace(a)
		if a != "" && !seen[strings.ToLower(a)] {
			seen[strings.ToLower(a)] = true
			to = append(to, a)
		}
	}
	if len(n.Email.Events) == 0 || slices.Contains(n.Email.Events, e.Kind) {
		for _, a := range n.Email.To {
			add(a)
		}
	}
	if userEvents[e.Kind] && e.MediaID != 0 {
		emails, _ := s.Store.RequesterEmails(ctx, e.MediaID)
		for _, a := range emails {
			add(a)
		}
	}
	if len(to) == 0 {
		return
	}
	head := eventTitles[e.Kind]
	link := ""
	if n.SeerURL != "" && e.MediaID != 0 {
		link = strings.TrimRight(n.SeerURL, "/") + "/#/media/" + strconv.FormatInt(e.MediaID, 10)
	}
	msg := Mail{To: to, Subject: head + ": " + e.Title, Text: e.Detail, Poster: poster, Link: link}
	go func() {
		cctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := SendMail(cctx, n.Email, msg); err != nil {
			s.Log.Warn("email", "err", err)
		}
	}()
}
