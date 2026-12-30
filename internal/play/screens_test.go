package play

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

func TestNameOfTheScreen(t *testing.T) {
	was := lookupAddr
	defer func() { lookupAddr = was }()
	lookupAddr = func(_ context.Context, a string) ([]string, error) {
		if a == "192.168.77.20" {
			return []string{"192-168-77-20.lan.", "harmen-pc.lan."}, nil
		}
		return nil, errors.New("no such host")
	}
	l := newLab(t, nil)
	for _, c := range []struct {
		r        Request
		kind, on string
	}{
		{Request{Device: Device{Name: "Firefox on Linux"}, From: From{"a", "192.168.77.20"}}, Browser, "harmen-pc"},
		{Request{Device: Device{Name: "Chrome on Windows"}, From: From{"b", "192.168.77.21"}}, Browser, "Windows"},
		{Request{Device: Device{Name: "Safari on iPhone"}, From: From{"b", "203.0.113.9"}}, Browser, "iPhone"},
		{Request{Device: Device{Name: "Firefox"}}, Browser, ""},
		{Request{Device: Device{Name: "Pixel 9"}, App: true, From: From{"c", "192.168.77.20"}}, Android, "Pixel 9"},
		{Request{Device: Device{Name: "LG TV", OpenLink: true}}, WebOS, "LG TV"},
		{Request{Device: Device{Name: "harmen-laptop", OpenLink: true, Kind: Desktop, Mpv: true}, From: From{"d", "192.168.77.20"}}, Desktop, "harmen-laptop"},
	} {
		c.r.MediaID = l.film
		p, err := l.Start(context.Background(), kid, c.r)
		if err != nil {
			t.Fatal(err)
		}
		find := func(asks From) Watching {
			for _, w := range l.Watching(asks) {
				if w.ID == p.ID[:16] {
					return w
				}
			}
			t.Fatal("it isn't in the list")
			return Watching{}
		}
		until(t, c.kind+" on "+c.on, func() bool { w := find(From{}); return w.Kind == c.kind && w.On == c.on })
		if find(From{Session: "other"}).Here || find(From{}).Here || c.r.From.Session != "" && !find(c.r.From).Here {
			t.Errorf("%s: only the device itself is here", c.r.Device.Name)
		}
	}
}

func TestHostName(t *testing.T) {
	a := netip.MustParseAddr("192.168.1.20")
	for name, want := range map[string]string{"harmen-pc.lan.": "harmen-pc", "Laptop.": "Laptop", "192-168-1-20.lan.": "",
		"ip-192-168-1-20.home.": "", "localhost.": "", "20.1.168.192.in-addr.arpa.": "", "": ""} {
		if got := hostName(name, a); got != want {
			t.Errorf("%q = %q, want %q", name, got, want)
		}
	}
}
