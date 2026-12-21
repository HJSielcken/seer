package core

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
)

// fakeSMTP accepts one message without TLS or auth and returns its data.
func fakeSMTP(t *testing.T) (port int, got chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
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
	}()
	return ln.Addr().(*net.TCPAddr).Port, got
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
