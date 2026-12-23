package main

import (
	"errors"
	"os"
	"testing"

	"github.com/zalando/go-keyring"
)

func checkKeyring(t *testing.T, base string) {
	if err := saveLogin(base, Login{User: "me", Pass: `p&"ß`}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { logout(base) })
	if l, err := findLogin(base); err != nil || l != (Login{"me", `p&"ß`, fromKeyring}) {
		t.Fatalf("got %+v, %v", l, err)
	}
	if _, err := loadLogin(base + ".other"); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("login offered to another site: %v", err)
	}
	for _, want := range []bool{true, false} {
		if found, err := logout(base); err != nil || found != want {
			t.Fatalf("logout: got %v, %v; want %v", found, err, want)
		}
	}
	if _, err := loadLogin(base); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("still saved after logout: %v", err)
	}
}

func TestSavedLogin(t *testing.T) {
	keyring.MockInit()
	t.Setenv("BSNL_USER", "")
	checkKeyring(t, "https://portal.test")

	t.Setenv("BSNL_USER", "env")
	t.Setenv("BSNL_PASS", "")
	if l, err := findLogin("https://portal.test"); err != nil || l != (Login{"env", "", fromEnv}) {
		t.Fatalf("got %+v, %v", l, err)
	}
}

func TestRealKeyring(t *testing.T) {
	if os.Getenv("BSNL_KEYRING") == "" {
		t.Skip("set BSNL_KEYRING=1 to use the desktop keyring")
	}
	t.Setenv("BSNL_USER", "")
	checkKeyring(t, "https://bsnlfup-test.invalid")
}

func TestLoggedInOnlyWhenAccepted(t *testing.T) {
	c := NewClient(portal(t, "/usage/").URL, nil)
	if _, err := c.Fetch("me", "no", usagePath); !errors.Is(err, errLogin) || c.LoggedIn {
		t.Fatalf("wrong password: %v, LoggedIn=%v", err, c.LoggedIn)
	}
	if _, err := c.Fetch("me", "p&ss", usagePath); err != nil || !c.LoggedIn {
		t.Fatalf("right password: %v, LoggedIn=%v", err, c.LoggedIn)
	}
}
