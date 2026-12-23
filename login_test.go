package main

import (
	"errors"
	"io"
	"log"
	"os"
	"sync"
	"testing"
	"time"
)

var quietLog = log.New(io.Discard, "", 0)

// memStore replaces the desktop keyring, so tests can't touch a real login.
type memStore struct {
	mu   sync.Mutex
	m    map[string]string
	fail error
	hang chan struct{} // if set, calls block until it is closed
}

func (s *memStore) begin() error {
	if s.hang != nil {
		<-s.hang
	}
	s.mu.Lock()
	return s.fail
}

func (s *memStore) get(k string) (string, error) {
	err := s.begin()
	defer s.mu.Unlock()
	v, ok := s.m[k]
	if err == nil && !ok {
		err = errNotSaved
	}
	return v, err
}

func (s *memStore) set(k, v string) error {
	err := s.begin()
	defer s.mu.Unlock()
	if err == nil {
		s.m[k] = v
	}
	return err
}

func (s *memStore) remove(k string) error {
	err := s.begin()
	defer s.mu.Unlock()
	if _, ok := s.m[k]; err == nil && !ok {
		err = errNotSaved
	}
	delete(s.m, k)
	return err
}

func checkStore(t *testing.T, s loginStore, base string) {
	t.Helper()
	if err := s.save(base, Login{User: testUser, Pass: testPass}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.remove(base) })
	if l, err := s.load(base); err != nil || l != (Login{testUser, testPass, fromKeyring}) {
		t.Fatalf("got %+v, %v", l, err)
	}
	if _, err := s.load(base + ".other"); !errors.Is(err, errNotSaved) {
		t.Fatalf("login offered to another site: %v", err)
	}
	for _, want := range []bool{true, false} {
		if found, err := s.remove(base); err != nil || found != want {
			t.Fatalf("remove: got %v, %v; want %v", found, err, want)
		}
	}
	if _, err := s.load(base); !errors.Is(err, errNotSaved) {
		t.Fatalf("still saved after removal: %v", err)
	}
}

func TestLoginStore(t *testing.T) {
	checkStore(t, loginStore{&memStore{m: map[string]string{}}, time.Minute}, "https://portal.test")
}

// TestRealKeyring uses the desktop keyring, but only an entry of its own.
func TestRealKeyring(t *testing.T) {
	if os.Getenv("BSNL_KEYRING") == "" {
		t.Skip("set BSNL_KEYRING=1 to use the desktop keyring")
	}
	checkStore(t, loginStore{keyringStore{}, keyringTimeout}, "https://bsnlfup-test.invalid")
}

func TestLoginStoreDamaged(t *testing.T) {
	for _, secret := range []string{"", "junk", "{}", `{"pass":"x"}`} {
		s := loginStore{&memStore{m: map[string]string{"k": secret}}, time.Minute}
		if l, err := s.load("k"); err == nil || errors.Is(err, errNotSaved) {
			t.Errorf("%q: got %+v, %v", secret, l, err)
		}
	}
}

func TestLockedKeyringTimesOut(t *testing.T) {
	hang := make(chan struct{})
	defer close(hang)
	s := loginStore{&memStore{m: map[string]string{}, hang: hang}, 20 * time.Millisecond}
	_, loadErr := s.load("k")
	_, removeErr := s.remove("k")
	for name, err := range map[string]error{"load": loadErr, "remove": removeErr, "save": s.save("k", Login{User: "u"})} {
		if !errors.Is(err, errTimeout) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
