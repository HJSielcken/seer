package cast

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"strconv"
	"strings"
)

const service = "_googlecast._tcp.local"

const (
	typeA   = 1
	typePTR = 12
	typeTXT = 16
	typeSRV = 33
)

// question asks which Chromecasts there are, with the answer to seer alone
// instead of to the whole network.
func question() []byte {
	b := []byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, label := range strings.Split(service, ".") {
		b = append(b, byte(len(label)))
		b = append(b, label...)
	}
	b = append(b, 0)
	b = binary.BigEndian.AppendUint16(b, typePTR)
	return binary.BigEndian.AppendUint16(b, 0x8001)
}

var errDNS = errors.New("bad mDNS answer")

// dnsName reads a name that may point to an earlier one, and says where it ends.
func dnsName(b []byte, at int) (string, int, error) {
	var labels []string
	end := -1
	for jumps := 0; ; {
		if at >= len(b) {
			return "", 0, errDNS
		}
		n := int(b[at])
		switch {
		case n == 0:
			if end < 0 {
				end = at + 1
			}
			return strings.Join(labels, "."), end, nil
		case n&0xC0 == 0xC0:
			if at+1 >= len(b) || jumps > 20 {
				return "", 0, errDNS
			}
			if end < 0 {
				end = at + 2
			}
			at = (n&0x3F)<<8 | int(b[at+1])
			jumps++
		default:
			if at+1+n > len(b) || len(labels) > 60 {
				return "", 0, errDNS
			}
			labels = append(labels, string(b[at+1:at+1+n]))
			at += 1 + n
		}
	}
}

// parseAnswer gives the Chromecasts an mDNS answer from source tells about.
func parseAnswer(b []byte, source string) ([]Device, error) {
	if len(b) < 12 {
		return nil, errDNS
	}
	count := func(i int) int { return int(binary.BigEndian.Uint16(b[i:])) }
	at := 12
	for range count(4) {
		_, end, err := dnsName(b, at)
		if err != nil {
			return nil, err
		}
		at = end + 4
	}
	type srv struct {
		port   int
		target string
	}
	srvs, txts, hosts := map[string]srv{}, map[string]map[string]string{}, map[string]string{}
	for range count(6) + count(8) + count(10) {
		name, end, err := dnsName(b, at)
		if err != nil {
			return nil, err
		}
		if end+10 > len(b) {
			return nil, errDNS
		}
		kind, size := binary.BigEndian.Uint16(b[end:]), int(binary.BigEndian.Uint16(b[end+8:]))
		at = end + 10
		if at+size > len(b) {
			return nil, errDNS
		}
		data := b[at : at+size]
		name = strings.ToLower(name)
		switch {
		case kind == typeSRV && size > 6:
			target, _, err := dnsName(b, at+6)
			if err != nil {
				return nil, err
			}
			srvs[name] = srv{int(binary.BigEndian.Uint16(data[4:])), strings.ToLower(target)}
		case kind == typeTXT:
			values := map[string]string{}
			for len(data) > 0 {
				n := min(int(data[0]), len(data)-1)
				if k, v, ok := strings.Cut(string(data[1:1+n]), "="); ok {
					values[k] = v
				}
				data = data[1+n:]
			}
			txts[name] = values
		case kind == typeA && size == 4:
			hosts[name] = netip.AddrFrom4([4]byte(data)).String()
		}
		at += size
	}
	var out []Device
	for name, txt := range txts {
		if !strings.HasSuffix(name, service) {
			continue
		}
		d := Device{ID: cleanID(txt["id"]), Name: short(txt["fn"]), Model: short(txt["md"]), host: source, port: defaultPort}
		if d.ID == "" || d.Name == "" {
			continue
		}
		if s, ok := srvs[name]; ok {
			d.port = s.port
			if h := hosts[s.target]; h != "" {
				d.host = h
			}
		}
		// The first bit says it has a picture. A speaker or a group of them hasn't.
		can, _ := strconv.Atoi(txt["ca"])
		d.audio = can&1 == 0
		out = append(out, d)
	}
	return out, nil
}

func cleanID(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	return s[:min(len(s), 64)]
}

func short(s string) string {
	r := []rune(strings.TrimSpace(strings.ToValidUTF8(s, "")))
	return string(r[:min(len(r), 60)])
}
