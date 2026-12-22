package core

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/config"
)

// Mail is one notification email.
type Mail struct {
	To      []string
	Subject string
	Kind    string // optional event kind, shown as a label
	Title   string // heading of the HTML part; the subject when empty
	Text    string
	Poster  string // optional image URL for the HTML part
	Link    string // optional link to the item
	Actions []MailAction
}

// MailAction is a button in an email that opens a page of seer.
type MailAction struct {
	Label, URL string
	Danger     bool
}

// SendMail delivers a message over SMTP: implicit TLS with SMTPS, otherwise
// STARTTLS when the server offers it.
func SendMail(ctx context.Context, c config.Email, m Mail) error {
	if c.Host == "" || c.From == "" || len(m.To) == 0 {
		return errors.New("email needs a host, a from address and a recipient")
	}
	page, err := mailHTML(m)
	if err != nil {
		return err
	}
	from, err := mail.ParseAddress(c.From)
	if err != nil {
		return fmt.Errorf("from address: %w", err)
	}
	var rcpts []string
	for _, t := range m.To {
		a, err := mail.ParseAddress(strings.TrimSpace(t))
		if err != nil {
			return fmt.Errorf("recipient %q: %w", t, err)
		}
		rcpts = append(rcpts, a.Address)
	}
	port := c.Port
	if port == 0 {
		port = 587
		if c.SMTPS {
			port = 465
		}
	}
	addr := net.JoinHostPort(c.Host, strconv.Itoa(port))
	tlsConf := &tls.Config{ServerName: c.Host, InsecureSkipVerify: c.InsecureSkipVerify} //nolint:gosec // user's choice
	d := net.Dialer{Timeout: 20 * time.Second}
	var conn net.Conn
	if c.SMTPS {
		conn, err = (&tls.Dialer{NetDialer: &d, Config: tlsConf}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	}
	cl, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer cl.Close()
	if err := cl.Hello("seer"); err != nil {
		return err
	}
	if !c.SMTPS {
		if ok, _ := cl.Extension("STARTTLS"); ok {
			if err := cl.StartTLS(tlsConf); err != nil {
				return fmt.Errorf("starttls: %w", err)
			}
		}
	}
	if c.Username != "" {
		if ok, _ := cl.Extension("AUTH"); !ok {
			return errors.New("server does not offer authentication")
		}
		// PlainAuth refuses to send credentials unencrypted except to localhost.
		if err := cl.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return fmt.Errorf("login: %w", err)
		}
	}
	if err := cl.Mail(from.Address); err != nil {
		return err
	}
	for _, r := range rcpts {
		if err := cl.Rcpt(r); err != nil {
			return fmt.Errorf("recipient %s: %w", r, err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(buildMessage(from, rcpts, m, page)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}

func buildMessage(from *mail.Address, to []string, m Mail, page string) []byte {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	boundary := "seer-" + hex.EncodeToString(b)
	domain := "seer.local"
	if i := strings.LastIndex(from.Address, "@"); i >= 0 {
		domain = from.Address[i+1:]
	}
	var sb strings.Builder
	h := func(k, v string) { sb.WriteString(k + ": " + v + "\r\n") }
	h("From", from.String())
	h("To", strings.Join(to, ", "))
	h("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	h("Date", time.Now().Format(time.RFC1123Z))
	h("Message-ID", "<"+hex.EncodeToString(b)+"@"+domain+">")
	h("MIME-Version", "1.0")
	h("Content-Type", `multipart/alternative; boundary="`+boundary+`"`)
	sb.WriteString("\r\n")
	text := m.Text
	for i, a := range m.Actions {
		if i == 0 {
			text += "\n"
		}
		text += "\n" + a.Label + ": " + a.URL
	}
	if m.Link != "" {
		text += "\n\n" + m.Link
	}
	sb.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	sb.WriteString(crlf(text) + "\r\n")
	sb.WriteString("--" + boundary + "\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	sb.WriteString(crlf(page) + "\r\n")
	sb.WriteString("--" + boundary + "--\r\n")
	return []byte(sb.String())
}

// crlf normalises line endings; net/smtp does the dot-stuffing.
func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

//go:embed mail.html
var mailPage string

var mailTmpl = template.Must(template.New("mail").Parse(mailPage))

// mailTones colours an event's label as the website's tags; the others
// get the plain outlined one.
var mailTones = map[string]string{
	EventApproved: "yellow",
	EventImported: "yellow",
	EventSubtitle: "yellow",
	EventGrabbed:  "blue",
	EventUpgraded: "yellow",
	EventSolved:   "yellow",
	EventBroken:   "bad",
	EventDeclined: "bad",
	EventFailed:   "bad",
	EventProblem:  "bad",
	EventAnswered: "yellow",
}

// mailHTML draws the message in the website's style (web/src/style.css).
func mailHTML(m Mail) (string, error) {
	d := struct {
		Mail
		Status, Tone string
		Lines        []string
		Open         MailAction
	}{Mail: m, Open: MailAction{Label: "Open in seer", URL: m.Link}, Status: eventTitles[m.Kind], Tone: mailTones[m.Kind]}
	if d.Title == "" { // the subject says it all, so there is no label either
		d.Title, d.Status = m.Subject, ""
	}
	if d.Tone == "" {
		d.Tone = "plain"
	}
	for _, l := range strings.Split(m.Text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			d.Lines = append(d.Lines, l)
		}
	}
	var sb strings.Builder
	err := mailTmpl.Execute(&sb, d)
	return sb.String(), err
}
