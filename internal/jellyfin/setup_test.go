package jellyfin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// fresh is a Jellyfin that nobody has set up yet.
type fresh struct {
	done       bool
	name, pass string
	libs       []Library
	keys       int
}

func (f *fresh) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if strings.HasPrefix(r.URL.Path, "/Startup/") && f.done {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if path := r.URL.Path; (strings.HasPrefix(path, "/Library/") || strings.HasPrefix(path, "/Auth/")) &&
		!strings.Contains(r.Header.Get("Authorization"), `Token="session"`) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /System/Info/Public":
		answer(map[string]any{"StartupWizardCompleted": f.done})
	case "POST /Startup/User":
		f.name, f.pass = in["Name"].(string), in["Password"].(string)
	case "POST /Startup/Complete":
		f.done = true
	case "POST /Users/AuthenticateByName":
		if in["Username"] != f.name || in["Pw"] != f.pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		answer(map[string]any{"AccessToken": "session"})
	case "GET /Library/VirtualFolders":
		answer(f.libs)
	case "POST /Library/VirtualFolders":
		q := r.URL.Query()
		f.libs = append(f.libs, Library{q.Get("name"), q.Get("collectionType"), q["paths"]})
	case "GET /Auth/Keys":
		items := []map[string]string{}
		if f.keys > 0 {
			items = append(items, map[string]string{"AppName": "seer", "AccessToken": "key"})
		}
		answer(map[string]any{"Items": items})
	case "POST /Auth/Keys":
		f.keys++
	}
}

func TestSetUp(t *testing.T) {
	f := &fresh{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	n := NewServer{Username: "anna", Password: "secret", Language: "en-US", Country: "NL", Libraries: []Library{
		{"Movies", "movies", []string{"/data/Movies"}}, {"Series", "tvshows", []string{"/data/Series"}}}}
	// The second time is after an interruption: nothing is made twice.
	for range 2 {
		key, err := SetUp(context.Background(), srv.URL, n)
		if err != nil || key != "key" {
			t.Fatalf("got %q, %v", key, err)
		}
	}
	if f.name != "anna" || f.keys != 1 || len(f.libs) != 2 || !slices.Equal(f.libs[1].Locations, []string{"/data/Series"}) {
		t.Fatalf("got %+v", f)
	}

	n.Password = "another"
	f.libs = nil
	if _, err := SetUp(context.Background(), srv.URL, n); !errors.Is(err, ErrBadLogin) || len(f.libs) != 0 {
		t.Fatalf("somebody else's Jellyfin: %v, %v", err, f.libs)
	}
	srv.Close()
	if _, err := SetUp(context.Background(), srv.URL, n); !errors.Is(err, ErrStarting) {
		t.Fatalf("without an answer: %v", err)
	}
}
