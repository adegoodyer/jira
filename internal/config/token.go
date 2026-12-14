package config

import (
	"errors"
	"path/filepath"
	"time"

	"github.com/zalando/go-keyring"
)

// ErrNoToken means there's no token saved for a site.
var ErrNoToken = errors.New("no token saved")

// Keyring is the part of the system keyring that's used.
type Keyring interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

func service(s *Site) string { return "jira:" + s.Host }

func (c *Config) TokenFile() string { return filepath.Join(c.dir, "credentials.yaml") }

// SetToken saves a site's token and says whether it went in the keyring.
func (c *Config) SetToken(k Keyring, s *Site, token string) (inKeyring bool, err error) {
	if k.Set(service(s), s.Email, token) == nil {
		return true, c.editTokenFile(func(m map[string]string) { delete(m, s.Host) })
	}
	return false, c.editTokenFile(func(m map[string]string) { m[s.Host] = token })
}

// Token returns a site's token. The file comes first: it only has a token when the
// keyring didn't work, and asking a broken keyring can take seconds.
func (c *Config) Token(k Keyring, s *Site) (string, error) {
	m := map[string]string{}
	if err := read(c.TokenFile(), &m); err != nil {
		return "", err
	}
	if t := m[s.Host]; t != "" {
		return t, nil
	}
	t, err := k.Get(service(s), s.Email)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNoToken
	}
	return t, err
}

func (c *Config) DeleteToken(k Keyring, s *Site) error {
	err := k.Delete(service(s), s.Email)
	if errors.Is(err, keyring.ErrNotFound) {
		err = nil
	}
	m := map[string]string{}
	if rerr := read(c.TokenFile(), &m); rerr != nil {
		return rerr
	}
	if m[s.Host] != "" { // it was never in the keyring, so that failing doesn't matter
		return c.editTokenFile(func(m map[string]string) { delete(m, s.Host) })
	}
	return err
}

func (c *Config) editTokenFile(edit func(map[string]string)) error {
	m := map[string]string{}
	if err := read(c.TokenFile(), &m); err != nil {
		return err
	}
	before := len(m)
	edit(m)
	if before == 0 && len(m) == 0 {
		return nil
	}
	return write(c.TokenFile(), m)
}

// SystemKeyring is the real keyring. Calls have a time limit, as one without a
// running service (common on WSL and servers) can wait for ever.
type SystemKeyring struct{}

func (SystemKeyring) Get(service, user string) (string, error) {
	return limited(func() (string, error) { return keyring.Get(service, user) })
}

func (SystemKeyring) Set(service, user, secret string) error {
	_, err := limited(func() (string, error) { return "", keyring.Set(service, user, secret) })
	return err
}

func (SystemKeyring) Delete(service, user string) error {
	_, err := limited(func() (string, error) { return "", keyring.Delete(service, user) })
	return err
}

func limited(call func() (string, error)) (string, error) {
	type result struct {
		s   string
		err error
	}
	done := make(chan result, 1)
	go func() {
		s, err := call()
		done <- result{s, err}
	}()
	select {
	case r := <-done:
		return r.s, r.err
	case <-time.After(5 * time.Second):
		return "", errors.New("the system keyring didn't answer")
	}
}

// MemoryKeyring is a keyring for tests. Fail makes it behave as if there isn't one.
type MemoryKeyring struct {
	Fail bool
	m    map[string]string
}

func (k *MemoryKeyring) Get(service, user string) (string, error) {
	if k.Fail {
		return "", errors.New("no keyring")
	}
	s, ok := k.m[service+" "+user]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return s, nil
}

func (k *MemoryKeyring) Set(service, user, secret string) error {
	if k.Fail {
		return errors.New("no keyring")
	}
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[service+" "+user] = secret
	return nil
}

func (k *MemoryKeyring) Delete(service, user string) error {
	if k.Fail {
		return errors.New("no keyring")
	}
	if _, ok := k.m[service+" "+user]; !ok {
		return keyring.ErrNotFound
	}
	delete(k.m, service+" "+user)
	return nil
}
