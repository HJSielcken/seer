// Package cast finds the Chromecasts in the network and plays videos on them,
// from the server. A browser that can't cast itself, such as Firefox, can use
// them this way.
package cast

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultPort = 8009
	findEvery   = 30 * time.Second
	forgetAfter = 100 * time.Second // a few questions without an answer
)

// Device is a Chromecast, or a TV with Google Cast in it.
type Device struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`

	host  string
	port  int
	audio bool // no screen
	bare  bool // it only took a connection, so nothing else is known
	seen  time.Time
}

// Address is where the device is.
func (d Device) Address() string { return net.JoinHostPort(d.host, strconv.Itoa(d.port)) }

// Host is the address without the port.
func (d Device) Host() string { return d.host }

// At is a device at an address, for one that was used before.
func (d Device) At(host string, port int) Device { d.host, d.port = host, port; return d }

// Port is the port it listens on.
func (d Device) Port() int { return d.port }

// Finder looks for Chromecasts: with a question to the whole network, which
// only gets there when seer is in the network of the server itself
// (network_mode: host), and at the addresses in the settings, which works from
// any container.
type Finder struct {
	Log *slog.Logger
	// Addresses are the ones in the settings: "host" or "host:port".
	Addresses func() []string
	// Enabled says whether to look at all.
	Enabled func() bool

	mu    sync.Mutex
	found map[string]Device
	kick  chan struct{}
	once  sync.Once
}

func (f *Finder) init() {
	f.once.Do(func() { f.found, f.kick = map[string]Device{}, make(chan struct{}, 1) })
}

// Look asks again now, for when the settings changed.
func (f *Finder) Look() {
	f.init()
	select {
	case f.kick <- struct{}{}:
	default:
	}
}

// Devices are those with a screen that answered lately, by name.
func (f *Finder) Devices() []Device {
	f.init()
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []Device{}
	for _, d := range f.found {
		if !d.audio && time.Since(d.seen) < forgetAfter {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b Device) int {
		return strings.Compare(strings.ToLower(a.Name)+a.ID, strings.ToLower(b.Name)+b.ID)
	})
	return out
}

// Device finds one by its id.
func (f *Finder) Device(id string) (Device, bool) {
	list := f.Devices()
	i := slices.IndexFunc(list, func(d Device) bool { return d.ID == id })
	if i < 0 {
		return Device{}, false
	}
	return list[i], true
}

func (f *Finder) remember(d Device) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, old := range f.found {
		// Too busy to answer this time: a speaker must not become a TV by that.
		if d.bare && !old.bare && old.host == d.host && old.port == d.port {
			d = old
			break
		}
	}
	d.seen = time.Now()
	for id, old := range f.found {
		// The same one under another id: known by its address before it said more.
		if id != d.ID && old.host == d.host && old.port == d.port {
			delete(f.found, id)
		}
	}
	if _, known := f.found[d.ID]; !known {
		f.Log.Info("found a Chromecast", "name", d.Name, "model", d.Model, "address", d.Address(), "screen", !d.audio)
	}
	f.found[d.ID] = d
}

// answered tells whether the device at host said something since t.
func (f *Finder) answered(host string, t time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, d := range f.found {
		if d.host == host && d.seen.After(t) {
			return true
		}
	}
	return false
}

// Run looks for Chromecasts until ctx ends.
func (f *Finder) Run(ctx context.Context) {
	f.init()
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		f.Log.Warn("can't look for Chromecasts", "err", err)
		return
	}
	go func() { <-ctx.Done(); conn.Close() }()
	go f.listen(ctx, conn)
	tick := time.NewTicker(findEvery)
	defer tick.Stop()
	for {
		if f.Enabled() {
			f.ask(ctx, conn)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-f.kick:
		}
	}
}

func (f *Finder) listen(ctx context.Context, conn net.PacketConn) {
	b := make([]byte, 9000)
	for {
		n, from, err := conn.ReadFrom(b)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			time.Sleep(time.Second)
			continue
		}
		devices, err := parseAnswer(b[:n], from.(*net.UDPAddr).IP.String())
		if err != nil {
			f.Log.Debug("mDNS answer", "from", from, "err", err)
		}
		for _, d := range devices {
			f.remember(d)
		}
	}
}

func (f *Finder) ask(ctx context.Context, conn net.PacketConn) {
	start := time.Now()
	q := question()
	// Without a network this fails, and the addresses may still work.
	_, _ = conn.WriteTo(q, &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353})
	for _, a := range f.Addresses() {
		host, port, ok := SplitAddress(a)
		if !ok {
			continue
		}
		go func() {
			if ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host); err == nil && len(ips) > 0 {
				host = ips[0].String()
			}
			if ip := net.ParseIP(host); ip != nil {
				_, _ = conn.WriteTo(q, &net.UDPAddr{IP: ip, Port: 5353})
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			if f.answered(host, start) {
				return
			}
			if d, ok := setupPage(ctx, host, port); ok {
				f.remember(d)
			}
		}()
	}
}

// SplitAddress reads "host" or "host:port".
func SplitAddress(a string) (string, int, bool) {
	a = strings.TrimSpace(a)
	host, port, err := net.SplitHostPort(a)
	if err != nil {
		return a, defaultPort, a != "" && !strings.ContainsAny(a, "/ :")
	}
	n, err := strconv.Atoi(port)
	return host, n, err == nil && n > 0 && n < 65536 && host != ""
}

// setupPage asks a device that doesn't answer over mDNS for its name. One
// that only accepts a connection is listed by its address.
func setupPage(ctx context.Context, host string, port int) (Device, bool) {
	d := Device{ID: "ip" + cleanID(strings.ReplaceAll(host, ".", "x")), Name: host, host: host, port: port}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var info struct {
		Name   string `json:"name"`
		UDN    string `json:"ssdp_udn"`
		Device struct {
			UDN   string `json:"ssdp_udn"`
			Model string `json:"model_name"`
			Can   struct {
				Display *bool `json:"display_supported"`
			} `json:"capabilities"`
		} `json:"device_info"`
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, "8008")+"/setup/eureka_info?params=name,device_info", nil)
	if err != nil {
		return d, false
	}
	if resp, err := http.DefaultClient.Do(req); err == nil {
		err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info)
		resp.Body.Close()
		if err == nil && info.Name != "" {
			d.Name, d.Model = short(info.Name), short(info.Device.Model)
			if id := cleanID(cmp.Or(info.Device.UDN, info.UDN)); id != "" {
				d.ID = id
			}
			d.audio = info.Device.Can.Display != nil && !*info.Device.Can.Display
			return d, true
		}
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", d.Address())
	if err != nil {
		return d, false
	}
	conn.Close()
	d.bare = true
	return d, true
}
