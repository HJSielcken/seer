// Package setup is `seer setup`, which docker-compose.yml runs before the rest
// starts: it makes the folders, with the right owner, and gives qBittorrent its
// first configuration. What is there already stays as it is.
package setup

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/HJSielcken/seer/internal/config"
)

// downloads is where qBittorrent puts everything, on the same mount as the
// library so that imports are hardlinks.
const downloads = "/data/torrents"

type Setup struct {
	Root     string // before every path; empty outside the tests
	UID, GID int    // who owns what is made
	Settings config.Settings
	Log      *slog.Logger
}

// Run makes what is missing. /setup holds the configuration of every container.
func (s Setup) Run() error {
	st := s.Settings
	movies, series := st.Paths.MoviesSavePath, st.Paths.TVSavePath
	if movies == "" {
		movies = downloads + "/Movies"
	}
	if series == "" {
		series = downloads + "/Series"
	}
	for _, dir := range []string{
		"/setup", "/setup/seer", "/setup/jellyfin", "/setup/qbittorrent", "/setup/qbittorrent/qBittorrent",
		"/data", downloads, downloads + "/incomplete", movies, series, st.Paths.MoviesLibrary, st.Paths.TVLibrary,
	} {
		if err := s.folder(dir); err != nil {
			return err
		}
	}
	if st.QBittorrent.Password == "" {
		return nil
	}
	conf, err := qbitConf(st.QBittorrent.Username, st.QBittorrent.Password)
	if err != nil {
		return err
	}
	const at = "/setup/qbittorrent/qBittorrent/"
	made, err := s.file(at+"qBittorrent.conf", conf)
	if err != nil || !made {
		return err
	}
	categories, err := json.MarshalIndent(map[string]any{
		st.QBittorrent.MovieCategory: map[string]string{"save_path": movies},
		st.QBittorrent.TVCategory:    map[string]string{"save_path": series},
	}, "", "    ")
	if err != nil {
		return err
	}
	_, err = s.file(at+"categories.json", string(categories))
	return err
}

// folder makes a folder. Docker makes the folder of a mount itself, as root, so
// an empty one gets its owner too.
func (s Setup) folder(dir string) error {
	dir = filepath.Join(s.Root, path.Clean(dir))
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		s.Log.Info("new folder", "path", dir)
		// One by one, so that each folder on the way gets its owner.
		if parent := filepath.Dir(dir); parent != dir {
			if _, err := os.Stat(parent); errors.Is(err, fs.ErrNotExist) {
				if err := s.folder(strings.TrimPrefix(parent, s.Root)); err != nil {
					return err
				}
			}
		}
		err = os.Mkdir(dir, 0o775)
	}
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		s.own(dir)
	}
	return nil
}

// file writes a file that isn't there yet, and tells whether it did.
func (s Setup) file(name, content string) (bool, error) {
	name = filepath.Join(s.Root, name)
	if _, err := os.Lstat(name); err == nil {
		return false, nil
	}
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		return false, err
	}
	s.own(name)
	s.Log.Info("new file", "path", name)
	return true, nil
}

// own is no reason to stop when it fails: a network share may not know owners.
func (s Setup) own(name string) {
	if err := os.Chown(name, s.UID, s.GID); err != nil {
		s.Log.Warn("can't set the owner", "path", name, "err", err)
	}
}

// qbitConf is the first configuration of qBittorrent, with the password as
// qBittorrent keeps it. Without one it makes up a password at every start.
func qbitConf(username, password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash, err := pbkdf2.Key(sha512.New, password, salt, 100000, 64)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(username, "\r\n") {
		return "", errors.New("the user name has more than one line")
	}
	username = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(username)
	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf(`[BitTorrent]
Session\DefaultSavePath=%[1]s
Session\TempPath=%[1]s/incomplete
Session\TempPathEnabled=true
Session\DisableAutoTMMByDefault=false
Session\QueueingSystemEnabled=true
Session\MaxActiveDownloads=3
Session\MaxActiveTorrents=20
Session\MaxActiveUploads=10

[LegalNotice]
Accepted=true

[Preferences]
WebUI\Username="%[2]s"
WebUI\Password_PBKDF2="@ByteArray(%[3]s:%[4]s)"
`, downloads, username, b64(salt), b64(hash)), nil
}
