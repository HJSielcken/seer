package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	EventWithdrawn = "withdrawn"
	EventGrabbed   = "grabbed"
	EventImported  = "imported"
	EventFailed    = "failed"
	EventRemoved   = "removed"
	EventSubtitle  = "subtitle"
	EventDeleted   = "deleted"
	EventUpgraded  = "upgraded"
	EventBroken    = "broken"    // something seer needs doesn't work
	EventSolved    = "solved"    // and works again
	EventWaiting   = "waiting"   // only in history
	EventCancelled = "cancelled" // only in history
	EventMoved     = "moved"     // only in history: a file went to another title
	EventProblem   = "problem"   // someone reported a problem with a title
	EventAnswered  = "answered"  // and got an answer
)

// EventKinds lists every kind, for the settings UI.
var EventKinds = []string{EventRequested, EventApproved, EventDeclined, EventWithdrawn, EventGrabbed, EventImported, EventFailed, EventRemoved, EventSubtitle, EventDeleted,
	EventUpgraded, EventBroken, EventSolved, EventProblem, EventAnswered}

var eventTitles = map[string]string{
	EventRequested: "Requested",
	EventApproved:  "Request approved",
	EventDeclined:  "Request declined",
	EventWithdrawn: "Request withdrawn",
	EventGrabbed:   "Download started",
	EventImported:  "Ready to watch",
	EventFailed:    "Download failed",
	EventRemoved:   "Download removed",
	EventSubtitle:  "Subtitle added",
	EventDeleted:   "Removed from library",
	EventUpgraded:  "New version added",
	EventBroken:    "Something broke",
	EventSolved:    "Works again",
	EventWaiting:   "Waiting for disk space",
	EventProblem:   "Problem reported",
	EventAnswered:  "Problem answered",
}

// RemoveFromLibrary takes a title out of the library and stops what is still
// coming in for it. Its files stay, so Jellyfin still has them: a sync doesn't
// bring the title back, adding it does.
func (s *Service) RemoveFromLibrary(ctx context.Context, id int64, by string) error {
	m, err := s.Store.Media(ctx, id)
	if err != nil {
		return err
	}
	if err := s.cancelDownloads(ctx, id, by); err != nil {
		return fmt.Errorf("%s stays in the library, because its download could not be cancelled: %w", m.Title, err)
	}
	if err := s.Store.KeepOut(ctx, m.Type, m.TMDBID); err != nil {
		return err
	}
	if err := s.Store.DeleteMedia(ctx, id, by); err != nil {
		return err
	}
	s.Removed(ctx, m, by)
	return nil
}

// Removed records that someone removed an item from the library. The
// event keeps the title; the media id no longer resolves.
func (s *Service) Removed(ctx context.Context, m store.Media, by string) {
	m.ID = 0 // gone, so history has nothing to link to
	s.event(ctx, EventDeleted, m, "by "+by, "Removed by "+by+".")
}

// event records detail in the history, and tells people and webhooks in the
// background. They get text, which can be empty when the title says it all.
func (s *Service) event(ctx context.Context, kind string, m store.Media, detail, text string) {
	s.tell(ctx, kind, m, detail, telling{text: text})
}

type byKey struct{}

// By marks what is done with ctx as the work of a user, who then gets no
// message about it.
func By(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, byKey{}, userID)
}

// doneBy is the user who does something with ctx right now, or empty. How a
// download ends and what breaks is news for everyone, also when it comes out
// because someone pressed a button.
func doneBy(ctx context.Context, kind string) string {
	switch kind {
	case EventImported, EventUpgraded, EventFailed, EventRemoved, EventBroken, EventSolved:
		return ""
	}
	id, _ := ctx.Value(byKey{}).(string)
	return id
}

// telling says who hears about an event, and what they get to read. The
// history has a line of its own.
type telling struct {
	text    string // what they read under the title
	pending int64  // the request that waits for approval: who can decide gets the choice in their email
	note    string // what someone wrote; everyone can read the history, so it isn't in there
	page    string // where links go; the title's page when empty
	only    string // the user it is about, instead of everyone who requested the title
	asked   bool   // that user wants this one, whatever they chose
	except  string // the user who did it; whoever ctx is By when empty
}

func (s *Service) tell(ctx context.Context, kind string, m store.Media, detail string, t telling) {
	if t.except == "" {
		t.except = doneBy(ctx, kind)
	}
	e := s.note(ctx, kind, m, detail)
	e.Detail = strings.TrimSpace(t.text + "\n" + t.note)
	n := s.Settings().Notify
	poster := ""
	if m.PosterPath != "" {
		poster = "https://image.tmdb.org/t/p/w342" + m.PosterPath
	}
	page, link := t.page, ""
	switch {
	case page != "":
	case e.MediaID != 0:
		page = "media/" + strconv.FormatInt(e.MediaID, 10)
	case kind == EventBroken || kind == EventSolved:
		page = "system"
	}
	if page != "" {
		link = SeerLink(n.SeerURL, page)
	}
	users := s.recipients(ctx, kind, e.MediaID, t)
	if n.Email.Enabled {
		own := ""
		if t.except != "" {
			if u, err := s.Store.User(ctx, t.except); err == nil {
				own = u.Email
			}
		}
		s.mailEvent(n, e, users, own, poster, link, t.pending)
	}
	s.pushEvent(ctx, e, users, page, t.pending)
	hooks := n.Webhooks
	if len(hooks) == 0 {
		return
	}
	go func() {
		for _, h := range hooks {
			if h.URL == "" || (len(h.Events) > 0 && !wantsKind(h.Events, kind)) {
				continue
			}
			cctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			if err := SendWebhook(cctx, h, e, poster, link); err != nil {
				s.Log.Warn("webhook", "name", h.Name, "err", err)
			} else {
				s.Log.Info("webhook sent", "name", h.Name, "about", e.Kind, "media", e.Title)
			}
			cancel()
		}
	}()
}

// note writes a line of history and tells nobody.
func (s *Service) note(ctx context.Context, kind string, m store.Media, detail string) store.Event {
	title := m.Title
	if m.Year > 0 {
		title = fmt.Sprintf("%s (%d)", m.Title, m.Year)
	}
	e := store.Event{At: s.Now().UTC(), Kind: kind, MediaID: m.ID, Title: title, Detail: detail}
	if err := s.Store.AddEvent(ctx, &e); err != nil {
		s.Log.Warn("history", "err", err)
	}
	return e
}

// wantsKind reports whether a list of chosen kinds has this one. Who hears
// about a problem also hears that it is over.
func wantsKind(kinds []string, kind string) bool {
	return slices.Contains(kinds, kind) || kind == EventSolved && slices.Contains(kinds, EventBroken)
}

// CleanURL tidies the public URL: no spaces or slashes at the end, and
// https when no scheme was typed. Empty stays empty.
func CleanURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("the public URL should look like https://seer.example.com")
	}
	return strings.TrimRight(raw, "/"), nil
}

// SeerLink is the address of a page of seer, such as "media/12", or empty
// without a public URL.
func SeerLink(base, page string) string {
	base, err := CleanURL(base)
	if err != nil || base == "" {
		return ""
	}
	return base + "/#/" + page
}

// SendWebhook posts one event in the webhook's format, with an optional link
// to its page in seer.
func SendWebhook(ctx context.Context, h config.Webhook, e store.Event, poster, link string) error {
	head, about := headline(e)
	text := strings.TrimSpace(about + "\n" + e.Detail)
	var (
		body []byte
		ct   = "application/json"
	)
	headers := map[string]string{}
	switch strings.ToLower(h.Format) {
	case "discord":
		embed := map[string]any{"title": subject(head, about), "description": e.Detail, "timestamp": e.At.Format(time.RFC3339)}
		if poster != "" {
			embed["thumbnail"] = map[string]string{"url": poster}
		}
		if link != "" {
			embed["url"] = link
		}
		body, _ = json.Marshal(map[string]any{"username": "seer", "embeds": []any{embed}})
	case "ntfy":
		body, ct = []byte(text), "text/plain; charset=utf-8"
		headers["Title"] = head
		headers["Click"] = link
		headers["Tags"] = map[string]string{EventImported: "tv", EventFailed: "warning", EventBroken: "warning", EventGrabbed: "arrow_down"}[e.Kind]
		if poster != "" {
			headers["Attach"] = poster
		}
		if h.Token != "" {
			headers["Authorization"] = "Bearer " + h.Token
		}
	case "gotify":
		msg := map[string]any{"title": head, "message": text, "priority": 5}
		if link != "" {
			msg["extras"] = map[string]any{"client::notification": map[string]any{"click": map[string]string{"url": link}}}
		}
		body, _ = json.Marshal(msg)
		if h.Token != "" {
			headers["X-Gotify-Key"] = h.Token
		}
	default:
		body, _ = json.Marshal(map[string]any{"event": e.Kind, "title": head, "media": e.Title, "mediaId": e.MediaID,
			"detail": e.Detail, "at": e.At, "poster": poster, "link": link})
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

// mailEvent emails an event to users and to the addresses in the settings,
// except own: the address of who did it.
func (s *Service) mailEvent(n config.Notify, e store.Event, users []store.User, own, poster, link string, pending int64) {
	seen := map[string]bool{}
	var deciders, others []string
	add := func(a string, decides bool) {
		a = strings.TrimSpace(a)
		if a != "" && !seen[strings.ToLower(a)] {
			seen[strings.ToLower(a)] = true
			if decides && pending != 0 {
				deciders = append(deciders, a)
			} else {
				others = append(others, a)
			}
		}
	}
	// Addresses in the email settings get everything they're set up for.
	if len(n.Email.To) > 0 && (len(n.Email.Events) == 0 || wantsKind(n.Email.Events, e.Kind)) {
		for _, a := range n.Email.To {
			if own == "" || !strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(own)) {
				add(a, true)
			}
		}
	}
	for _, u := range users {
		add(u.Email, u.Can(store.PermManageRequests))
	}
	head, about := headline(e)
	msg := Mail{Subject: subject(head, about), Kind: e.Kind, Title: about, Text: e.Detail, Poster: poster, Link: link}
	send := func(to []string, actions []MailAction) {
		if len(to) == 0 {
			return
		}
		msg := msg
		msg.To, msg.Actions = to, actions
		go func() {
			cctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			if err := SendMail(cctx, n.Email, msg); err != nil {
				s.Log.Warn("email", "err", err)
			}
		}()
	}
	send(others, nil)
	send(deciders, decideActions(n.SeerURL, pending))
}

// decideActions are the buttons to approve or decline a request. They open
// seer, which asks to confirm: mail programs and scanners follow links by
// themselves, so a link must not decide anything.
func decideActions(base string, id int64) []MailAction {
	q := "requests?%s=" + strconv.FormatInt(id, 10)
	approve := SeerLink(base, fmt.Sprintf(q, "approve"))
	if approve == "" {
		return nil
	}
	return []MailAction{{Label: "Approve", URL: approve}, {Label: "Decline", URL: SeerLink(base, fmt.Sprintf(q, "decline")), Danger: true}}
}
