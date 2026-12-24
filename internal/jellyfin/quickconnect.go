package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// Quick Connect signs in with a code: seer shows it, and the person enters it
// in a Jellyfin app where they are signed in already.

// ErrNoQuickConnect means it is off in Jellyfin.
var ErrNoQuickConnect = errors.New("Quick Connect is off in Jellyfin")

// ErrCodeGone means Jellyfin forgot the code: they last some minutes.
var ErrCodeGone = errors.New("this code has expired")

// QuickConnectEnabled tells whether Jellyfin lets people sign in with a code.
func (c *Client) QuickConnectEnabled(ctx context.Context) bool {
	if c.BaseURL == "" {
		return false
	}
	var on bool
	status, err := c.signInCall(ctx, http.MethodGet, "/QuickConnect/Enabled", nil, &on)
	return err == nil && status == http.StatusOK && on
}

// StartQuickConnect gets a code to show, and the secret to ask with whether
// somebody entered it.
func (c *Client) StartQuickConnect(ctx context.Context) (code, secret string, err error) {
	if c.BaseURL == "" {
		return "", "", ErrNoQuickConnect
	}
	var out struct{ Code, Secret string }
	status, err := c.signInCall(ctx, http.MethodPost, "/QuickConnect/Initiate", nil, &out)
	if err == nil && status == http.StatusMethodNotAllowed { // before Jellyfin 10.9
		status, err = c.signInCall(ctx, http.MethodGet, "/QuickConnect/Initiate", nil, &out)
	}
	switch {
	case err != nil:
		return "", "", err
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "", "", ErrNoQuickConnect
	case status/100 != 2 || out.Code == "" || out.Secret == "":
		return "", "", fmt.Errorf("jellyfin quick connect: HTTP %d", status)
	}
	return out.Code, out.Secret, nil
}

// QuickConnectUser returns who entered the code of a secret; ok is false while
// nobody has.
func (c *Client) QuickConnectUser(ctx context.Context, secret string) (u User, ok bool, err error) {
	var out struct{ Authenticated bool }
	status, err := c.signInCall(ctx, http.MethodGet, "/QuickConnect/Connect?secret="+url.QueryEscape(secret), nil, &out)
	switch {
	case err != nil:
		return u, false, err
	case status == http.StatusNotFound:
		return u, false, ErrCodeGone
	case status/100 != 2:
		return u, false, fmt.Errorf("jellyfin quick connect: HTTP %d", status)
	case !out.Authenticated:
		return u, false, nil
	}
	u, err = c.authenticate(ctx, "/Users/AuthenticateWithQuickConnect", map[string]string{"Secret": secret})
	return u, err == nil, err
}
