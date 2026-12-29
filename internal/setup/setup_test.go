package setup

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
)

func TestRun(t *testing.T) {
	t.Setenv("SEER_SETUP_USER", "anna")
	t.Setenv("SEER_SETUP_PASSWORD", "secret")
	root := t.TempDir()
	s := Setup{Root: root, UID: os.Getuid(), GID: os.Getgid(), Settings: config.Default(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := s.Run(); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"setup/seer", "setup/jellyfin", "data/torrents/incomplete", "data/torrents/Movies", "data/torrents/Series", "data/Movies", "data/Series"} {
		if fi, err := os.Stat(filepath.Join(root, dir)); err != nil || !fi.IsDir() {
			t.Errorf("%s: %v", dir, err)
		}
	}
	conf := filepath.Join(root, "setup/qbittorrent/qBittorrent/qBittorrent.conf")
	b, err := os.ReadFile(conf)
	if err != nil || !strings.Contains(string(b), `WebUI\Username="anna"`) || strings.Contains(string(b), "secret") {
		t.Fatalf("got %s, %v", b, err)
	}

	// What somebody changed stays.
	if err := os.WriteFile(conf, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Run(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(conf); string(b) != "mine" {
		t.Fatalf("overwritten with %s", b)
	}
}
