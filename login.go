package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
	"golang.org/x/term"
)

const keyringService = "bsnlfup"

type Login struct {
	User string `json:"user"`
	Pass string `json:"pass"`

	source source
}

type source int

const (
	fromPrompt source = iota
	fromKeyring
	fromEnv
)

var (
	errNotSaved = errors.New("no saved login")
	errTimeout  = errors.New("the keyring did not answer; it may be locked")
)

// secretStore keeps one secret per key. get and remove return errNotSaved
// when there is none.
type secretStore interface {
	get(key string) (string, error)
	set(key, secret string) error
	remove(key string) error
}

// keyringStore is the desktop keyring.
type keyringStore struct{}

func (keyringStore) get(key string) (string, error) {
	s, err := keyring.Get(keyringService, key)
	return s, notSaved(err)
}

func (keyringStore) set(key, secret string) error {
	return keyring.Set(keyringService, key, secret)
}

func (keyringStore) remove(key string) error {
	return notSaved(keyring.Delete(keyringService, key))
}

func notSaved(err error) error {
	if errors.Is(err, keyring.ErrNotFound) {
		return errNotSaved
	}
	return err
}

// loginStore saves one login per portal address, so that a login is never
// sent to a site it wasn't saved for.
type loginStore struct {
	secrets secretStore
	timeout time.Duration
}

func (s loginStore) load(base string) (Login, error) {
	secret, err := within(s.timeout, func() (string, error) { return s.secrets.get(base) })
	if err != nil {
		return Login{}, err
	}
	l := Login{source: fromKeyring}
	if err := json.Unmarshal([]byte(secret), &l); err != nil || l.User == "" {
		return Login{}, errors.New("the saved login is damaged; run: bsnlfup logout")
	}
	return l, nil
}

func (s loginStore) save(base string, l Login) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = within(s.timeout, func() (string, error) { return "", s.secrets.set(base, string(b)) })
	return err
}

// remove reports whether there was a saved login.
func (s loginStore) remove(base string) (bool, error) {
	_, err := within(s.timeout, func() (string, error) { return "", s.secrets.remove(base) })
	if errors.Is(err, errNotSaved) {
		return false, nil
	}
	return err == nil, err
}

// within gives up waiting for f after d. The keyring library itself waits
// forever for an unlock prompt. An abandoned f ends when the program exits.
func within(d time.Duration, f func() (string, error)) (string, error) {
	type result struct {
		s   string
		err error
	}
	done := make(chan result, 1)
	go func() {
		s, err := f()
		done <- result{s, err}
	}()
	select {
	case r := <-done:
		return r.s, r.err
	case <-time.After(d):
		return "", errTimeout
	}
}

// findLogin uses BSNL_USER and BSNL_PASS, then the saved login, then asks.
func (a *app) findLogin(base string) (Login, error) {
	if user, _ := a.getenv("BSNL_USER"); user != "" {
		if pass, ok := a.getenv("BSNL_PASS"); ok {
			return Login{User: user, Pass: pass, source: fromEnv}, nil
		}
	}
	l, err := a.logins.load(base)
	if err == nil {
		return l, nil
	}
	if !errors.Is(err, errNotSaved) {
		fmt.Fprintln(a.stderr, "bsnlfup: can't read the saved login:", err)
	}
	return askLogin(a.stdin, a.stderr)
}

// askLogin prompts in the terminal. The portal does not require a password,
// so an empty one is allowed.
func askLogin(in *os.File, out io.Writer) (Login, error) {
	fd := int(in.Fd())
	if !term.IsTerminal(fd) {
		return Login{}, errors.New("no login available: run bsnlfup in a terminal, or set BSNL_USER and BSNL_PASS")
	}
	fmt.Fprint(out, "User name: ")
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && err != io.EOF {
		return Login{}, err
	}
	user := strings.TrimSpace(line)
	if user == "" {
		return Login{}, errors.New("user name is required")
	}
	fmt.Fprint(out, "Password: ")
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(out)
	if err != nil {
		return Login{}, err
	}
	return Login{User: user, Pass: string(b)}, nil
}
