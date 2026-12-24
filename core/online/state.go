package online

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// File is the name of the settings `online` keeps in the data folder.
const File = "online.json"

// The ways in.
const (
	WayTailscale = "tailscale"
	WayOwn       = "own" // an https address the owner already has, with their own proxy or tunnel in front
)

// Settings is what `online` remembers between runs, beside the database. Nothing in it opens the memory: Key only lets
// this computer recognise itself from outside.
type Settings struct {
	// Address is the public origin. It is kept after `off`: passkeys and connected apps belong to it.
	Address string `json:"address"`
	Way     string `json:"way"`
	Port    int    `json:"port"`
	// IPHeader is the header the way in writes the visitor's address in.
	IPHeader string `json:"ip_header"`
	Key      string `json:"key"`
	// Open is whether it should be open now; Service, whether the system keeps it running.
	Open    bool `json:"open"`
	Service bool `json:"service"`
	// Run names the run of `online` these settings are of. The last one is in charge: a server of an earlier run ends when
	// it reads another name here, and an earlier terminal no longer closes anything.
	Run string `json:"run,omitempty"`
	// Stays: the service was let live with nobody signed in to the computer (Service.Stay), which closing undoes.
	Stays bool      `json:"stays,omitempty"`
	Since time.Time `json:"since,omitzero"`
}

// Host is the address without its scheme.
func (s Settings) Host() string { return strings.TrimPrefix(s.Address, "https://") }

// Load reads the settings of a data folder; the zero value when `online` was never used there.
func Load(data string) (Settings, error) {
	var s Settings
	b, err := os.ReadFile(filepath.Join(data, File))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("%s: %w", filepath.Join(data, File), err)
	}
	return s, nil
}

// Save writes them, readable by the owner only, whole or not at all.
func (s *Settings) Save(data string) error {
	if s.Key == "" {
		s.Key = NewKey()
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(filepath.Join(data, File), append(b, '\n'))
}

// NewKey is a random name nobody can guess.
func NewKey() string {
	var b [32]byte
	rand.Read(b[:]) // never fails: it ends the program instead
	return hex.EncodeToString(b[:])
}

// writePrivate puts b at path through a temporary file beside it, for the owner's eyes only.
func writePrivate(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// CleanAddress is an address the owner typed as an origin: https only, and on 443, because Claude connects to no other
// port.
func CleanAddress(s string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(s), "/"))
	if err != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", fmt.Errorf("%q is not an address like https://kedalio.example.com", s)
	}
	if u.Scheme != "https" {
		return "", fmt.Errorf("%q is not https: a memory never travels in the clear", s)
	}
	if p := u.Port(); p != "" && p != "443" {
		return "", fmt.Errorf("%q names port %s: Claude connects to port 443 only", s, p)
	}
	return "https://" + strings.ToLower(u.Hostname()), nil
}
