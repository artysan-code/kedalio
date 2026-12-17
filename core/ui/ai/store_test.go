package ai

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
)

// memSecrets is a keychain in a map, for the store's own tests.
type memSecrets struct {
	m    map[string]string
	fail bool
}

func newMem() *memSecrets { return &memSecrets{m: map[string]string{}} }

func (k *memSecrets) Get(a string) (string, error) {
	if k.fail {
		return "", errors.New("no secret service")
	}
	v, ok := k.m[a]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}
func (k *memSecrets) Set(a, v string) error {
	if k.fail {
		return errors.New("locked")
	}
	k.m[a] = v
	return nil
}
func (k *memSecrets) Delete(a string) error { delete(k.m, a); return nil }

const longKey = "fk-ant-0123456789abcdef"

func TestKeyIsKeptInTheKeychainAndSeenByItsLastFour(t *testing.T) {
	kc := newMem()
	s := OpenStore(kc, "", "", "")
	if s.View().On {
		t.Fatal("on from nothing")
	}
	if err := s.Save(Settings{Provider: "anthropic", Model: "m1"}, longKey); err != nil {
		t.Fatal(err)
	}
	v := s.View()
	if !v.On || v.Last4 != "cdef" || !v.Durable || v.Host != "api.anthropic.com" || v.Model != "m1" {
		t.Errorf("%+v", v)
	}
	if strings.Contains(strings.Join([]string{v.Last4, v.Host, v.Model, v.BaseURL}, " "), longKey) {
		t.Error("the key is in the view")
	}
	// a new run finds it, with its settings
	again := OpenStore(kc, "", "", "")
	if w := again.View(); !w.On || w.Provider != "anthropic" || w.Model != "m1" || !w.HasKey {
		t.Errorf("%+v", w)
	}
	// an empty key keeps it while provider and host stay
	if err := s.Save(Settings{Provider: "anthropic", Model: "m2"}, ""); err != nil || s.View().Last4 != "cdef" || s.View().Model != "m2" {
		t.Errorf("%v %+v", err, s.View())
	}
	if err := s.Remove(); err != nil || s.View().On || len(kc.m) != 0 {
		t.Errorf("%v %+v %v", err, s.View(), kc.m)
	}
}

func TestChangingProviderOrHostForgetsTheKey(t *testing.T) {
	kc := newMem()
	s := OpenStore(kc, "", "", "")
	s.Save(Settings{Provider: "anthropic", Model: "m"}, longKey)
	s.Agree("data:/x")
	if err := s.Save(Settings{Provider: "openai", Model: "m"}, ""); !errors.Is(err, ErrKeyNeeded) {
		t.Errorf("a key for another provider: %v", err)
	}
	if v := s.View(); v.Provider != "anthropic" || !v.HasKey {
		t.Errorf("a refused change altered the settings: %+v", v)
	}
	if err := s.Save(Settings{Provider: "openai", Model: "m"}, "fk-other-0123456789"); err != nil {
		t.Fatal(err)
	}
	if v := s.View(); len(v.Agreed) != 0 || v.Last4 != "6789" {
		t.Errorf("agreement survived a new provider: %+v", v)
	}
	for a := range kc.m {
		if strings.Contains(a, "anthropic") {
			t.Errorf("the old entry is still in the keychain: %s", a)
		}
	}
	// compatible: a new host is a new key too
	s.Save(Settings{Provider: "compatible", BaseURL: "https://one.example.com/v1"}, "k-0123456789ab")
	if err := s.Save(Settings{Provider: "compatible", BaseURL: "https://two.example.com/v1"}, ""); !errors.Is(err, ErrKeyNeeded) {
		t.Errorf("another host kept the key: %v", err)
	}
}

func TestConsentIsPerMemoryAndKept(t *testing.T) {
	kc := newMem()
	s := OpenStore(kc, "", "", "")
	s.Save(Settings{Provider: "anthropic", Model: "m"}, longKey)
	if _, ok := s.Use("data:/a"); ok {
		t.Fatal("used before any agreement")
	}
	if !s.Agree("data:/a") {
		t.Fatal("agree")
	}
	if _, ok := s.Use("data:/a"); !ok {
		t.Error("not usable after agreeing")
	}
	if _, ok := s.Use("server:https://other.example.com"); ok {
		t.Error("another memory used the agreement")
	}
	if _, ok := OpenStore(kc, "", "", "").Use("data:/a"); !ok {
		t.Error("the agreement was not kept beside the key")
	}
	// no model chosen: no answer
	s.Save(Settings{Provider: "anthropic", Model: ""}, "")
	if _, ok := s.Use("data:/a"); !ok {
		t.Error("an empty model kept the old one")
	}
}

func TestNoKeychainMeansMemoryOnly(t *testing.T) {
	kc := newMem()
	kc.fail = true
	s := OpenStore(kc, "", "", "")
	if err := s.Save(Settings{Provider: "openai", Model: "m"}, longKey); err != nil {
		t.Fatal(err)
	}
	if v := s.View(); !v.On || v.Durable || !v.HasKey {
		t.Errorf("%+v", v)
	}
	if len(kc.m) != 0 {
		t.Error("something was stored")
	}
	// a keychain that opens but then refuses: the key stays in memory, nothing on disk
	kc2 := newMem()
	s2 := OpenStore(kc2, "", "", "")
	kc2.fail = true
	if err := s2.Save(Settings{Provider: "openai", Model: "m"}, longKey); err != nil || !s2.View().On || s2.View().Durable {
		t.Errorf("%v %+v", err, s2.View())
	}
}

func TestTheStoreNeverWritesAFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	kc := newMem()
	kc.fail = true
	s := OpenStore(kc, "", "", "")
	s.Save(Settings{Provider: "openai", Model: "m"}, longKey)
	s.Agree("data:/x")
	s.Remove()
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Errorf("files were written: %v", es)
	}
}

func TestTheEnvironmentWinsAndIsNeverStored(t *testing.T) {
	kc := newMem()
	s0 := OpenStore(kc, "", "", "")
	s0.Save(Settings{Provider: "anthropic", Model: "m"}, longKey)
	before := len(kc.m)

	s := OpenStore(kc, "fk-env-0123456789", "openai", "")
	v := s.View()
	if !v.Env || v.Provider != "openai" || v.Last4 != "6789" || v.Durable {
		t.Errorf("%+v", v)
	}
	if err := s.Save(Settings{Provider: "anthropic"}, longKey); !errors.Is(err, ErrEnv) {
		t.Errorf("the form changed an environment key: %v", err)
	}
	if err := s.Remove(); !errors.Is(err, ErrEnv) {
		t.Error(err)
	}
	if len(kc.m) != before {
		t.Error("the environment's key was stored")
	}
	for _, val := range kc.m {
		if strings.Contains(val, "fk-env") {
			t.Error("the environment's key is in the keychain")
		}
	}
	// the choice of a model and the agreement live in memory, for this run
	s.cur.Model = "m"
	s.Agree("data:/a")
	if r, ok := s.Use("data:/a"); !ok || r.Client.Key != "fk-env-0123456789" || r.Client.Base.Host != "api.openai.com" {
		t.Errorf("%+v %v", r, ok)
	}
	// a key with an unknown provider goes nowhere
	if OpenStore(kc, "fk-x", "nonsense", "").View().Env {
		t.Error("a key with no provider was taken")
	}
}

func TestTakeEnvRemovesTheVariables(t *testing.T) {
	t.Setenv(EnvKey, "k")
	t.Setenv(EnvProvider, "openai")
	t.Setenv(EnvBaseURL, "")
	k, p, _ := TakeEnv()
	if k != "k" || p != "openai" {
		t.Error(k, p)
	}
	for _, n := range []string{EnvKey, EnvProvider, EnvBaseURL} {
		if _, set := os.LookupEnv(n); set {
			t.Errorf("%s is still set", n)
		}
	}
}

func TestSaveRefusesBadInput(t *testing.T) {
	s := OpenStore(newMem(), "", "", "")
	for name, c := range map[string]struct {
		st  Settings
		key string
		err error
	}{
		"provider":  {Settings{Provider: "x"}, longKey, ErrProvider},
		"no key":    {Settings{Provider: "openai"}, "", ErrKeyNeeded},
		"key space": {Settings{Provider: "openai"}, "a b", ErrKeyForm},
		"key nl":    {Settings{Provider: "openai"}, "ab\ncd", ErrKeyForm},
		"model":     {Settings{Provider: "openai", Model: "a b"}, longKey, ErrModel},
		"base":      {Settings{Provider: "compatible", BaseURL: "ftp://x"}, longKey, ErrCompatBase},
		"remote":    {Settings{Provider: "compatible", BaseURL: "https://x.example.com"}, "", ErrKeyNeeded},
	} {
		if err := s.Save(c.st, c.key); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// a local model may have no key, on loopback only
	if err := s.Save(Settings{Provider: "compatible", BaseURL: "http://127.0.0.1:11434/v1", Model: "llama"}, ""); err != nil {
		t.Errorf("loopback without a key: %v", err)
	}
	// a typed address does not change a fixed provider's host
	if err := s.Save(Settings{Provider: "openai", BaseURL: "https://evil.example.com"}, longKey); err != nil || s.View().Host != "api.openai.com" {
		t.Errorf("%v %+v", err, s.View())
	}
}

func TestTheSystemKeychainWrapperRoundTrips(t *testing.T) {
	MockKeychain()
	kc := SystemKeychain()
	if _, err := kc.Get("ai:x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	if err := kc.Set("ai:x", "v"); err != nil {
		t.Fatal(err)
	}
	if v, err := kc.Get("ai:x"); err != nil || v != "v" {
		t.Fatal(v, err)
	}
	s := OpenStore(kc, "", "", "")
	s.Save(Settings{Provider: "openrouter", Model: "m"}, longKey)
	if w := OpenStore(kc, "", "", "").View(); !w.On || w.Provider != "openrouter" || !w.Durable {
		t.Errorf("%+v", w)
	}
	if err := kc.Delete("ai:x"); err != nil {
		t.Fatal(err)
	}
	if err := kc.Delete("ai:x"); err != nil {
		t.Errorf("deleting what is gone: %v", err)
	}
}

// failingSecrets is a keychain whose writes and deletes can be made to fail one by one.
type failingSecrets struct {
	*memSecrets
	failSet, failCurrent, failDelete bool
}

func (k *failingSecrets) Set(a, v string) error {
	if k.failSet || (k.failCurrent && a == current) {
		return errors.New("locked")
	}
	return k.memSecrets.Set(a, v)
}

func (k *failingSecrets) Delete(a string) error {
	if k.failDelete {
		return errors.New("locked")
	}
	return k.memSecrets.Delete(a)
}

func TestARefusedWriteKeepsTheHandleSoRemoveAndAChangeStillDelete(t *testing.T) {
	kc := &failingSecrets{memSecrets: newMem()}
	s := OpenStore(kc, "", "", "")
	if err := s.Save(Settings{Provider: "openai", Model: "m"}, longKey); err != nil {
		t.Fatal(err)
	}
	if len(kc.m) == 0 || !s.View().Durable {
		t.Fatalf("not stored: %v", kc.m)
	}
	// the keychain locks: the next save is in memory only, and the entry it replaces is still deleted
	kc.failSet = true
	if err := s.Save(Settings{Provider: "anthropic", Model: "m"}, longKey); err != nil {
		t.Fatal(err)
	}
	if s.View().Durable {
		t.Error("a refused write was reported as kept")
	}
	if len(kc.m) != 0 {
		t.Errorf("the old entry stayed: %v", kc.m)
	}
	// the keychain unlocks, a save lands, then it locks and the owner removes the key: the keychain ends empty
	kc.failSet = false
	if err := s.Save(Settings{Provider: "anthropic", Model: "m"}, longKey); err != nil || !s.View().Durable || len(kc.m) == 0 {
		t.Fatalf("%v %v", err, kc.m)
	}
	kc.failSet = true
	s.Save(Settings{Provider: "anthropic", Model: "m2"}, "")
	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if len(kc.m) != 0 || s.View().On {
		t.Errorf("Remove left %v", kc.m)
	}
}

func TestAFailedPointerWriteIsNotDurable(t *testing.T) {
	kc := &failingSecrets{memSecrets: newMem(), failCurrent: true}
	s := OpenStore(kc, "", "", "")
	if err := s.Save(Settings{Provider: "openai", Model: "m"}, longKey); err != nil {
		t.Fatal(err)
	}
	if s.View().Durable {
		t.Error("the entry cannot be found again at the next start, yet it was reported as kept")
	}
}

func TestAKeychainThatWillNotDeleteIsSaidSo(t *testing.T) {
	kc := &failingSecrets{memSecrets: newMem()}
	s := OpenStore(kc, "", "", "")
	s.Save(Settings{Provider: "openai", Model: "m"}, longKey)
	kc.failDelete = true
	if err := s.Remove(); !errors.Is(err, ErrKeychain) {
		t.Errorf("%v", err)
	}
	if !s.View().On {
		t.Error("the key was forgotten here while the keychain still holds it")
	}
}

func TestTheEnvironmentKeyIsCheckedLikeTheForms(t *testing.T) {
	s := OpenStore(nil, "  fk-env-0123456789\n", "openai", "")
	if r, ok := s.Probe(); !ok || r.Client.Key != "fk-env-0123456789" || s.EnvProblem() != nil {
		t.Errorf("a key with a trailing newline was not trimmed: %+v %v", r.Client.Key, s.EnvProblem())
	}
	for _, c := range []struct{ key, prov, base string }{
		{"fk bad key", "openai", ""}, {"fk-ok", "nonsense", ""}, {"fk-ok", "compatible", "ftp://x"},
	} {
		s := OpenStore(nil, c.key, c.prov, c.base)
		if s.View().Env || s.EnvProblem() == nil {
			t.Errorf("%+v was taken or said nothing", c)
		}
	}
	// the parsed base is what is kept: no trailing slash
	s = OpenStore(nil, "fk-ok-0123456789", "compatible", " https://example.com/v1/ ")
	if v := s.View(); v.BaseURL != "https://example.com/v1" || v.Host != "example.com" {
		t.Errorf("%+v", v)
	}
}

func TestAgreementsAreCappedAndTheOldestIsDropped(t *testing.T) {
	s := OpenStore(nil, "", "", "")
	if err := s.Save(Settings{Provider: "openai", Model: "m"}, longKey); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxAgreed+5; i++ {
		s.Agree("data:/m" + strconv.Itoa(i))
	}
	a := s.View().Agreed
	if len(a) != maxAgreed || a[0] != "data:/m5" || a[len(a)-1] != "data:/m"+strconv.Itoa(maxAgreed+4) {
		t.Errorf("%d: %v", len(a), a)
	}
}
