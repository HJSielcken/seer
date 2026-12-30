// Package streamtest shares files as a torrent, on this computer only.
package streamtest

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

// Quiet keeps a client away from the rest of the world.
func Quiet(c *torrent.ClientConfig) {
	c.Slogger = slog.New(slog.DiscardHandler)
	c.NoDHT, c.DisableTrackers, c.DisableIPv6, c.NoDefaultPortForwarding, c.DisablePEX = true, true, true, true, true
	c.ListenPort = 0
	c.ListenHost = func(string) string { return "127.0.0.1" }
}

// Seed shares a file or folder in dir until the test is over, and gives a magnet that
// says where it is.
func Seed(t testing.TB, dir, name string, piece int64) string {
	t.Helper()
	info := metainfo.Info{PieceLength: piece}
	if err := info.BuildFromFilePath(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	b, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := &metainfo.MetaInfo{InfoBytes: b}
	c := torrent.NewDefaultClientConfig()
	Quiet(c)
	c.Seed = true
	c.DefaultStorage = storage.NewFileOpts(storage.NewFileClientOpts{ClientBaseDir: dir, PieceCompletion: storage.NewMapPieceCompletion()})
	cl, err := torrent.NewClient(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	tt, err := cl.AddTorrent(mi)
	if err != nil {
		t.Fatal(err)
	}
	if err := tt.VerifyDataContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	m, err := mi.MagnetV2()
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%s&x.pe=127.0.0.1:%d", m.String(), cl.LocalPort())
}
