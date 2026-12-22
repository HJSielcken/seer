package webpush

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The example of RFC 8291, section 5 and appendix A.
var example = Subscription{
	Endpoint: "https://push.example.net/push/JzLQ3raZJfFBR0aqvOMsLrt54w4rJUsV",
	P256dh:   "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
	Auth:     "BTBZMqHH6r4Tts7J_aSIgg",
}

func TestEncryptExample(t *testing.T) {
	raw, _ := decode("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")
	key, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	salt, _ := decode("DGv6ra1nlYgDCS1FRnbzlw")
	got, err := seal(example, []byte("When I grow up, I want to be a watermelon"), key, salt)
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_" +
		"yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Errorf("got  %s\nwant %s", b64.EncodeToString(got), want)
	}
	if _, err := seal(example, make([]byte, MaxPayload), key, salt); err != nil {
		t.Error(err)
	}
	if _, err := seal(example, make([]byte, MaxPayload+1), key, salt); err == nil {
		t.Error("a message that doesn't fit was accepted")
	}
}

func TestCheck(t *testing.T) {
	if err := Check(example); err != nil {
		t.Error(err)
	}
	for _, e := range []string{"", "http://push.example.net/x", "https://", "https://localhost/x", "https://127.0.0.1/x", "https://192.168.1.4/x",
		"https://[::1]/x", "https://[fd00::1]/x", "https://[::ffff:10.0.0.1]/x", "https://a:b@push.example.net/", "https://push.example.net:8443/x", "file:///etc/passwd"} {
		s := example
		s.Endpoint = e
		if Check(s) == nil {
			t.Errorf("%q was accepted", e)
		}
	}
	for _, s := range []Subscription{{example.Endpoint, "nonsense", example.Auth}, {example.Endpoint, example.P256dh, "AAAA"}} {
		if Check(s) == nil {
			t.Errorf("%+v was accepted", s)
		}
	}
}

func TestPublicAddr(t *testing.T) {
	for a, want := range map[string]bool{
		"17.188.1.1": true, "2a00:1450:4001:80b::200a": true,
		"10.0.0.1": false, "172.16.3.4": false, "192.168.0.2": false, "127.0.0.1": false, "169.254.169.254": false, "100.100.1.1": false,
		"0.0.0.0": false, "224.0.0.1": false, "255.255.255.255": false, "::1": false, "fe80::1": false, "fd12::1": false, "::ffff:192.168.0.2": false,
		"64:ff9b::a00:1": false, "2002:a00:1::": false, "::": false,
	} {
		if got := publicAddr(netip.MustParseAddr(a)); got != want {
			t.Errorf("%s: %v", a, got)
		}
	}
}

// A name that points at this machine is refused when connecting.
func TestDialsOnlyPublic(t *testing.T) {
	if _, err := publicOnly().Get("https://localhost:1/"); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Errorf("err = %v", err)
	}
}

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSend(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "vapid.pem")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v, %v", fi, err)
	}
	if again, err := Open(dir); err != nil || again.PublicKey() != c.PublicKey() {
		t.Errorf("the key changed after a restart: %v", err)
	}
	status := 201
	var last *http.Request
	c.HTTP = &http.Client{Transport: trip(func(r *http.Request) (*http.Response, error) {
		last = r
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("why")), Header: http.Header{}}, nil
	})}
	if err := c.Send(context.Background(), example, []byte("hi"), "mailto:a@example.com"); err != nil {
		t.Fatal(err)
	}
	auth := last.Header.Get("Authorization")
	jwt, k, ok := strings.Cut(strings.TrimPrefix(auth, "vapid t="), ", k=")
	if !ok || k != c.PublicKey() || last.Header.Get("Content-Encoding") != "aes128gcm" || last.Header.Get("TTL") == "" {
		t.Fatalf("headers: %v", last.Header)
	}
	parts := strings.Split(jwt, ".")
	sig, _ := decode(parts[2])
	raw, _ := decode(k)
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(raw[1:33]), Y: new(big.Int).SetBytes(raw[33:])}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("the signature doesn't fit")
	}
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	b, _ := decode(parts[1])
	_ = json.Unmarshal(b, &claims)
	if left := time.Until(time.Unix(claims.Exp, 0)); claims.Aud != "https://push.example.net" || claims.Sub != "mailto:a@example.com" || left <= 0 || left > 24*time.Hour {
		t.Errorf("claims: %+v", claims)
	}
	if err := c.Send(context.Background(), example, []byte("hi"), "mailto:a@example.com"); err != nil || last.Header.Get("Authorization") != auth {
		t.Errorf("the token isn't reused: %v", err)
	}
	for _, s := range []int{404, 410} {
		status = s
		if err := c.Send(context.Background(), example, []byte("hi"), "mailto:a@example.com"); !errors.Is(err, ErrGone) {
			t.Errorf("HTTP %d: %v", s, err)
		}
	}
	status = 500
	if err := c.Send(context.Background(), example, []byte("hi"), "mailto:a@example.com"); err == nil || errors.Is(err, ErrGone) {
		t.Errorf("HTTP 500: %v", err)
	}
	if _, err := New(mustKey(t)); err != nil {
		t.Error(err)
	}
}

func mustKey(t *testing.T) *ecdsa.PrivateKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}
