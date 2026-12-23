package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
)

// ask calls the API and reads its answer.
func ask(t *testing.T, c *http.Client, method, url, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func signedInAs(t *testing.T, c *http.Client, base string) string {
	t.Helper()
	_, me := ask(t, c, "GET", base+"/api/auth/me", "")
	u, _ := me["user"].(map[string]any)
	name, _ := u["name"].(string)
	return name
}

func kidIn(t *testing.T, srv *httptest.Server) *http.Client {
	t.Helper()
	kid := client()
	if code := do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`); code != http.StatusOK {
		t.Fatalf("kid login = %d", code)
	}
	return kid
}

func TestPairPhone(t *testing.T) {
	srv := newTestServer(t)
	if code, _ := ask(t, client(), "POST", srv.URL+"/api/auth/pair", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous pair = %d", code)
	}
	_, made := ask(t, kidIn(t, srv), "POST", srv.URL+"/api/auth/pair", "")
	body := `{"code":"` + made["code"].(string) + `"}`

	phone := client()
	if code, _ := ask(t, phone, "POST", srv.URL+"/api/auth/pair/redeem", body); code != http.StatusOK {
		t.Fatalf("redeem = %d", code)
	}
	if name := signedInAs(t, phone, srv.URL); name != "kid" {
		t.Fatalf("phone is signed in as %q", name)
	}
	again := client()
	if code, _ := ask(t, again, "POST", srv.URL+"/api/auth/pair/redeem", body); code != http.StatusUnauthorized {
		t.Fatalf("second redeem = %d", code)
	}
	if name := signedInAs(t, again, srv.URL); name != "" {
		t.Fatalf("a used code signed in %q", name)
	}
}

func TestOfferToPhone(t *testing.T) {
	srv := newTestServer(t)
	browser, kid := client(), kidIn(t, srv)
	_, offer := ask(t, browser, "POST", srv.URL+"/api/auth/offer", "")
	id := offer["id"].(string)
	collect := `{"id":"` + id + `","secret":"` + offer["secret"].(string) + `"}`
	state := func(c *http.Client, body string) any {
		_, a := ask(t, c, "POST", srv.URL+"/api/auth/offer/collect", body)
		return a["state"]
	}

	if s := state(browser, collect); s != "waiting" {
		t.Fatalf("before = %v", s)
	}
	if code, _ := ask(t, client(), "POST", srv.URL+"/api/auth/offer/"+id+"/approve", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous approve = %d", code)
	}
	if code, about := ask(t, kid, "GET", srv.URL+"/api/auth/offer/"+id, ""); code != http.StatusOK || about["ip"] != "127.0.0.1" {
		t.Fatalf("describe = %d %v", code, about)
	}
	if code, _ := ask(t, kid, "POST", srv.URL+"/api/auth/offer/"+id+"/approve", ""); code != http.StatusNoContent {
		t.Fatalf("approve = %d", code)
	}
	if code, _ := ask(t, kid, "POST", srv.URL+"/api/auth/offer/"+id+"/approve", ""); code != http.StatusNotFound {
		t.Fatalf("second approve = %d", code)
	}
	// Who saw the QR has no secret.
	thief := client()
	if s := state(thief, `{"id":"`+id+`"}`); s != "gone" || signedInAs(t, thief, srv.URL) != "" {
		t.Fatalf("without the secret = %v", s)
	}
	if s := state(browser, collect); s != "approved" || signedInAs(t, browser, srv.URL) != "kid" {
		t.Fatalf("after = %v", s)
	}
	if s := state(client(), collect); s != "gone" {
		t.Fatalf("collected twice = %v", s)
	}
}

func TestCodesExpire(t *testing.T) {
	var c signInCodes
	id, _, _ := c.add(signInCode{kind: pairCode, userID: "u1"})
	if _, ok := c.get(offerCode, id); ok {
		t.Fatal("a pair code works as an offer")
	}
	c.all[id].expires = time.Now().Add(-time.Second)
	if _, ok := c.take(pairCode, id); ok {
		t.Fatal("an old code works")
	}
	for range maxCodes {
		if _, _, err := c.add(signInCode{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := c.add(signInCode{}); err == nil {
		t.Fatal("no limit")
	}
}

func TestQuickConnect(t *testing.T) {
	srv := newTestServer(t)
	enabled, entered, loggedOut := false, false, false
	jf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), `Device="seer"`) {
			t.Errorf("%s has no device", r.URL.Path)
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /QuickConnect/Enabled":
			_ = json.NewEncoder(w).Encode(enabled)
		case "POST /QuickConnect/Initiate":
			if !enabled {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			io.WriteString(w, `{"Authenticated":false,"Secret":"s&1","Code":"123456"}`)
		case "GET /QuickConnect/Connect":
			if r.URL.Query().Get("secret") != "s&1" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]bool{"Authenticated": entered})
		case "POST /Users/AuthenticateWithQuickConnect":
			var in struct{ Secret string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Secret != "s&1" || !entered {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			io.WriteString(w, `{"User":{"Id":"u9","Name":"granny","Policy":{}},"AccessToken":"tok"}`)
		case "POST /Sessions/Logout":
			loggedOut = true
		default:
			http.NotFound(w, r)
		}
	}))
	defer jf.Close()
	svc := svcOf(t, srv)
	cfg := svc.Settings()
	cfg.Jellyfin = config.Jellyfin{URL: jf.URL, APIKey: "k"}
	if err := svc.SaveSettings(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	url := srv.URL + "/api/auth/quickconnect"

	browser := client()
	if _, a := ask(t, browser, "GET", url, ""); a["enabled"] != false {
		t.Fatalf("off = %v", a)
	}
	if code, _ := ask(t, browser, "POST", url, ""); code != http.StatusConflict {
		t.Fatalf("start while off = %d", code)
	}
	enabled = true
	if _, a := ask(t, browser, "GET", url, ""); a["enabled"] != true {
		t.Fatalf("on = %v", a)
	}
	_, started := ask(t, browser, "POST", url, "")
	if started["code"] != "123456" || started["secret"] != nil {
		t.Fatalf("start = %v", started)
	}
	collect := `{"id":"` + started["id"].(string) + `"}`
	if _, a := ask(t, browser, "POST", url+"/collect", collect); a["state"] != "waiting" {
		t.Fatalf("before = %v", a)
	}
	entered = true
	if _, a := ask(t, browser, "POST", url+"/collect", collect); a["state"] != "approved" {
		t.Fatalf("after = %v", a)
	}
	if name := signedInAs(t, browser, srv.URL); name != "granny" || !loggedOut {
		t.Fatalf("signed in as %q, Jellyfin's token revoked: %v", name, loggedOut)
	}
	if _, a := ask(t, client(), "POST", url+"/collect", collect); a["state"] != "gone" {
		t.Fatalf("collected twice = %v", a)
	}

	// Only the people on the list get in this way too.
	cfg.Users.Allowed = []string{"kid"}
	if err := svc.SaveSettings(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	_, started = ask(t, client(), "POST", url, "")
	if code, _ := ask(t, client(), "POST", url+"/collect", `{"id":"`+started["id"].(string)+`"}`); code != http.StatusForbidden {
		t.Fatalf("not on the list = %d", code)
	}
}
