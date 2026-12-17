package ai

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/zalando/go-keyring"
)

// Where the key lives (ADR 0012 §3): the system keychain, else this process's memory for this run, never a file; the
// environment wins and is never stored.

// ErrNotFound is what Secrets says for an entry that is not there.
var ErrNotFound = errors.New("no such entry")

// Secrets is the small part of a keychain the store needs.
type Secrets interface {
	Get(account string) (string, error)
	Set(account, value string) error
	Delete(account string) error
}

const keychainService = "kedalio"

// systemKeychain is the platform's: macOS Keychain, Windows Credential Manager, the Secret Service on Linux.
type systemKeychain struct{}

func (systemKeychain) Get(a string) (string, error) {
	v, err := keyring.Get(keychainService, a)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	return v, err
}
func (systemKeychain) Set(a, v string) error { return keyring.Set(keychainService, a, v) }
func (systemKeychain) Delete(a string) error {
	if err := keyring.Delete(keychainService, a); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

// SystemKeychain is the keychain of this platform; whether it works is found out by OpenStore.
func SystemKeychain() Secrets { return systemKeychain{} }

// MockKeychain makes go-keyring's own in-memory keychain the system's, for tests of the layers above.
func MockKeychain() { keyring.MockInit() }

// Settings is everything kept about the model besides the key. None of it is secret; it sits in the same entry.
type Settings struct {
	Provider string `json:"provider"`
	// BaseURL is typed only for "compatible"; for the others it is the table's.
	BaseURL  string `json:"base_url,omitempty"`
	Model    string `json:"model,omitempty"`
	LocalNet bool   `json:"local_net,omitempty"`
	// Agreed are the memories the owner agreed to send pages from, with this provider at this host.
	Agreed []string `json:"agreed,omitempty"`
}

type entry struct {
	Settings
	Key string `json:"key,omitempty"`
}

// Store holds the key and the settings of the one provider in use.
type Store struct {
	mu  sync.Mutex
	kc  Secrets // nil: process memory only
	cur *entry  // nil: off
	env bool    // the environment gave the key: nothing is stored
	// envErr is why a key from the environment was not taken; nil when it was, or none was given
	envErr error
	// volatile: the keychain is there but refused a write, so what is held here is not what it keeps
	volatile bool
}

// EnvProblem is why the environment's key was refused (unknown provider, a key with a space or a control character, an
// address that is not valid), or nil.
func (s *Store) EnvProblem() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.envErr
}

// current is the pointer to the entry in use; the account itself names provider and host.
const current = "ai:current"

// Env names the variables that give the key without storing it.
const (
	EnvKey      = "KEDALIO_AI_KEY"
	EnvProvider = "KEDALIO_AI_PROVIDER"
	EnvBaseURL  = "KEDALIO_AI_BASE_URL"
)

// OpenStore opens the store on a keychain (nil: memory only). A keychain that does not answer (a server with no desktop
// session) is left alone and the key lives in memory for this run. envKey, envProvider and envBase are what the
// environment held; envKey non-empty wins over anything stored.
func OpenStore(kc Secrets, envKey, envProvider, envBase string) *Store {
	s := &Store{kc: kc}
	if envKey != "" {
		// the same checks as the form's: a key with a stray space or a bad address is refused, and EnvProblem says so
		envKey = strings.TrimSpace(envKey)
		p, ok := Lookup(envProvider)
		switch {
		case !ok:
			s.envErr = ErrProvider
		case !cleanToken(envKey, 4096):
			s.envErr = ErrKeyForm
		default:
			u, err := p.ParseBase(envBase)
			if err != nil {
				s.envErr = ErrCompatBase
				break
			}
			st := Settings{Provider: p.ID}
			if p.Compatible {
				st.BaseURL = u.String()
			}
			s.cur = &entry{Settings: st, Key: envKey}
			s.env = true
			s.kc = nil
			return s
		}
		// a key with no usable provider is not used: it goes nowhere
	}
	if s.kc == nil {
		return s
	}
	acct, err := s.kc.Get(current)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			s.kc = nil
		}
		return s
	}
	raw, err := s.kc.Get(acct)
	if err != nil {
		return s
	}
	var e entry
	if json.Unmarshal([]byte(raw), &e) != nil || acct != account(e.Settings) {
		return s
	}
	if _, ok := Lookup(e.Provider); ok {
		s.cur = &e
	}
	return s
}

// TakeEnv reads the three variables and removes them from the process, so the program it starts never sees them.
func TakeEnv() (key, provider, base string) {
	key, provider, base = os.Getenv(EnvKey), os.Getenv(EnvProvider), os.Getenv(EnvBaseURL)
	os.Unsetenv(EnvKey)
	os.Unsetenv(EnvProvider)
	os.Unsetenv(EnvBaseURL)
	return
}

func hostOf(st Settings) string {
	p, _ := Lookup(st.Provider)
	u, err := p.ParseBase(st.BaseURL)
	if err != nil {
		return ""
	}
	return u.Host
}

func account(st Settings) string { return "ai:" + st.Provider + ":" + hostOf(st) }

// View is what the page may know: never the key, only its last four characters.
type View struct {
	On       bool
	Provider string
	BaseURL  string
	Host     string
	Model    string
	LocalNet bool
	Agreed   []string
	Last4    string
	HasKey   bool
	Env      bool // the environment gave it: the form cannot change it
	Durable  bool // the system keychain keeps it; else it lives in this run only
}

// View reads the settings.
func (s *Store) View() View {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := View{Env: s.env, Durable: s.kc != nil && !s.volatile}
	if s.cur == nil {
		return v
	}
	c := s.cur
	v.On, v.Provider, v.BaseURL, v.Host, v.Model, v.LocalNet = true, c.Provider, c.BaseURL, hostOf(c.Settings), c.Model, c.LocalNet
	v.Agreed = slices.Clone(c.Agreed)
	v.HasKey = c.Key != ""
	if r := []rune(c.Key); len(r) >= 12 {
		v.Last4 = string(r[len(r)-4:])
	}
	return v
}

// Ready is the client's ingredients when the owner has set the model up and agreed to send pages from this memory.
type Ready struct {
	Client Client
	Model  string
}

// Use makes the client for an answer from a memory the owner agreed to, or says why not (ok false).
func (s *Store) Use(memory string) (r Ready, ok bool) {
	s.mu.Lock()
	c := s.cur
	var e entry
	if c != nil {
		e = *c
	}
	s.mu.Unlock()
	if c == nil || e.Model == "" || !slices.Contains(e.Agreed, memory) {
		return Ready{}, false
	}
	return s.build(e, e.Model)
}

// Probe is the client for listing models, which needs the key and no model or consent.
func (s *Store) Probe() (Ready, bool) {
	s.mu.Lock()
	c := s.cur
	var e entry
	if c != nil {
		e = *c
	}
	s.mu.Unlock()
	if c == nil {
		return Ready{}, false
	}
	return s.build(e, "")
}

func (s *Store) build(e entry, model string) (Ready, bool) {
	p, _ := Lookup(e.Provider)
	u, err := p.ParseBase(e.BaseURL)
	if err != nil || (e.Key == "" && !(p.Compatible && Loopback(u))) {
		return Ready{}, false
	}
	hc := NewHTTPClient(u, Policy{LocalNet: p.Compatible && e.LocalNet})
	return Ready{Client: Client{P: p, Base: u, Key: e.Key, HTTP: hc}, Model: model}, true
}

// Errors of Save, each a sentence the form shows through its own words.
var (
	ErrProvider   = errors.New("unknown provider")
	ErrKeyNeeded  = errors.New("a key is needed")
	ErrKeyForm    = errors.New("the key has a character a key does not have")
	ErrModel      = errors.New("the model name is not valid")
	ErrEnv        = errors.New("the key comes from the environment")
	ErrCompatBase = errors.New("the address is not valid")
	ErrKeychain   = errors.New("the system keychain refused to forget the key")
)

// maxAgreed is how many memories an agreement is kept for; the oldest is dropped past it.
const maxAgreed = 20

func cleanToken(s string, max int) bool {
	return len(s) <= max && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

// Save sets provider, address, model and key. An empty key keeps the stored one while provider and host stay the same;
// changing either forgets the key, the model and every agreement, and the key must be given again.
func (s *Store) Save(st Settings, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.env {
		return ErrEnv
	}
	p, ok := Lookup(st.Provider)
	if !ok {
		return ErrProvider
	}
	if !p.Compatible {
		st.BaseURL, st.LocalNet = "", false
	}
	u, err := p.ParseBase(st.BaseURL)
	if err != nil {
		return ErrCompatBase
	}
	st.BaseURL = ""
	if p.Compatible {
		st.BaseURL = u.String()
	}
	if len(st.Model) > 200 || !cleanToken(st.Model, 200) {
		return ErrModel
	}
	if !cleanToken(key, 4096) {
		return ErrKeyForm
	}
	old := s.cur
	same := old != nil && account(old.Settings) == account(st)
	switch {
	case key == "" && same:
		key = old.Key
	case key == "" && !(p.Compatible && Loopback(u)):
		return ErrKeyNeeded
	}
	e := &entry{Settings: st, Key: key}
	if same {
		e.Agreed = slices.Clone(old.Agreed)
		if e.Model == "" {
			e.Model = old.Model
		}
	} else {
		e.Agreed = nil // another provider or host is asked again, with its own sentence
	}
	if same && !p.Compatible {
		e.LocalNet = false
	}
	if err := s.persist(old, e); err != nil {
		return err
	}
	s.cur = e
	return nil
}

// Agree records that the owner agreed to send pages of this memory to the provider in use.
func (s *Store) Agree(memory string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil || memory == "" {
		return false
	}
	e := *s.cur
	if !slices.Contains(e.Agreed, memory) {
		e.Agreed = append(slices.Clone(e.Agreed), memory)
		if len(e.Agreed) > maxAgreed {
			e.Agreed = e.Agreed[len(e.Agreed)-maxAgreed:]
		}
	}
	if err := s.persist(s.cur, &e); err != nil {
		return false
	}
	s.cur = &e
	return true
}

// Remove forgets the key and the settings, here and in the keychain.
func (s *Store) Remove() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.env {
		return ErrEnv
	}
	if s.cur == nil {
		return nil
	}
	if s.kc != nil {
		// a write that failed earlier left nothing to delete, which a keychain says as success; still ask it
		if err := s.kc.Delete(account(s.cur.Settings)); err != nil {
			return ErrKeychain
		}
		s.cur = nil
		if err := s.kc.Delete(current); err != nil {
			return ErrKeychain
		}
		return nil
	}
	s.cur = nil
	return nil
}

// persist writes e to the keychain, and drops the entry it replaces when provider or host changed. A keychain that
// refuses leaves the key in memory only: the form says so, and no file is ever written instead.
func (s *Store) persist(old, e *entry) error {
	if s.kc == nil {
		return nil
	}
	b, _ := json.Marshal(e)
	acct := account(e.Settings)
	// the handle stays: a later Remove or a change of provider must still delete what the keychain holds
	s.volatile = false
	if err := s.kc.Set(acct, string(b)); err != nil {
		s.volatile = true
	} else if err := s.kc.Set(current, acct); err != nil {
		s.volatile = true
	}
	if old != nil && account(old.Settings) != acct {
		s.kc.Delete(account(old.Settings))
		if s.volatile {
			s.kc.Delete(current) // it would point at the entry just deleted
		}
	}
	return nil
}
