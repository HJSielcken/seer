package play

import (
	"bufio"
	"cmp"
	"context"
	"encoding/hex"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"
)

// The kinds of devices that play. The apps have a word for each.
const (
	Android    = "android"
	Browser    = "browser"
	Desktop    = "desktop" // the app for Linux
	WebOS      = "webos"
	Chromecast = "chromecast"
)

// From is where a call comes from.
type From struct {
	Session string // of who is signed in there, which is another one on every device
	Address string // "" when unknown
}

// kind is what plays s, when that isn't a TV that somebody chose.
func (s *session) kind() string {
	switch {
	case s.TV != "":
		return Chromecast
	case s.Screen.Kind == Desktop:
		return Desktop
	case s.Screen.OpenLink:
		return WebOS
	case s.App:
		return Android
	}
	return Browser
}

// screenName is what to call the device of s: the name of a phone, or of a
// computer when the network knows it, and else its system. s is locked.
func (p *Player) screenName(s *session) string {
	name := s.Screen.name()
	switch s.kind() {
	case WebOS:
		if t, ok := p.lg.at(s.from.Address, ""); ok {
			if d, ok := p.castAt(t.Host); ok && d.Name != t.Host {
				return d.Name
			}
			return cmp.Or(t.Model, name)
		}
	case Browser:
		if s.host != "" {
			return s.host
		}
		_, name, _ = strings.Cut(name, " on ") // "Firefox on Linux"
	}
	return name
}

// lookupAddr asks the DNS server, which at home mostly is the router.
var lookupAddr = net.DefaultResolver.LookupAddr

// nameHost looks for the name of the computer that plays s.
func (p *Player) nameHost(s *session) {
	p.hostOf(s.from.Address, func(host string) { s.mu.Lock(); s.host = host; s.mu.Unlock() })
}

// onHost is "Firefox on harmen-pc" for "Firefox on Linux".
func onHost(name, host string) string {
	browser, _, _ := strings.Cut(name, " on ")
	return cmp.Or(browser, "Browser") + " on " + host
}

// hostOf looks for the name of the computer at an address.
func (p *Player) hostOf(address string, found func(string)) {
	a, err := netip.ParseAddr(address)
	// The gateway of a container stands for everybody outside it.
	if err != nil || !a.IsPrivate() || slices.Contains(gateways(), a) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	names, err := lookupAddr(ctx, a.String())
	if err != nil {
		p.Log.Debug("no host name", "address", a, "err", err)
		return
	}
	for _, n := range names {
		if n = hostName(n, a); n != "" {
			found(n)
			return
		}
	}
}

// hostName is the first part of a name from DNS, or "" when it only repeats the
// address, as some routers do: "192-168-1-20.lan".
func hostName(name string, a netip.Addr) string {
	name, _, _ = strings.Cut(strings.TrimSpace(name), ".")
	digits := func(x string) string { return strings.NewReplacer(".", "", "-", "", ":", "").Replace(x) }
	if name == "" || strings.EqualFold(name, "localhost") || strings.Contains(digits(name), digits(a.String())) || strings.Trim(name, "0123456789") == "" {
		return ""
	}
	return Device{Name: name}.name()
}

// gateways are the ways out of the server's network, or the container's.
func gateways() []netip.Addr {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return nil
	}
	defer f.Close()
	out := []netip.Addr{}
	for lines := bufio.NewScanner(f); lines.Scan(); {
		// Interface, destination and gateway, the last two backwards in hex.
		if w := strings.Fields(lines.Text()); len(w) > 2 && w[1] == "00000000" {
			if b, err := hex.DecodeString(w[2]); err == nil && len(b) == 4 {
				slices.Reverse(b)
				a, _ := netip.AddrFromSlice(b)
				out = append(out, a)
			}
		}
	}
	return out
}
