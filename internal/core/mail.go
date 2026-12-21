package core

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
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
	Text    string
	Poster  string // optional image URL for the HTML part
	Link    string // optional link to the item
}

// SendMail delivers a message over SMTP: implicit TLS with SMTPS, otherwise
// STARTTLS when the server offers it.
func SendMail(ctx context.Context, c config.Email, m Mail) error {
	if c.Host == "" || c.From == "" || len(m.To) == 0 {
		return errors.New("email needs a host, a from address and a recipient")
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
	if _, err := w.Write(buildMessage(from, rcpts, m)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}

func buildMessage(from *mail.Address, to []string, m Mail) []byte {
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
	if m.Link != "" {
		text += "\n\n" + m.Link
	}
	sb.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	sb.WriteString(crlf(text) + "\r\n")
	sb.WriteString("--" + boundary + "\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	sb.WriteString(crlf(mailHTML(m)) + "\r\n")
	sb.WriteString("--" + boundary + "--\r\n")
	return []byte(sb.String())
}

// crlf normalises line endings; net/smtp does the dot-stuffing.
func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

func mailHTML(m Mail) string {
	var sb strings.Builder
	sb.WriteString(`<div style="font-family:system-ui,sans-serif;max-width:520px;color:#1b1f24">`)
	sb.WriteString(`<table cellpadding="0" cellspacing="0"><tr>`)
	if m.Poster != "" {
		sb.WriteString(`<td valign="top" style="padding-right:16px"><img src="` + html.EscapeString(m.Poster) + `" width="110" style="border-radius:6px" alt=""></td>`)
	}
	sb.WriteString(`<td valign="top"><h2 style="margin:0 0 8px;font-size:18px">` + html.EscapeString(m.Subject) + `</h2>`)
	for _, l := range strings.Split(m.Text, "\n") {
		sb.WriteString(`<p style="margin:0 0 6px;color:#444">` + html.EscapeString(l) + `</p>`)
	}
	if m.Link != "" {
		sb.WriteString(`<p style="margin-top:12px"><a href="` + html.EscapeString(m.Link) + `" style="color:#3b6fd8">Open in seer</a></p>`)
	}
	sb.WriteString(`</td></tr></table><p style="color:#999;font-size:12px;margin-top:20px">Sent by seer</p></div>`)
	return sb.String()
}
