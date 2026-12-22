// Package webpush sends notifications to browsers that asked for them: the
// message is encrypted for one browser (RFC 8291) and signed with seer's own
// key (VAPID, RFC 8292), then handed to the browser's push service.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// MaxPayload is what fits in the 4096 bytes every push service takes, after
// the header (86), the tag (16) and the padding mark (1).
const MaxPayload = 4096 - 86 - 16 - 1

// ErrGone means the browser no longer wants messages: forget the subscription.
var ErrGone = errors.New("the push subscription is gone")

var b64 = base64.RawURLEncoding

// Subscription is where one browser listens, as its PushManager gives it.
type Subscription struct {
	Endpoint string
	P256dh   string // the browser's public key
	Auth     string // its secret
}

// Client sends messages with one VAPID key.
type Client struct {
	HTTP *http.Client
	Now  func() time.Time

	key    *ecdsa.PrivateKey
	public string

	mu     sync.Mutex
	tokens map[string]token // per push service
}

type token struct {
	value string
	until time.Time
}

// Open reads the VAPID key from the data folder, or makes it on first use.
// Browsers tie their subscription to this key, so it has to stay the same.
func Open(dir string) (*Client, error) {
	path := filepath.Join(dir, "vapid.pem")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if b, err = newKey(); err != nil {
			return nil, err
		}
		if err := writeKey(path, b); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, fmt.Errorf("%s is not a PEM file", path)
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	key, ok := k.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, fmt.Errorf("%s is not a P-256 key", path)
	}
	return New(key)
}

func newKey() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

// writeKey never leaves half a key behind, which would stop push for good.
func writeKey(path string, b []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// New makes a client that only connects to public addresses.
func New(key *ecdsa.PrivateKey) (*Client, error) {
	pub, err := key.PublicKey.ECDH()
	if err != nil {
		return nil, err
	}
	return &Client{HTTP: publicOnly(), Now: time.Now, key: key, public: b64.EncodeToString(pub.Bytes()), tokens: map[string]token{}}, nil
}

// PublicKey is what the browser needs to subscribe.
func (c *Client) PublicKey() string { return c.public }

// publicOnly is an HTTP client for addresses that a user's browser gave us.
// Whatever the name resolves to is checked when connecting, so a name can't
// point at the home network, and redirects aren't followed.
func publicOnly() *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if !publicAddr(ap.Addr()) {
			return fmt.Errorf("%s is not a public address", ap.Addr())
		}
		return nil
	}}
	return &http.Client{
		Timeout:       20 * time.Second,
		Transport:     &http.Transport{DialContext: d.DialContext, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: time.Minute, MaxIdleConnsPerHost: 2},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Ranges that are not on the internet, or that wrap an IPv4 address, besides
// the ones netip knows.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/96"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"), netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("fec0::/10"),
}

func publicAddr(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Check tells whether a subscription can be used: an https address on the
// normal port that isn't a private one, and keys of the right kind.
func Check(s Subscription) error {
	u, err := url.Parse(s.Endpoint)
	if err != nil || len(s.Endpoint) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return errors.New("that is not the address of a push service")
	}
	if a, err := netip.ParseAddr(u.Hostname()); (err == nil && !publicAddr(a)) || strings.EqualFold(u.Hostname(), "localhost") {
		return errors.New("that is not the address of a push service")
	}
	_, _, err = s.keys()
	return err
}

func (s Subscription) keys() (*ecdh.PublicKey, []byte, error) {
	raw, err := decode(s.P256dh)
	if err != nil {
		return nil, nil, errors.New("bad p256dh key")
	}
	pub, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, nil, errors.New("bad p256dh key")
	}
	auth, err := decode(s.Auth)
	if err != nil || len(auth) != 16 {
		return nil, nil, errors.New("bad auth secret")
	}
	return pub, auth, nil
}

func decode(s string) ([]byte, error) { return b64.DecodeString(strings.TrimRight(s, "=")) }

// Send delivers payload to one browser. subject is how the push service can
// reach whoever runs this server: an https or mailto address.
func (c *Client) Send(ctx context.Context, s Subscription, payload []byte, subject string) error {
	if err := Check(s); err != nil {
		return err
	}
	body, err := encrypt(s, payload)
	if err != nil {
		return err
	}
	u, _ := url.Parse(s.Endpoint)
	jwt, err := c.token("https://"+u.Host, subject)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(int((48 * time.Hour).Seconds())))
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+c.public)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	why, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	switch {
	case resp.StatusCode == http.StatusNotFound, resp.StatusCode == http.StatusGone:
		return ErrGone
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("%s: HTTP %d %s", u.Host, resp.StatusCode, strings.TrimSpace(string(why)))
	}
	return nil
}

// token signs who we are for one push service. Apple asks not to make a new
// one more than once an hour, and none may last over a day.
func (c *Client) token(audience, subject string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.Now()
	if t, ok := c.tokens[audience+" "+subject]; ok && now.Before(t.until) {
		return t.value, nil
	}
	claims, err := json.Marshal(map[string]any{"aud": audience, "exp": now.Add(12 * time.Hour).Unix(), "sub": subject})
	if err != nil {
		return "", err
	}
	head := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(head))
	r, s, err := ecdsa.Sign(rand.Reader, c.key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	t := token{value: head + "." + b64.EncodeToString(sig), until: now.Add(6 * time.Hour)}
	if len(c.tokens) > 100 {
		clear(c.tokens)
	}
	c.tokens[audience+" "+subject] = t
	return t.value, nil
}

func encrypt(s Subscription, plain []byte) ([]byte, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return seal(s, plain, key, salt)
}

// seal is encrypt with a given key and salt, so it can be checked against the
// example in RFC 8291.
func seal(s Subscription, plain []byte, key *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(plain) > MaxPayload {
		return nil, errors.New("the message is too long")
	}
	browser, auth, err := s.keys()
	if err != nil {
		return nil, err
	}
	shared, err := key.ECDH(browser)
	if err != nil {
		return nil, err
	}
	own := key.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(browser.Bytes())+string(own), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// RFC 8188: salt, record size, key length, key, and one record that ends in 2.
	out := binary.BigEndian.AppendUint32(append([]byte{}, salt...), 4096)
	out = append(append(out, byte(len(own))), own...)
	return gcm.Seal(out, nonce, append(append([]byte{}, plain...), 2), nil), nil
}
