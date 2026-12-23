package relay

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// left is how much seer says it still needs. The real size isn't known yet,
// and with 0 a tracker leaves out the peers that are complete.
const left = 1 << 30

// port is what seer says it listens on. It doesn't, but trackers want one.
const port = 6881

var trackerClient = &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: dialer.DialContext}}

// Trackers are the trackers in a magnet link.
func Trackers(magnet string) []string {
	u, err := url.Parse(magnet)
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range u.Query()["tr"] {
		if len(out) < 20 && (strings.HasPrefix(t, "udp://") || strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://")) {
			out = append(out, t)
		}
	}
	return out
}

func announce(ctx context.Context, tracker string, hash, id [20]byte) ([]netip.AddrPort, error) {
	u, err := url.Parse(tracker)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "udp" {
		return announceUDP(ctx, u.Host, hash, id)
	}
	return announceHTTP(ctx, u, hash, id)
}

// announceUDP is BEP 15: first a connection id, then the question.
func announceUDP(ctx context.Context, host string, hash, id [20]byte) ([]netip.AddrPort, error) {
	c, err := dialer.DialContext(ctx, "udp", host)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	ask := func(req []byte, action uint32) ([]byte, error) {
		buf := make([]byte, 4096)
		var err error
		for _, wait := range []time.Duration{3 * time.Second, 6 * time.Second} { // UDP can get lost
			if _, err = c.Write(req); err != nil {
				return nil, err
			}
			_ = c.SetReadDeadline(time.Now().Add(wait))
			var n int
			if n, err = c.Read(buf); err != nil {
				continue
			}
			if n < 8 || !bytes.Equal(buf[4:8], req[12:16]) || binary.BigEndian.Uint32(buf) != action {
				return nil, errors.New("the tracker says no")
			}
			return buf[8:n], nil
		}
		return nil, err
	}
	req := binary.BigEndian.AppendUint64(nil, 0x41727101980)
	req = binary.BigEndian.AppendUint32(req, 0)
	req = binary.BigEndian.AppendUint32(req, rand.Uint32())
	conn, err := ask(req, 0)
	if err != nil {
		return nil, err
	}
	if len(conn) < 8 {
		return nil, errors.New("the tracker's answer is too short")
	}
	req = append([]byte{}, conn[:8]...)
	req = binary.BigEndian.AppendUint32(req, 1)
	req = binary.BigEndian.AppendUint32(req, rand.Uint32())
	req = append(append(req, hash[:]...), id[:]...)
	req = binary.BigEndian.AppendUint64(req, 0) // downloaded
	req = binary.BigEndian.AppendUint64(req, left)
	req = binary.BigEndian.AppendUint64(req, 0) // uploaded
	req = binary.BigEndian.AppendUint32(req, 2) // started
	req = binary.BigEndian.AppendUint32(req, 0) // the address this comes from
	req = binary.BigEndian.AppendUint32(req, rand.Uint32())
	req = binary.BigEndian.AppendUint32(req, 100) // peers wanted
	req = binary.BigEndian.AppendUint16(req, port)
	got, err := ask(req, 1)
	if err != nil {
		return nil, err
	}
	if len(got) < 12 {
		return nil, errors.New("the tracker's answer is too short")
	}
	return compact(got[12:], strings.HasPrefix(c.RemoteAddr().String(), "[")), nil
}

func announceHTTP(ctx context.Context, u *url.URL, hash, id [20]byte) ([]netip.AddrPort, error) {
	q := fmt.Sprintf("info_hash=%s&peer_id=%s&port=%d&uploaded=0&downloaded=0&left=%d&compact=1&numwant=100&event=started",
		url.QueryEscape(string(hash[:])), url.QueryEscape(string(id[:])), port, left)
	if u.RawQuery != "" {
		q = u.RawQuery + "&" + q
	}
	ask := *u
	ask.RawQuery = strings.ReplaceAll(q, "+", "%20")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ask.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := trackerClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	out := append(compact(text(body, "5:peers"), false), compact(text(body, "6:peers6"), true)...)
	if out == nil {
		return nil, fmt.Errorf("no peers from the tracker (%s)", resp.Status)
	}
	return out, nil
}

// text is the string after key in a bencoded answer.
func text(body []byte, key string) []byte {
	_, rest, ok := bytes.Cut(body, []byte(key))
	if !ok {
		return nil
	}
	size, rest, ok := bytes.Cut(rest, []byte(":"))
	n, err := strconv.Atoi(string(size))
	if !ok || err != nil || n < 0 || n > len(rest) {
		return nil
	}
	return rest[:n]
}

// compact reads addresses of 4 or 16 bytes with a port of 2.
func compact(b []byte, v6 bool) []netip.AddrPort {
	size := 6
	if v6 {
		size = 18
	}
	var out []netip.AddrPort
	for ; len(b) >= size; b = b[size:] {
		a, _ := netip.AddrFromSlice(b[:size-2])
		if p := binary.BigEndian.Uint16(b[size-2:]); p > 0 && public(a) {
			out = append(out, netip.AddrPortFrom(a, p))
		}
	}
	return out
}
