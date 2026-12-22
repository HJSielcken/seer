package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/webpush"
)

func get(t *testing.T, c *http.Client, url string, out any) {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(b, out); err != nil {
		t.Fatalf("%s: %s", url, b)
	}
}

// signIn returns the admin, somebody without permissions, and a title.
func signIn(t *testing.T, url string, st *store.Store) (admin, kid *http.Client, m store.Media) {
	t.Helper()
	admin, kid = client(), client()
	for c, body := range map[*http.Client]string{admin: `{"username":"harmen","password":"admin-pw"}`, kid: `{"username":"kid","password":"kid-pw"}`} {
		if code := do(t, c, "POST", url+"/api/auth/login", body); code != http.StatusOK {
			t.Fatalf("login = %d", code)
		}
	}
	m = store.Media{Type: "movie", TMDBID: 1, Title: "Dune"}
	if err := st.UpsertMedia(context.Background(), &m); err != nil {
		t.Fatal(err)
	}
	return admin, kid, m
}

func TestProblemAccess(t *testing.T) {
	srv := newTestServer(t)
	admin, kid, m := signIn(t, srv.URL, svcOf(t, srv).Store)
	url := srv.URL + "/api/problems"
	body := `{"mediaId":` + strconv.FormatInt(m.ID, 10) + `,"kind":"audio","text":"German"}`
	for c, want := range map[*http.Client]int{client(): 401, kid: 201} {
		if code := do(t, c, "POST", url, body); code != want {
			t.Errorf("report = %d, want %d", code, want)
		}
	}
	if code := do(t, kid, "POST", url, body); code != 400 {
		t.Errorf("reporting twice = %d", code)
	}
	if code := do(t, admin, "POST", url, strings.Replace(body, "audio", "video", 1)); code != 201 {
		t.Errorf("admin's report = %d", code)
	}
	var mine, all []problemView
	get(t, kid, url, &mine)
	get(t, admin, url, &all)
	if len(mine) != 1 || mine[0].UserName != "kid" || mine[0].Media.Title != "Dune" || len(all) != 2 {
		t.Fatalf("mine %+v, all %+v", mine, all)
	}
	theirs, own := "", url+"/"+strconv.FormatInt(mine[0].ID, 10)
	for _, p := range all {
		if p.ID != mine[0].ID {
			theirs = url + "/" + strconv.FormatInt(p.ID, 10)
		}
	}
	if code := do(t, kid, "POST", own+"/answer", `{"solved":true}`); code != 403 {
		t.Errorf("kid answers = %d", code)
	}
	if code := do(t, kid, "DELETE", theirs, ""); code != 404 {
		t.Errorf("kid deletes another's = %d", code)
	}
	if code := do(t, admin, "POST", own+"/answer", `{"answer":"Replaced","solved":true}`); code != 200 {
		t.Errorf("answer = %d", code)
	}
	get(t, kid, url, &mine)
	if mine[0].Status != "solved" || mine[0].Answer != "Replaced" || mine[0].AnsweredBy != "harmen" {
		t.Errorf("after the answer: %+v", mine[0])
	}
	if code := do(t, kid, "DELETE", own, ""); code != 204 {
		t.Errorf("taking back = %d", code)
	}
}

func TestDeclineWithReason(t *testing.T) {
	srv := newTestServer(t)
	st := svcOf(t, srv).Store
	admin, kid, m := signIn(t, srv.URL, st)
	for body, want := range map[string]string{"": "", "{}": "", `{"reason":" Too long "}`: "Too long"} {
		r := store.Request{MediaID: m.ID, UserID: "u2", RequestedBy: "kid", Status: store.RequestPending}
		if err := st.AddRequest(context.Background(), &r); err != nil {
			t.Fatal(err)
		}
		url := srv.URL + "/api/requests/" + strconv.FormatInt(r.ID, 10) + "/decline"
		if code := do(t, admin, "POST", url, `{"reason":"`+strings.Repeat("x", 1001)+`"}`); code != 400 {
			t.Errorf("a very long reason = %d", code)
		}
		if code := do(t, admin, "POST", url, body); code != 200 {
			t.Errorf("decline with %q = %d", body, code)
		}
		var list []requestView
		get(t, kid, srv.URL+"/api/requests?status=declined", &list)
		if list[0].ID != r.ID || list[0].Reason != want {
			t.Errorf("%q: %+v", body, list[0].Request)
		}
	}
}

func TestPushAccess(t *testing.T) {
	srv := newTestServer(t)
	svc := svcOf(t, srv)
	admin, kid, _ := signIn(t, srv.URL, svc.Store)
	url := srv.URL + "/api/push"
	sub := func(endpoint string) string {
		return `{"endpoint":"` + endpoint + `","device":"Phone","keys":{"p256dh":"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4","auth":"BTBZMqHH6r4Tts7J_aSIgg"}}`
	}
	if code := do(t, kid, "POST", url, sub("https://push.example.net/a")); code != 503 {
		t.Errorf("without a key = %d", code)
	}
	var err error
	if svc.Push, err = webpush.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for endpoint, want := range map[string]int{"https://push.example.net/a": 204, "http://push.example.net/a": 400, "https://192.168.1.1/a": 400, "": 400} {
		if code := do(t, kid, "POST", url, sub(endpoint)); code != want {
			t.Errorf("subscribe %q = %d, want %d", endpoint, code, want)
		}
	}
	var got struct {
		Key     string
		Devices []store.PushSubscription
	}
	get(t, kid, url, &got)
	if got.Key != svc.Push.PublicKey() || len(got.Devices) != 1 || got.Devices[0].Device != "Phone" {
		t.Errorf("%+v", got)
	}
	// Another user can neither test nor remove it.
	if code := do(t, admin, "POST", url+"/test", sub("https://push.example.net/a")); code != 404 {
		t.Errorf("test another's = %d", code)
	}
	do(t, admin, "POST", url+"/remove", sub("https://push.example.net/a"))
	if get(t, kid, url, &got); len(got.Devices) != 1 {
		t.Error("another user removed it")
	}
	do(t, kid, "POST", url+"/remove", sub("https://push.example.net/a"))
	got.Devices = nil
	if get(t, kid, url, &got); len(got.Devices) != 0 {
		t.Error("it's still there")
	}
}

func TestPeoplePermissions(t *testing.T) {
	for _, c := range []struct{ method, path, want string }{
		{"GET", "/api/collections/of/1", ""},
		{"PUT", "/api/collections/1/follow", store.PermManageLibrary},
		{"DELETE", "/api/collections/1/follow", store.PermManageLibrary},
		{"GET", "/api/cleanup", store.PermManageLibrary},
		{"PUT", "/api/cleanup/1/keep", store.PermManageLibrary},
		{"POST", "/api/problems/1/answer", store.PermManageLibrary},
		{"POST", "/api/problems", ""},
		{"POST", "/api/push", ""},
	} {
		if got := permFor(c.method, c.path); got != c.want {
			t.Errorf("%s %s needs %q, want %q", c.method, c.path, got, c.want)
		}
	}
}
