package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// Jellyfin gives every series, whatever id is asked for, so a title far down
// the list has to be found too.
func TestFindLooksAtEverything(t *testing.T) {
	var all []map[string]any
	for i := 1; i <= 20; i++ {
		all = append(all, map[string]any{"Id": fmt.Sprint("series", i), "ProviderIds": map[string]string{"Tmdb": fmt.Sprint(i)}})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := all
		if n, err := strconv.Atoi(r.URL.Query().Get("Limit")); err == nil && n < len(out) {
			out = out[:n]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Items": out, "TotalRecordCount": len(all)})
	}))
	defer srv.Close()
	c := New(srv.URL, "k")
	for id, want := range map[int64]string{2: "series2", 9: "series9", 99: ""} {
		items, err := c.Find(context.Background(), "tv", id, "")
		got := ""
		if len(items) > 0 {
			got = items[0].ID
		}
		if err != nil || got != want {
			t.Errorf("TMDB id %d: found %q, %v, want %q", id, got, err, want)
		}
	}
}
