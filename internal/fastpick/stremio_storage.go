package fastpick

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"unicode/utf16"

	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/opt"
)

// Stremio's page keeps your profile, add-ons included, in its local storage: a LevelDB folder in the app's WebView2
// data, next to the app. Reading it needs no debug port.
const (
	storageDir = `stremio-shell-ng.exe.WebView2\EBWebView\Default\Local Storage\leveldb`
	profileKey = "_https://web.stremio.com\x00\x01profile"
)

// stremioStorage: the app's storage folder, next to the running app (else where it is usually installed).
func stremioStorage() string {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Stremio")
	if pids := processes()[stremioApp]; len(pids) > 0 {
		if exe := processPath(pids[0]); exe != "" {
			dir = filepath.Dir(exe)
		}
	}
	return filepath.Join(dir, storageDir)
}

// storedAddons: manifest links of the stream add-ons in the profile stored in dir, FastPick itself left out.
func storedAddons(dir string) ([]string, error) {
	value, err := readStorage(dir, profileKey)
	if err != nil {
		return nil, err
	}
	var profile struct {
		Addons []struct {
			TransportURL string `json:"transportUrl"`
			Manifest     struct {
				ID        string            `json:"id"`
				Resources []json.RawMessage `json:"resources"` // "stream" or {"name": "stream", ...}
			} `json:"manifest"`
		} `json:"addons"`
	}
	if err := json.Unmarshal([]byte(value), &profile); err != nil {
		return nil, err
	}
	links := []string{}
	for _, a := range profile.Addons {
		if a.Manifest.ID == "local.fastpick" {
			continue
		}
		for _, r := range a.Manifest.Resources {
			var name string
			var named struct{ Name string }
			if json.Unmarshal(r, &name) != nil && json.Unmarshal(r, &named) == nil {
				name = named.Name
			}
			if name == "stream" {
				links = append(links, a.TransportURL)
				break
			}
		}
	}
	return links, nil
}

// readStorage reads one local-storage value. The app holds the folder open (and locked), so a copy is read.
func readStorage(dir, key string) (string, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "fastpick-storage-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	for _, f := range files {
		if f.IsDir() || f.Name() == "LOCK" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(tmp, f.Name()), b, 0o600); err != nil {
			return "", err
		}
	}
	db, err := leveldb.OpenFile(tmp, &opt.Options{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer db.Close()
	v, err := db.Get([]byte(key), nil)
	if err != nil {
		return "", err
	}
	return storageString(v)
}

// storageString: Chromium stores a value as 1 + Latin-1 bytes, or 0 + UTF-16 (little-endian).
func storageString(v []byte) (string, error) {
	switch {
	case len(v) > 0 && v[0] == 1:
		r := make([]rune, len(v)-1)
		for i, c := range v[1:] {
			r[i] = rune(c)
		}
		return string(r), nil
	case len(v) > 0 && v[0] == 0 && len(v)%2 == 1:
		u := make([]uint16, (len(v)-1)/2)
		for i := range u {
			u[i] = uint16(v[1+2*i]) | uint16(v[2+2*i])<<8
		}
		return string(utf16.Decode(u)), nil
	}
	return "", errors.New("unknown storage format")
}
