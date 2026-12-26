package qbit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient(t *testing.T) {
	var added, prio string
	logins := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			logins++
			if r.FormValue("password") != "secret" {
				w.Write([]byte("Fails."))
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "s1", Path: "/"})
			w.Write([]byte("Ok."))
			return
		}
		if c, err := r.Cookie("SID"); err != nil || c.Value != "s1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/api/v2/torrents/add":
			added = r.FormValue("urls") + "|" + r.FormValue("category") + "|" + r.FormValue("tags")
			w.Write([]byte("Ok."))
		case "/api/v2/torrents/filePrio":
			prio = r.FormValue("hash") + " " + r.FormValue("id") + " " + r.FormValue("priority")
		case "/api/v2/torrents/info":
			if r.URL.Query().Get("hashes") != "aa|bb" {
				t.Errorf("hashes = %q", r.URL.Query().Get("hashes"))
			}
			w.Write([]byte(`[{"hash":"aa","state":"downloading","progress":0.5,"eta":60},{"hash":"bb","state":"error","progress":0.1}]`))
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "admin", "secret")
	ctx := context.Background()
	if err := c.Add(ctx, "magnet:?xt=urn:btih:aa", AddOptions{Category: "seer", Tags: []string{"seer", "seer-1"}}); err != nil {
		t.Fatal(err)
	}
	if added != "magnet:?xt=urn:btih:aa|seer|seer,seer-1" {
		t.Errorf("added = %q", added)
	}
	ts, err := c.Torrents(ctx, "", "aa", "bb")
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 2 || ts[0].Progress != 0.5 || !ts[1].Errored() {
		t.Errorf("torrents = %+v", ts)
	}
	if err := c.SetFilePriority(ctx, "aa", 0, 2, 5); err != nil || prio != "aa 2|5 0" {
		t.Errorf("priority = %q, %v", prio, err)
	}
	if logins != 1 {
		t.Errorf("logins = %d, want 1", logins)
	}
	if _, err := New(srv.URL, "admin", "wrong").Version(ctx); err == nil {
		t.Error("expected auth error")
	}
}

// Newer qBittorrent answers 204 No Content on a successful login, and 401 on
// bad credentials.
func TestLogin204(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			if r.FormValue("password") != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "s1", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
		case "/api/v2/app/version":
			if c, err := r.Cookie("SID"); err != nil || c.Value != "s1" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Write([]byte("v5.1.0"))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	if v, err := New(srv.URL, "admin", "secret").Version(ctx); err != nil || v != "v5.1.0" {
		t.Fatalf("version = %q, %v", v, err)
	}
	if _, err := New(srv.URL, "admin", "wrong").Version(ctx); err == nil {
		t.Fatal("expected login error on 401")
	}
}
