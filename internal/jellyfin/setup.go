package jellyfin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// NewServer is what a Jellyfin that nobody has set up yet gets.
type NewServer struct {
	Username, Password string
	Language, Country  string // "en-US", "NL"
	Libraries          []Library
}

// ErrStarting means Jellyfin doesn't answer yet, or not yet to everything.
var ErrStarting = errors.New("jellyfin is still starting")

// SetUp answers Jellyfin's startup wizard, adds the libraries that are missing
// and returns an API key for seer. When the wizard was done before, it signs in
// with the same account, so it can go on after it was interrupted. ErrBadLogin
// then means that this Jellyfin is somebody else's: nothing was changed.
func SetUp(ctx context.Context, baseURL string, n NewServer) (string, error) {
	c := New(baseURL, "")
	var info struct {
		Done bool `json:"StartupWizardCompleted"`
	}
	if err := c.req(ctx, http.MethodGet, "/System/Info/Public", nil, &info); err != nil {
		return "", errors.Join(ErrStarting, err)
	}
	if !info.Done {
		if err := c.wizard(ctx, n); err != nil {
			// It answers the call above before the wizard is ready.
			return "", errors.Join(ErrStarting, err)
		}
	}
	var session struct {
		AccessToken string `json:"AccessToken"`
	}
	status, err := c.signInCall(ctx, http.MethodPost, "/Users/AuthenticateByName",
		map[string]string{"Username": n.Username, "Pw": n.Password}, &session)
	switch {
	case err != nil:
		return "", errors.Join(ErrStarting, err)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "", ErrBadLogin
	case session.AccessToken == "":
		return "", ErrStarting
	}
	c.APIKey = session.AccessToken
	defer func() { _ = c.req(ctx, http.MethodPost, "/Sessions/Logout", nil, nil) }()

	have, err := c.Libraries(ctx)
	if err != nil {
		return "", err
	}
	for _, l := range n.Libraries {
		if slices.ContainsFunc(have, func(h Library) bool { return h.Name == l.Name || slices.Contains(h.Locations, l.Locations[0]) }) {
			continue
		}
		q := url.Values{"name": {l.Name}, "collectionType": {l.Type}, "paths": l.Locations, "refreshLibrary": {"true"}}
		if err := c.reqBody(ctx, http.MethodPost, "/Library/VirtualFolders", q, map[string]any{"LibraryOptions": map[string]any{}}, nil); err != nil {
			return "", err
		}
	}
	key, err := c.seerKey(ctx)
	if key != "" || err != nil {
		return key, err
	}
	if err := c.req(ctx, http.MethodPost, "/Auth/Keys", url.Values{"app": {"seer"}}, nil); err != nil {
		return "", err
	}
	if key, err = c.seerKey(ctx); err == nil && key == "" {
		err = errors.New("jellyfin made no API key")
	}
	return key, err
}

func (c *Client) wizard(ctx context.Context, n NewServer) error {
	// Jellyfin makes its first user when this is asked.
	if err := c.req(ctx, http.MethodGet, "/Startup/User", nil, nil); err != nil {
		return err
	}
	language, _, _ := strings.Cut(n.Language, "-")
	for _, step := range []struct {
		path string
		in   any
	}{
		{"/Startup/Configuration", map[string]string{"UICulture": n.Language, "MetadataCountryCode": n.Country, "PreferredMetadataLanguage": language}},
		{"/Startup/User", map[string]string{"Name": n.Username, "Password": n.Password}},
		{"/Startup/RemoteAccess", map[string]bool{"EnableRemoteAccess": true, "EnableAutomaticPortMapping": false}},
		{"/Startup/Complete", nil},
	} {
		if err := c.reqBody(ctx, http.MethodPost, step.path, nil, step.in, nil); err != nil {
			return err
		}
	}
	return nil
}

// seerKey is the API key that has the name of seer, if there is one.
func (c *Client) seerKey(ctx context.Context) (string, error) {
	var keys struct {
		Items []struct {
			AppName     string `json:"AppName"`
			AccessToken string `json:"AccessToken"`
		} `json:"Items"`
	}
	if err := c.req(ctx, http.MethodGet, "/Auth/Keys", nil, &keys); err != nil {
		return "", err
	}
	for _, k := range keys.Items {
		if k.AppName == "seer" {
			return k.AccessToken, nil
		}
	}
	return "", nil
}
