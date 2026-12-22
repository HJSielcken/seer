package api

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestWhoMayWithdraw(t *testing.T) {
	srv := newTestServer(t)
	st, ctx := svcOf(t, srv).Store, context.Background()
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Artificial"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	admin, kid := client(), client()
	do(t, admin, "POST", srv.URL+"/api/auth/login", `{"username":"harmen","password":"admin-pw"}`)
	do(t, kid, "POST", srv.URL+"/api/auth/login", `{"username":"kid","password":"kid-pw"}`)
	for _, c := range []struct {
		name, owner, status string
		by                  *http.Client
		want                int
	}{
		{"own, waiting", "u2", store.RequestPending, kid, http.StatusOK},
		{"own, approved", "u2", store.RequestApproved, kid, http.StatusOK},
		{"someone else's, approved", "u1", store.RequestApproved, kid, http.StatusForbidden},
		{"someone else's", "u1", store.RequestPending, kid, http.StatusForbidden},
		{"admin, approved", "u2", store.RequestApproved, admin, http.StatusOK},
		{"declined", "u2", store.RequestDeclined, admin, http.StatusConflict},
	} {
		r := store.Request{MediaID: m.ID, UserID: c.owner, RequestedBy: c.owner, Status: c.status}
		if err := st.AddRequest(ctx, &r); err != nil {
			t.Fatal(err)
		}
		url := fmt.Sprintf("%s/api/requests/%d/withdraw", srv.URL, r.ID)
		if got := do(t, c.by, "GET", url, ""); got != c.want {
			t.Errorf("%s: plan %d, want %d", c.name, got, c.want)
		}
		if got := do(t, c.by, "POST", url, ""); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
